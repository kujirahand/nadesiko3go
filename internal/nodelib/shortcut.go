package nodelib

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// createShortcut は、Windowsでは.lnkショートカット、macOSではFinderエイリアス、
// それ以外ではシンボリックリンクを作成する。
func createShortcut(_ stdlib.Context, a []value.Value) (value.Value, error) {
	from := str(a, 0)
	to := str(a, 1)
	switch runtime.GOOS {
	case "windows":
		return value.Undefined(), createWindowsShortcut(from, to)
	case "darwin":
		return value.Undefined(), createMacOSAlias(from, to)
	default:
		return value.Undefined(), createSymlink(from, to)
	}
}

// createSymbolicLink はシンボリックリンクを作成する。Windowsでシンボリックリンクの
// 権限が無い場合は、命令が使えるように.lnkショートカットへフォールバックする。
func createSymbolicLink(_ stdlib.Context, a []value.Value) (value.Value, error) {
	from := str(a, 0)
	to := str(a, 1)
	if runtime.GOOS == "windows" {
		return value.Undefined(), createWindowsSymlinkOrShortcut(from, to)
	}
	return value.Undefined(), createSymlink(from, to)
}

// createSymlink は、fromを指すシンボリックリンクをtoに作成する。
// 相対パスで保存先フォルダが異なっても壊れないよう、元ファイルは絶対パスに変換する。
func createSymlink(from, to string) error {
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("シンボリックリンクの元ファイル『%s』の絶対パスを取得できません: %w", from, err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return fmt.Errorf("シンボリックリンクの作成先フォルダ『%s』を作成できません: %w", filepath.Dir(to), err)
	}
	if err := os.Symlink(absFrom, to); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("シンボリックリンクの作成先『%s』に既にファイルまたはフォルダが存在します。", to)
		}
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("シンボリックリンク『%s』を作成できません。権限がありません。", to)
		}
		return fmt.Errorf("シンボリックリンク『%s』を作成できません: %w", to, err)
	}
	return nil
}

// createMacOSAlias は、AppleScript経由でFinderエイリアスを作成する。
func createMacOSAlias(from, to string) error {
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("エイリアスの元ファイル『%s』の絶対パスを取得できません: %w", from, err)
	}
	if _, err := os.Stat(absFrom); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("エイリアスの元ファイル『%s』が見つかりません。", absFrom)
		}
		return fmt.Errorf("エイリアスの元ファイル『%s』を確認できません: %w", absFrom, err)
	}
	absTo, err := filepath.Abs(to)
	if err != nil {
		return fmt.Errorf("エイリアスの作成先『%s』の絶対パスを取得できません: %w", to, err)
	}
	destDir := filepath.Dir(absTo)
	destName := filepath.Base(absTo)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("エイリアスの作成先フォルダ『%s』を作成できません: %w", destDir, err)
	}
	// 既存のファイルを誤って消さないよう、存在する場合はエラーにする。
	if _, err := os.Lstat(absTo); err == nil {
		return fmt.Errorf("エイリアスの作成先『%s』に既にファイルまたはフォルダが存在します。", absTo)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("エイリアスの作成先『%s』を確認できません: %w", absTo, err)
	}
	script := fmt.Sprintf(`tell application "Finder"
	set src to POSIX file %s
	set dstFolder to POSIX file %s
	make new alias file at dstFolder to src with properties {name:%s}
end tell`, appleScriptString(absFrom), appleScriptString(destDir), appleScriptString(destName))
	cmd := exec.Command("osascript", "-")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("エイリアス『%s』を作成できませんでした: %w\n%s", absTo, err, string(out))
	}
	return nil
}

// appleScriptString は、sをAppleScriptの文字列リテラルとして引用符で囲んで返す。
func appleScriptString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '\\' || r == '"' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// createWindowsShortcut は、PowerShell経由でWindows Script Hostを使い.lnkを作成する。
func createWindowsShortcut(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return fmt.Errorf("ショートカットファイルの作成先フォルダ『%s』を作成できません: %w", filepath.Dir(to), err)
	}
	// 既存のファイルを誤って上書きしないよう、存在する場合はエラーにする。
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("ショートカットファイルの作成先『%s』に既にファイルまたはフォルダが存在します。", to)
	}
	// ターゲットは絶対パスにして、ショートカットが動くようにする。
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("ショートカットの元ファイル『%s』の絶対パスを取得できません: %w", from, err)
	}
	script := fmt.Sprintf(
		"$ErrorActionPreference='Stop'; $s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s'); $s.TargetPath='%s'; $s.Save()",
		escapePSSingleQuotes(to),
		escapePSSingleQuotes(absFrom),
	)
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
	if _, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ショートカットファイル『%s』を作成できませんでした: %w", to, err)
	}
	if _, err := os.Stat(to); err != nil {
		return fmt.Errorf("ショートカットファイル『%s』が作成後に見つかりません。", to)
	}
	return nil
}

// escapePSSingleQuotes は、PowerShellの単一引用符文字列用に単一引用符をエスケープする。
func escapePSSingleQuotes(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// createWindowsSymlinkOrShortcut は、Windowsで本物のシンボリックリンクを作成する。
// 権限が無い場合は、一般ユーザーでも使えるよう「to.lnk」のショートカットにフォールバックする。
func createWindowsSymlinkOrShortcut(from, to string) error {
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("シンボリックリンクの元ファイル『%s』の絶対パスを取得できません: %w", from, err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return fmt.Errorf("シンボリックリンクの作成先フォルダ『%s』を作成できません: %w", filepath.Dir(to), err)
	}
	if err := os.Symlink(absFrom, to); err != nil {
		if isWindowsSymlinkPrivilegeError(err) {
			if !strings.EqualFold(filepath.Ext(to), ".lnk") {
				to += ".lnk"
			}
			return createWindowsShortcut(from, to)
		}
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("シンボリックリンクの作成先『%s』に既にファイルまたはフォルダが存在します。", to)
		}
		return fmt.Errorf("シンボリックリンク『%s』を作成できません: %w", to, err)
	}
	return nil
}

// isWindowsSymlinkPrivilegeError は、errがWindowsの「クライアントは必要な特権を保有
// していません」エラーかどうかを返す。
func isWindowsSymlinkPrivilegeError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "privilege") || strings.Contains(msg, "特権")
}
