package main

// 「Go言語でビルド」機能。開いているなでしこプログラムをGoソースに変換し
// (internal/gogen)、go build でそのままネイティブ実行ファイルにする
// (AGENTS.md §12・docs/gogen.md)。
//
// gogenが生成するコードは github.com/kujirahand/nadesiko3go/pkg/runtime
// だけに依存するが、それを go.mod の replace で指す先として、この
// リポジトリ自身のソースチェックアウトが要る。配布される gonako-gui は
// バイナリ単体なので、実行ファイルと同じフォルダに `nadesiko3go/` が
// 無ければ、GitHubの最新masterをダウンロードして展開する。

import (
	"archive/zip"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/compiler"
	"github.com/kujirahand/nadesiko3go/internal/gogen"
	"github.com/kujirahand/nadesiko3go/internal/guilib"
	"github.com/kujirahand/nadesiko3go/internal/parser"
	"github.com/kujirahand/nadesiko3go/internal/safepath"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
)

// goBuildNativeHelpText は「Go言語でビルド」のヘルプ文書（docs/gobuild-native.md と同内容）。
//
//go:embed gobuild_native.md
var goBuildNativeHelpText string

// goBuildNativeHelp はエディタのヘルプ表示用に文書を返す。
func goBuildNativeHelp() string {
	return goBuildNativeHelpText
}

func init() {
	// guilib は gogen 自身では import しない（CLI版がcgo/WebViewへ依存して
	// しまうため）。既にguilibをリンクしているこのバイナリだけが、
	// 外部プラグインとして登録してGUIビルドを有効にする。
	err := gogen.RegisterExternalPlugin("guilib", gogen.ExternalPlugin{
		Plugin:      func() stdlib.Plugin { return guilib.New() },
		Call:        "rtgui.GUILib()",
		ImportPath:  "github.com/kujirahand/nadesiko3go/pkg/runtimegui",
		ImportAlias: "rtgui",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "guilibを外部プラグインとして登録できません: %v\n", err)
	}
}

// goBuildPlugins is what a console program built through this menu item can
// call. It matches `gonako gengo` の既定値 と同じにしてある。guilib
// （『ウィンドウ作成』）は含めない。GUIアプリとしてビルドするときだけ
// pluginsForGoBuild が加える（cgo/WebViewとCコンパイラが要るため）。
var goBuildPlugins = []string{"nodelib", "csvlib", "mathlib", "sqlitelib", "officelib", "pdflib", "imagelib"}

// pluginsForGoBuild は、GUIアプリのときに guilib を加えた一覧を返す。
// 元のスライスは変更しない。
func pluginsForGoBuild(guiApp bool) []string {
	plugins := append([]string(nil), goBuildPlugins...)
	if guiApp {
		plugins = append(plugins, "guilib")
	}
	return plugins
}

// テスト差し替え用。
var (
	goBuildLookPath = exec.LookPath
	goBuildGOOS     = runtime.GOOS
)

// missingGoBuildTools はビルドに必要で見つからない道具の表示名を返す。
// 揃っている場合は空。
func missingGoBuildTools(guiApp bool) []string {
	var missing []string
	if _, err := goBuildLookPath("go"); err != nil {
		missing = append(missing, "Go言語（goコマンド）")
	}
	if guiApp {
		found := false
		for _, cc := range []string{"cc", "gcc", "clang"} {
			if _, err := goBuildLookPath(cc); err == nil {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, "Cコンパイラ（gcc / clang など）")
		}
	}
	return missing
}

// sourceRepoZipURL is where the source is downloaded from when none is found
// next to the running executable.
const sourceRepoZipURL = "https://github.com/kujirahand/nadesiko3go/archive/refs/heads/master.zip"

// GoBuildResult is the JSON structure returned to JavaScript.
type GoBuildResult struct {
	OK         bool   `json:"ok"`
	Path       string `json:"path,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Downloaded bool   `json:"downloaded,omitempty"`
	Error      string `json:"error,omitempty"`
	// Missing はビルドに必要で見つからなかった道具の表示名。
	Missing []string `json:"missing,omitempty"`
	GUI     bool     `json:"gui,omitempty"`
}

// sourceDirForGoBuild names where this feature looks for (and, if missing,
// downloads) the なでしこ3 Go版 source: a "nadesiko3go" folder next to the
// running gonako-gui. A variable so a test can point it elsewhere.
var sourceDirForGoBuild = func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(exe), "nadesiko3go"), nil
}

// downloadSourceFunc fetches the source into a folder. A variable so a test
// can fake the download instead of reaching GitHub.
var downloadSourceFunc = downloadSource

// buildWithGo compiles sourcePath (a .nako3 file) to Go and builds it into a
// native executable at outPath, downloading this project's own source next
// to the running binary first if it is not there already.
func buildWithGo(sourcePath, outPath string, guiApp bool) GoBuildResult {
	if missing := missingGoBuildTools(guiApp); len(missing) > 0 {
		return GoBuildResult{
			Error:   "必要な道具が足りません: " + strings.Join(missing, "、"),
			Missing: missing,
			GUI:     guiApp,
		}
	}
	plugins := pluginsForGoBuild(guiApp)
	code, err := os.ReadFile(sourcePath)
	if err != nil {
		return GoBuildResult{Error: fmt.Sprintf("ファイルを読み込めません: %v", err)}
	}
	// 相対的な『取り込む』は、表示名ではなく元ファイルの場所を基準に
	// 解決する。作業フォルダへ移動したり名前を短くしたりしても基準が
	// 失われないよう、絶対パスを解決専用に parser へ渡す（#351）。
	absSourcePath, err := filepath.Abs(sourcePath)
	if err != nil {
		return GoBuildResult{Error: fmt.Sprintf("ファイルの場所が分かりません: %v", err)}
	}

	registry, err := gogen.BuildRegistry(plugins)
	if err != nil {
		return GoBuildResult{Error: err.Error()}
	}
	name := filepath.Base(sourcePath)
	tree, err := parser.ParseSourceFile(string(code), name, absSourcePath, registry.FuncList())
	if err != nil {
		return GoBuildResult{Error: err.Error()}
	}
	prog, err := compiler.Compile(tree, name, registry)
	if err != nil {
		return GoBuildResult{Error: err.Error()}
	}
	src, err := gogen.Generate(prog, gogen.Options{Plugins: plugins})
	if err != nil {
		return GoBuildResult{Error: err.Error()}
	}

	srcDir, err := sourceDirForGoBuild()
	if err != nil {
		return GoBuildResult{Error: fmt.Sprintf("実行ファイルの場所が分かりません: %v", err)}
	}
	downloaded := false
	// ダウンロードしたソースは使い回すが、gonako-gui の版が変わったら
	// 取り直す。コンパイル側 (このバイナリ) と実行側 (キャッシュした
	// ソースの pkg/runtime) で命令レジストリの世代がずれると、命令IDが
	// 食い違って誤った命令を呼んでしまうため。版の記録があるのは
	// この機能がダウンロードしたフォルダだけで、利用者のチェックアウト
	// (記録なし) には触れない。
	if !isValidSourceCheckout(srcDir) || sourceCacheStale(srcDir) {
		if err := downloadSourceFunc(srcDir); err != nil {
			return GoBuildResult{Error: fmt.Sprintf("ソースコードをダウンロードできません: %v", err)}
		}
		downloaded = true
		if !isValidSourceCheckout(srcDir) {
			return GoBuildResult{Error: fmt.Sprintf("ダウンロードしたソースが不完全です: %s", srcDir)}
		}
		// 版の記録に失敗しても、ビルド自体は続けられる (次回また取り直す)。
		_ = os.WriteFile(sourceVersionPath(srcDir), []byte(appVersion), 0o644)
	}

	out, err := buildGoSource(src, srcDir, outPath, guiApp)
	if err != nil {
		return GoBuildResult{Error: err.Error()}
	}

	size := int64(0)
	if info, statErr := os.Stat(out); statErr == nil {
		size = info.Size()
	}
	return GoBuildResult{OK: true, Path: out, Size: size, Downloaded: downloaded, GUI: guiApp}
}

// goModContent は buildGoSource が使う一時モジュールの go.mod の内容を
// 生成する。replace 先は、配置パスに空白・引用符・バックスラッシュが
// 含まれていても go.mod の構文として正しく読めるよう、パス区切りを
// 「/」にそろえたうえで Go 文字列リテラルとして引用する (Issue #352)。
// 引用しないと空白でパスが分割され、go mod tidy が失敗する。引用だけ
// してエスケープしないと、Windows の「\」が不正なエスケープ列になる。
// 空白のないパスを引用しても害はない (引用した形でもツールチェインは
// 正しく読む。手元の Go では go mod tidy が無引用の形に書き直すことも
// 実測済み)。
func goModContent(srcDir string) string {
	replacePath := strconv.Quote(filepath.ToSlash(srcDir))
	return "module gonakobuild\n\ngo 1.23\n\n" +
		"require github.com/kujirahand/nadesiko3go v0.0.0\n\n" +
		"replace github.com/kujirahand/nadesiko3go => " + replacePath + "\n"
}

// goModContentForBuild は、一時モジュールの go.mod を作る。GUIビルドでは
// webviewDir (チェックアウト内の third_party/webview_go) への replace も
// 加える。依存先モジュールの go.mod にある replace は伝播しないため、
// これを書かないと、なでしこ用に手を入れた同梱版ではなく上流の
// webview_go がネットワークから取得されてしまう。
func goModContentForBuild(srcDir, webviewDir string) string {
	content := goModContent(srcDir)
	if webviewDir != "" {
		content += "\nreplace github.com/webview/webview_go => " +
			strconv.Quote(filepath.ToSlash(webviewDir)) + "\n"
	}
	return content
}

// webviewDirForBuild は、GUIビルドで使う同梱 webview_go の場所を返す。
// チェックアウトに同梱版が無ければ "" (上流を使う)。
func webviewDirForBuild(srcDir string, guiApp bool) string {
	if !guiApp {
		return ""
	}
	cand := filepath.Join(srcDir, "third_party", "webview_go")
	if info, err := os.Stat(cand); err == nil && info.IsDir() {
		return cand
	}
	return ""
}

// goBuildPkgConfigExists は pkg-config でパッケージの有無を調べる。
// テスト差し替え用。
var goBuildPkgConfigExists = func(name string) bool {
	if _, err := exec.LookPath("pkg-config"); err != nil {
		return false
	}
	return exec.Command("pkg-config", "--exists", name).Run() == nil
}

// webkitGTKBuildTag は、Linux の GUIビルドで必要なビルドタグを返す。
// WebKitGTK 4.0 の開発パッケージが無く 4.1 だけがある環境
// (Ubuntu 24.04 以降) では、同梱 webview_go の 4.1 向け実装を
// 選ぶタグが要る。それ以外は ""。
func webkitGTKBuildTag(goos string, has40, has41 bool) string {
	if goos == "linux" && !has40 && has41 {
		return "webkit2gtk_4_1"
	}
	return ""
}

// buildGoSource writes src into a throwaway module that replaces
// github.com/kujirahand/nadesiko3go with srcDir, then builds it.
func buildGoSource(src []byte, srcDir, outPath string, guiApp bool) (string, error) {
	buildDir, err := os.MkdirTemp("", "gonako-gobuild-*")
	if err != nil {
		return "", fmt.Errorf("作業フォルダを作れません: %w", err)
	}
	defer os.RemoveAll(buildDir)

	if err := os.WriteFile(filepath.Join(buildDir, "main.go"), src, 0o644); err != nil {
		return "", fmt.Errorf("Goソースを書き出せません: %w", err)
	}
	modContent := goModContentForBuild(srcDir, webviewDirForBuild(srcDir, guiApp))
	if err := os.WriteFile(filepath.Join(buildDir, "go.mod"), []byte(modContent), 0o644); err != nil {
		return "", fmt.Errorf("go.modを書き出せません: %w", err)
	}

	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = buildDir
	tidy.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	if guiApp {
		tidy.Env = append(tidy.Env, "CGO_ENABLED=1")
	}
	if out, err := tidy.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go mod tidyに失敗しました（Goツールチェインが必要です）: %v\n%s", err, out)
	}

	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return "", fmt.Errorf("出力先が分かりません: %w", err)
	}
	buildArgs := []string{"build", "-o", absOut}
	if guiApp && goBuildGOOS == "windows" {
		// コンソール窓を出さないGUIサブシステムでリンクする
		buildArgs = append(buildArgs, "-ldflags", "-H=windowsgui")
	}
	if tag := webkitGTKBuildTag(goBuildGOOS,
		goBuildPkgConfigExists("webkit2gtk-4.0"),
		goBuildPkgConfigExists("webkit2gtk-4.1")); guiApp && tag != "" {
		buildArgs = append(buildArgs, "-tags", tag)
	}
	buildArgs = append(buildArgs, ".")
	build := exec.Command("go", buildArgs...)
	build.Dir = buildDir
	if guiApp {
		build.Env = append(os.Environ(), "CGO_ENABLED=1")
	}
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go buildに失敗しました:\n%s", out)
	}
	if guiApp {
		if err := makeWindowsGUI(absOut); err != nil {
			return "", fmt.Errorf("GUIアプリ化に失敗しました: %w", err)
		}
	}
	return absOut, nil
}

// sourceVersionPath は、ダウンロードしたソースの版を記録するファイル。
func sourceVersionPath(srcDir string) string {
	return filepath.Join(srcDir, ".gonako-gobuild-version")
}

// sourceCacheStale は、ダウンロード済みソースの版記録が現在の
// gonako-gui と食い違っているかを返す。記録が無いフォルダ
// (利用者のチェックアウト) は対象外。
func sourceCacheStale(srcDir string) bool {
	data, err := os.ReadFile(sourceVersionPath(srcDir))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) != appVersion
}

// isValidSourceCheckout reports whether dir looks like a nadesiko3go
// checkout gogen-built code can replace against.
func isValidSourceCheckout(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || !strings.Contains(string(data), "module github.com/kujirahand/nadesiko3go") {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, "pkg", "runtime"))
	return err == nil && info.IsDir()
}

// downloadSource fetches this project's own source from GitHub and unpacks
// it into destDir, so ビルドする側 needs nothing but network access and Go.
func downloadSource(destDir string) error {
	resp, err := http.Get(sourceRepoZipURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	return extractDownloadedSource(resp.Body, destDir)
}

// extractDownloadedSource はダウンロード済みのzipストリームを展開する。
// HTTP通信と分離しておくことで、展開処理のテストに待受ポートを必要としない。
func extractDownloadedSource(src io.Reader, destDir string) error {
	tmp, err := os.CreateTemp("", "nadesiko3go-src-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	if _, err := io.Copy(tmp, src); err != nil {
		return err
	}

	r, err := zip.OpenReader(tmp.Name())
	if err != nil {
		return fmt.Errorf("ダウンロードしたzipを開けません: %w", err)
	}
	defer r.Close()

	// GitHubのzipballは "nadesiko3go-master/" というトップフォルダを
	// 持つので、StripTopDir でそれを取り除いて destDir 直下に展開する。
	// safepath.Extract は os.Root を使うため、Zip Slip やシンボリック
	// リンク経由の脱出を自動的に防ぐ（Issue #261）。
	result, err := safepath.Extract(&r.Reader, destDir, safepath.ExtractOptions{
		StripTopDir: true,
	})
	if err != nil {
		return err
	}
	if result.Rejected() > 0 {
		return fmt.Errorf("安全でないパスのエントリを%d件拒否しました", result.Rejected())
	}
	return nil
}
