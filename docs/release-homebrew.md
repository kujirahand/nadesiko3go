# Homebrew Tap へのリリース・登録手順

日本語プログラミング言語「なでしこ3」Go言語版（CLI: `gonako`, GUI: `gonako-gui`）を、公式Tapリポジトリ `kujirahand/homebrew-nadesiko3` に登録・更新する手順です。

**Homebrewへの配信はコマンド化されています。**通常は手元で次のコマンドを実行するだけで済みます
（詳細は「0. 配信コマンド」）。何をしているかの内訳は1章以降に残してあります。

```bash
just version-update 3.8.15   # バージョン番号を一括更新
just gen-command-list       # 命令一覧を更新（差分もコミットする）
just test                   # テスト
just release                # 実行中のOS向けの成果物をビルド（Issue #150）
# （全OS分を配信する場合）just release-darwin / release-windows / release-linux で release/ を揃える
# Git コミット & PR作成・マージ（masterを最新化）
just publish                # ドラフト作成 → 成果物アップロード → 正式公開 → Homebrew Tap更新
```

---

## 0'. GitHub Actions でビルド・公開する（Issue #152）

`.github/workflows/release.yml` を使うと、全OS分の成果物（CLI 5件・GUI 4件）を
Actions のランナーでビルドし、そのまま GitHub Releases へ届けられます。
手元のマシンを巡回する従来の手順（0章以降）の代わりに使えます。

1. 先に `just version-update X.Y.Z` と `just gen-command-list` の差分を含むPRをマージし、master の版番号と
   命令一覧を更新しておく（Actions は命令一覧を再生成しない。詳細は [`release-scripts.md`](release-scripts.md) のステップ1）
2. Actions タブ → Release → Run workflow で、version（版番号）と mode を指定して実行する
   - `build-only`: ビルドと成果物9件の検証だけ（リリースは作らない。動作確認用）
   - `draft`: ドラフトのリリースを作成して成果物をアップロードする
   - `publish`: ドラフト作成→アップロード→正式公開（Latest）まで行う
3. 公開後の Homebrew Tap 更新は、Tap が別リポジトリで Actions のトークンでは
   プッシュできないため、手元で `just homebrew-update "-push"` を実行する
   （SHA-256 は GitHub Releases の成果物から算出される）

成果物の検証は release ジョブが一括で行い、9件そろわなければ何も
アップロードせずに失敗します。

## 0. 配信コマンド（手元で実行する）

### 0-1. `just publish`（手元から一括で配信する）

`scripts/publish-release.sh` が次の処理を順に行います。

0. 全OS分のZIP（CLI 5件・GUI 4件の9ファイル）が `release/` に揃っているか事前検証（不足があれば何もせず中止）
1. `gh release create <VERSION> --draft`（未公開の下書きとして作成）
2. `release/upload-<VERSION>.sh` で全成果物をアップロード
3. `gh release edit <VERSION> --draft=false --latest` で正式公開
   ※ 全成果物のアップロードが完了するまで一般ユーザーや `/releases/latest` API には露出しないため、アップロード途中の 404 Not Found ダウンロードエラーを防ぎます。
4. `scripts/update-homebrew-tap.go -local -push` で手元の成果物から SHA-256 を算出し、Tapの `Formula/gonako.rb` と `Casks/gonako-gui.rb` を更新してコミット＆プッシュ

バージョン番号を省略すると `internal/version/version.go` の値が使われます。
明示するときは `just publish 3.8.15` のように渡します。

### 0-2. `just homebrew-update`（Tapだけ更新する）

すでにGitHub Releasesへアップロード済みで、Tapの更新だけやり直したいときに使います。

```bash
just homebrew-update              # Formula/Caskを生成するだけ（コミットしない）
just homebrew-update "-push"      # 生成してコミット＆プッシュまで行う
just homebrew-update "-version 3.8.15 -push"
just homebrew-check               # Tapが現在のバージョンに追随しているか検査する
```

> 版番号と `-push` を一緒に指定するときは `-version` を付けてください。`"<VERSION> -push"` のように
> 版番号を先に書くと、後ろの `-push` が無視され、プッシュされずに終わります。

SHA-256は**GitHub Releasesにアップロード済みのZIPから算出**します。実際に配布される
ファイルだけが正解であり、手元の `release/` を再ビルドするとハッシュがずれるためです。
公開前に手元のZIPから算出したいときだけ `-local` を付けます。

アップロード直後でGitHub側の反映が遅れているときは `-wait 20m` のように指定すると、
成果物が取得できるまで30秒おきに待って再試行します。

Tapの作業ディレクトリは既定で `./homebrew-nadesiko3`（`.gitignore` 対象）です。
無ければ自動的にcloneします。`-tap <dir>` で変更できます。

---

## 1. 前提環境

- **Go** 1.21以上（Go 1.26+ 推奨）
- **GitHub CLI** (`gh`)：GitHub へのログイン認証済みであること (`gh auth status`)
- **Tap用リポジトリ**：[`kujirahand/homebrew-nadesiko3`](https://github.com/kujirahand/homebrew-nadesiko3)

---

## 2. リリースバイナリのビルド

まず `just version-update` でバージョン番号を一箇所（`internal/version/version.go`）から
更新します。インストーラースクリプトやREADME、このドキュメントの表記も自動的に揃います。

```bash
just version-update 3.8.15
```

続けて成果物をビルドします（`VERSION` を省略すると更新後の値が使われます）。
全OSを一度にビルドするとGUIのクロスコンパイルなどで途中失敗しやすいため（Issue #150）、
成果物はOSごとに作成します。`just release` は実行中のOSを自動判定し、そのOS向けだけを
ビルドします（実行前に `release/` を空にします）。

```bash
just release              # 実行中のOS向けだけ
just release-darwin       # macOS向け
just release-windows      # Windows向け
just release-linux        # Linux向け
just release-clean        # release/ を空にする（任意）
```

CLI版とGUI版の各成果物（すべてZIP形式）が `release/` 配下に生成され、あわせて
`release/upload-${VERSION}.sh` および `release/upload-${VERSION}.bat`（GitHub Releasesへ
アップロードするスクリプト・バッチ）も生成されます。

> 複数OSを1台で作るときは `just release-darwin` → `release-windows` → `release-linux` の順に
> 実行すると `release/` に成果物が積み上がります。`just release` は実行前に `release/` を
> 空にするので、全OSをまとめて作りたい場合は個別レシピを使ってください。

`just release-upload` で `release/*.zip` をGitHub Releasesへアップロードできます
（リリースが無ければドラフトを自動作成、同名ファイルは上書き。ファイル名の版がタグと一致しないZIPがあれば中止）。

```bash
just release-upload        # バージョンは internal/version/version.go から
```

OSごとに別マシンでビルドする場合は、各マシンで `just release-<OS>` → `just release-upload` を
実行すると、全OSの成果物が1つのドラフトリリースに揃います。その場合は最後に
`gh release edit <VERSION> --draft=false --latest` で公開し、Homebrew Tap は `-local` を付けずに
`just homebrew-update "-version <VERSION> -push"` で更新してください（GitHub上のZIPからハッシュを算出）。

### 生成される主な成果物 (`release/`)

| ファイル名 | 対象 | 形式 |
|---|---|---|
| `gonako-3.8.15-darwin-arm64.zip` | macOS (Apple Silicon) | CLIバイナリzip |
| `gonako-3.8.15-darwin-amd64.zip` | macOS (Intel) | CLIバイナリzip |
| `gonako-3.8.15-linux-amd64.zip` | Linux (x86_64) | CLIバイナリzip |
| `gonako-3.8.15-linux-arm64.zip` | Linux (aarch64) | CLIバイナリzip |
| `gonako-3.8.15-windows-amd64.zip` | Windows (x86_64) | CLIバイナリzip（中身は`gonako.exe`） |
| `gonako-gui-3.8.15-darwin-arm64.app.zip` | macOS (Apple Silicon) | GUI App Bundle zip |
| `gonako-gui-3.8.15-darwin-amd64.app.zip` | macOS (Intel) | GUI App Bundle zip |
| `gonako-gui-3.8.15-windows-amd64.zip` | Windows (x86_64) | GUI exe zip |
| `gonako-gui-3.8.15-linux-amd64.zip` | Linux (x86_64) | GUI実行ファイルzip |
| `upload-3.8.15.sh` | - | GitHub Releasesアップロード用スクリプト（macOS/Linux用） |
| `upload-3.8.15.bat` | - | GitHub Releasesアップロード用バッチ（Windows用） |

---

## 3. GitHub Releases へのアップロード

生成した成果物を GitHub Releases の該当タグ（例: `3.8.15`）にアップロードします。
タグ名は `install.sh` / `install.ps1` のダウンロードURLに合わせて
`v` を付けないバージョン番号そのものにします。

```bash
VERSION=3.8.15

# 1. ドラフト（下書き）としてリリースを作成（アップロード中の404を防ぐ）
gh release create "$VERSION" --draft --title "v$VERSION" --notes "Release $VERSION" 2>/dev/null || true

# 2. 成果物をアップロード（just release が生成したスクリプトを使う）
# macOS / Linux:
./release/upload-${VERSION}.sh

# Windows (コマンドプロンプトまたはPowerShell):
.\release\upload-3.8.15.bat

# 3. アップロード完了後にドラフトを解除して公開
gh release edit "$VERSION" --draft=false --latest
```

---

## 4. SHA-256 チェックサムの確認

Formula および Cask に設定するための SHA-256 ハッシュ値を算出します。

```bash
VERSION=3.8.15
shasum -a 256 \
  "release/gonako-${VERSION}-darwin-arm64.zip" \
  "release/gonako-${VERSION}-darwin-amd64.zip" \
  "release/gonako-${VERSION}-linux-arm64.zip" \
  "release/gonako-${VERSION}-linux-amd64.zip" \
  "release/gonako-gui-${VERSION}-darwin-arm64.app.zip" \
  "release/gonako-gui-${VERSION}-darwin-amd64.app.zip"
```

---

## 5. Homebrew Tap リポジトリの更新（手動でやる場合）

> 通常は `just homebrew-update "-push"` で足ります。以下は中身の説明です。
> Formula / Cask の内容は `scripts/update-homebrew-tap.go` のテンプレートが定義元なので、
> 書式を変えるときはスクリプト側を直してください。

### 5-1. Tap リポジトリを作業ディレクトリに準備

```bash
TAP_DIR=$(mktemp -d)
git clone https://github.com/kujirahand/homebrew-nadesiko3.git "$TAP_DIR"
cd "$TAP_DIR"

mkdir -p Formula Casks
```

### 5-2. CLI版: `Formula/gonako.rb` の作成

```ruby
class Gonako < Formula
  desc "日本語プログラミング言語 なでしこ3 (Go言語版)"
  homepage "https://github.com/kujirahand/nadesiko3go"
  version "3.8.15"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/kujirahand/nadesiko3go/releases/download/#{version}/gonako-#{version}-darwin-arm64.zip"
      sha256 "<darwin-arm64.zipのSHA-256>"
    else
      url "https://github.com/kujirahand/nadesiko3go/releases/download/#{version}/gonako-#{version}-darwin-amd64.zip"
      sha256 "<darwin-amd64.zipのSHA-256>"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/kujirahand/nadesiko3go/releases/download/#{version}/gonako-#{version}-linux-arm64.zip"
      sha256 "<linux-arm64.zipのSHA-256>"
    else
      url "https://github.com/kujirahand/nadesiko3go/releases/download/#{version}/gonako-#{version}-linux-amd64.zip"
      sha256 "<linux-amd64.zipのSHA-256>"
    end
  end

  # url が .zip なので Homebrew が自動展開する。展開後の実行ファイル名は "gonako"。
  def install
    bin.install "gonako"
  end

  test do
    assert_match "こんにちは", shell_output("#{bin}/gonako -e '「こんにちは」と表示'")
  end
end
```

### 5-3. GUI版: `Casks/gonako-gui.rb` の作成

```ruby
cask "gonako-gui" do
  version "3.8.15"

  if Hardware::CPU.arm?
    url "https://github.com/kujirahand/nadesiko3go/releases/download/#{version}/gonako-gui-#{version}-darwin-arm64.app.zip"
    sha256 "<darwin-arm64.app.zipのSHA-256>"
  else
    url "https://github.com/kujirahand/nadesiko3go/releases/download/#{version}/gonako-gui-#{version}-darwin-amd64.app.zip"
    sha256 "<darwin-amd64.app.zipのSHA-256>"
  end

  name "なでしこ3 (gonako-gui)"
  desc "日本語プログラミング言語 なでしこ3 GUIエディタ＆実行環境"
  homepage "https://github.com/kujirahand/nadesiko3go"

  app "gonako-gui-#{version}-darwin-#{Hardware::CPU.arm? ? "arm64" : "amd64"}.app", target: "gonako-gui.app"

  # Gatekeeper の隔離属性を自動解除
  postflight_steps do
    run "/usr/bin/xattr", args: ["-cr", "{{appdir}}/gonako-gui.app"]
  end

  zap trash: [
    "~/Library/Saved Application State/com.nadesiko3.gonako.gui.savedState",
  ]
end
```

### 5-4. コミット & プッシュ

```bash
git add Formula/gonako.rb Casks/gonako-gui.rb
git commit -m "Update gonako/gonako-gui to v${VERSION}"
git push origin main
```

---

## 6. インストール・動作確認

Tap リポジトリにプッシュ完了後、端末から以下のコマンドでインストールを検証できます。

```bash
# Tap を登録
brew tap kujirahand/nadesiko3

# CLI版のインストールと確認
brew install gonako
gonako -e '「こんにちは」と表示'

# GUI版のインストール（/Applications/gonako-gui.app に配置されます）
brew install --cask gonako-gui
open /Applications/gonako-gui.app
```

### 更新確認

```bash
brew update
brew upgrade gonako
brew upgrade --cask gonako-gui
```
