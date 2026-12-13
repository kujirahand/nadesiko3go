# nadesiko3go (gonako & gonako-gui) インストーラー (Windows / PowerShell 用)
# 使い方:
#   irm https://nadesi.com/install/gonako | iex
# または:
#   irm https://raw.githubusercontent.com/kujirahand/nadesiko3go/master/scripts/install.ps1 | iex
#
# アンインストール:
#   .\install.ps1 -Uninstall
# iex で実行する場合は引数を渡せないため、環境変数で指定する:
#   $env:GONAKO_UNINSTALL=1; irm https://nadesi.com/install/gonako | iex
param([switch]$Uninstall)

$ErrorActionPreference = "Stop"

$repo = "kujirahand/nadesiko3go"
$defaultVersion = "3.8.13"

# アンインストール指定の判定 (-Uninstall または環境変数 GONAKO_UNINSTALL が 1 / true)
if ($env:GONAKO_UNINSTALL -and ($env:GONAKO_UNINSTALL -eq "1" -or $env:GONAKO_UNINSTALL -ieq "true")) {
    $Uninstall = $true
}

if ($Uninstall) {
    # 同じセッションで続けて通常インストールを実行しても誤作動しないよう、早めに消す
    Remove-Item Env:GONAKO_UNINSTALL -ErrorAction SilentlyContinue

    # インストール先フォルダ (インストール時と同じ規則)
    $installDir = $env:GONAKO_INSTALL_DIR
    if (-not $installDir) {
        $installDir = Join-Path $HOME ".gonako\bin"
    }
    $defaultDir = Join-Path $HOME ".gonako\bin"
    Write-Host "===> なでしこ3 をアンインストールします (インストール先: $installDir)" -ForegroundColor Cyan

    $removed = 0
    $failed = 0

    # 実行ファイルとデスクトップのショートカットを削除
    # (デスクトップの場所が取得できない環境ではショートカットを対象から外す)
    $targets = @(
        (Join-Path $installDir "gonako.exe"),
        (Join-Path $installDir "gonako-gui.exe")
    )
    $desktopDir = [Environment]::GetFolderPath("Desktop")
    if ($desktopDir) {
        $targets += (Join-Path $desktopDir "なでしこ3 - gonako.lnk")
    }
    foreach ($t in $targets) {
        if (Test-Path -LiteralPath $t) {
            Remove-Item -LiteralPath $t -Force -ErrorAction SilentlyContinue
            if (Test-Path -LiteralPath $t) {
                Write-Host "  [失敗] 削除できませんでした: $t" -ForegroundColor Red
                $failed++
            } else {
                Write-Host "  -> 削除しました: $t" -ForegroundColor Green
                $removed++
            }
        }
    }

    # PATH から installDir だけを取り除く (末尾の \ や大文字小文字の違いを吸収)
    # ただし削除に失敗したファイルが残っている場合は、実行ファイルが残ったまま
    # PATH だけが外れてしまうのを避けるため、PATH は変更しない
    $normalize = { param($p) $p.Trim().TrimEnd('\').ToLowerInvariant() }
    $want = & $normalize $installDir
    $filter = {
        param($pathValue)
        if (-not $pathValue) { return $pathValue }
        $kept = @($pathValue.Split(';') | Where-Object { $_ -eq "" -or (& $normalize $_) -ne $want })
        return ($kept -join ';')
    }
    if ($failed -gt 0) {
        Write-Host "  -> 削除に失敗したファイルがあるため、PATH は変更しませんでした。" -ForegroundColor Yellow
    } else {
        # %VAR% を展開せずに読む (書き戻しで展開済みの値に置き換わるのを避ける)
        $userPath = $null
        try {
            $envKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey("Environment")
            if ($envKey) {
                $userPath = $envKey.GetValue("Path", $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
                $envKey.Close()
            }
        } catch {
            $userPath = $null
        }
        if (-not $userPath) {
            $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
        }
        if ($userPath) {
            $newUserPath = & $filter $userPath
            if ($newUserPath -ne $userPath) {
                [Environment]::SetEnvironmentVariable("Path", $newUserPath, "User")
                Write-Host "  -> ユーザー環境変数 PATH から $installDir を取り除きました。" -ForegroundColor Green
                $removed++
            }
        }
        if ($env:Path) {
            $env:Path = & $filter $env:Path
        }
    }

    # 空になったフォルダを削除 (既定パスの場合は親の .gonako も)
    # 今回の実行で何かを取り除いた場合だけ行う
    if (($failed -eq 0) -and ($removed -gt 0) -and (Test-Path -LiteralPath $installDir) -and -not (Get-ChildItem -LiteralPath $installDir -Force -ErrorAction SilentlyContinue)) {
        Remove-Item -LiteralPath $installDir -Force -ErrorAction SilentlyContinue
        Write-Host "  -> 空のフォルダを削除しました: $installDir" -ForegroundColor Green
        if ((& $normalize $installDir) -eq (& $normalize $defaultDir)) {
            $parentDir = Split-Path $installDir -Parent
            if ((Test-Path -LiteralPath $parentDir) -and -not (Get-ChildItem -LiteralPath $parentDir -Force -ErrorAction SilentlyContinue)) {
                Remove-Item -LiteralPath $parentDir -Force -ErrorAction SilentlyContinue
                Write-Host "  -> 空のフォルダを削除しました: $parentDir" -ForegroundColor Green
            }
        }
    }

    if ($failed -gt 0) {
        Write-Host "エラー: $failed 件の削除に失敗したため、アンインストールは完了していません。対象ファイルが使用中でないか確認して、もう一度実行してください。" -ForegroundColor Red
    } elseif ($removed -eq 0) {
        Write-Host "なでしこ3 はインストールされていません。" -ForegroundColor Yellow
    } else {
        Write-Host "===> アンインストールが完了しました。" -ForegroundColor Green
    }
    # iex で実行してもユーザーのセッションを閉じないよう、exit ではなく return で終える
    return
}

# バージョンの決定
$version = $env:GONAKO_VERSION
if (-not $version) {
    try {
        $latest = Invoke-RestMethod -Uri "https://api.github.com/repos/$repo/releases/latest" -TimeoutSec 5
        if ($latest.tag_name) {
            $version = $latest.tag_name.TrimStart("v")
        }
    } catch {
        $version = $defaultVersion
    }
}
if (-not $version) {
    $version = $defaultVersion
}

# インストール先フォルダ
$installDir = $env:GONAKO_INSTALL_DIR
if (-not $installDir) {
    $installDir = Join-Path $HOME ".gonako\bin"
}

if (-not (Test-Path $installDir)) {
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
}

# ----------------------------------------------------
# 1. CLI版 (gonako.exe) のインストール
# ----------------------------------------------------
$targetPath = Join-Path $installDir "gonako.exe"

function Download-And-Extract-CLI ($ver) {
    Write-Host "===> [1/2] なでしこ3 CLI版 (gonako v$ver) をダウンロード中..." -ForegroundColor Cyan
    $cliZipName = "gonako-$ver-windows-amd64.zip"
    $cliUrl = "https://github.com/$repo/releases/download/$ver/$cliZipName"
    $tmpCliZip = Join-Path $env:TEMP "gonako-cli.zip"
    try {
        Invoke-WebRequest -Uri $cliUrl -OutFile $tmpCliZip -UseBasicParsing
        Expand-Archive -Path $tmpCliZip -DestinationPath $installDir -Force
        Remove-Item $tmpCliZip -Force -ErrorAction SilentlyContinue
        Write-Host "  -> CLI版の保存完了: $targetPath" -ForegroundColor Green
        return $true
    } catch {
        Remove-Item $tmpCliZip -Force -ErrorAction SilentlyContinue
        return $false
    }
}

$cliSuccess = Download-And-Extract-CLI $version
if (-not $cliSuccess) {
    if ($version -ne $defaultVersion) {
        Write-Host "  [再試行] v$version のダウンロードに失敗したため、安定版 v$defaultVersion を試みます..." -ForegroundColor Yellow
        $cliSuccess = Download-And-Extract-CLI $defaultVersion
        if ($cliSuccess) {
            $version = $defaultVersion
        } else {
            Write-Error "CLI版のダウンロードに失敗しました"
            exit 1
        }
    } else {
        Write-Error "CLI版のダウンロードに失敗しました"
        exit 1
    }
}

# ----------------------------------------------------
# 2. GUI版 (gonako-gui.exe) のインストール
# ----------------------------------------------------
function Download-And-Extract-GUI ($ver) {
    Write-Host "===> [2/2] なでしこ3 GUI版 (gonako-gui v$ver) をダウンロード中..." -ForegroundColor Cyan
    $guiZipName = "gonako-gui-$ver-windows-amd64.zip"
    $guiUrl = "https://github.com/$repo/releases/download/$ver/$guiZipName"
    $tmpZip = Join-Path $env:TEMP "gonako-gui.zip"

    try {
        Invoke-WebRequest -Uri $guiUrl -OutFile $tmpZip -UseBasicParsing
        Expand-Archive -Path $tmpZip -DestinationPath $installDir -Force
        Remove-Item $tmpZip -Force -ErrorAction SilentlyContinue
        $guiTargetPath = Join-Path $installDir "gonako-gui.exe"
        Write-Host "  -> GUI版の保存完了: $guiTargetPath" -ForegroundColor Green

        # デスクトップにショートカットを作成
        $wshShell = New-Object -ComObject WScript.Shell
        $desktopDir = [Environment]::GetFolderPath("Desktop")
        $shortcutPath = Join-Path $desktopDir "なでしこ3 - gonako.lnk"
        $shortcut = $wshShell.CreateShortcut($shortcutPath)
        $shortcut.TargetPath = $guiTargetPath
        $shortcut.Description = "なでしこ3 GUIエディタ"
        $shortcut.Save()
        Write-Host "  -> デスクトップにショートカットを作成しました: $shortcutPath" -ForegroundColor Green
        return $true
    } catch {
        Remove-Item $tmpZip -Force -ErrorAction SilentlyContinue
        return $false
    }
}

$guiSuccess = Download-And-Extract-GUI $version
if (-not $guiSuccess) {
    if ($version -ne $defaultVersion) {
        Write-Host "  [再試行] GUI版 v$version のダウンロードに失敗したため、安定版 v$defaultVersion を試みます..." -ForegroundColor Yellow
        $guiSuccess = Download-And-Extract-GUI $defaultVersion
        if (-not $guiSuccess) {
            Write-Warning "GUI版のダウンロードに失敗しました"
        }
    } else {
        Write-Warning "GUI版のダウンロードに失敗しました"
    }
}

# ----------------------------------------------------
# ユーザー環境変数 PATH の確認と追加
# ----------------------------------------------------
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -notlike "*$installDir*") {
    $newPath = "$installDir;$userPath"
    [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
    $env:Path = "$installDir;$env:Path"
    Write-Host "===> ユーザー環境変数 PATH に $installDir を追加しました。" -ForegroundColor Green
}

Write-Host "===> インストールが完了しました！" -ForegroundColor Green
Write-Host "===> 動作確認:" -ForegroundColor Cyan
if (Test-Path $targetPath) {
    & "$targetPath" -e '「CLI版 (gonako): こんにちは！」と表示。'
}
