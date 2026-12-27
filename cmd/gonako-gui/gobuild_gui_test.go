package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// swapLookPath は goBuildLookPath を、指定したコマンドだけが見つかる
// 偽物へ差し替える。
func swapLookPath(t *testing.T, available map[string]bool) func() {
	t.Helper()
	orig := goBuildLookPath
	goBuildLookPath = func(name string) (string, error) {
		if available[name] {
			return "/fake/" + name, nil
		}
		return "", os.ErrNotExist
	}
	return func() { goBuildLookPath = orig }
}

// TestMissingGoBuildTools は、道具の事前チェック (Issue #426) が
// 足りないものを正しく報告することを確かめる。
func TestMissingGoBuildTools(t *testing.T) {
	t.Run("揃っている", func(t *testing.T) {
		defer swapLookPath(t, map[string]bool{"go": true, "gcc": true})()
		if got := missingGoBuildTools(false); len(got) != 0 {
			t.Errorf("コンソールビルドで不足が出た: %v", got)
		}
		if got := missingGoBuildTools(true); len(got) != 0 {
			t.Errorf("GUIビルドで不足が出た: %v", got)
		}
	})
	t.Run("Goがない", func(t *testing.T) {
		defer swapLookPath(t, map[string]bool{"gcc": true})()
		got := missingGoBuildTools(false)
		if len(got) != 1 || !strings.Contains(got[0], "Go") {
			t.Errorf("不足 = %v, want Go言語のみ", got)
		}
	})
	t.Run("GUIではCコンパイラが要る", func(t *testing.T) {
		defer swapLookPath(t, map[string]bool{"go": true})()
		if got := missingGoBuildTools(false); len(got) != 0 {
			t.Errorf("コンソールビルドで不足が出た: %v", got)
		}
		got := missingGoBuildTools(true)
		if len(got) != 1 || !strings.Contains(got[0], "Cコンパイラ") {
			t.Errorf("不足 = %v, want Cコンパイラのみ", got)
		}
	})
	t.Run("clangでもよい", func(t *testing.T) {
		defer swapLookPath(t, map[string]bool{"go": true, "clang": true})()
		if got := missingGoBuildTools(true); len(got) != 0 {
			t.Errorf("clang があるのに不足が出た: %v", got)
		}
	})
}

// TestBuildWithGoMissingTools は、道具が足りないときにビルドへ進まず、
// Missing に表示名が入って返ることを確かめる。
func TestBuildWithGoMissingTools(t *testing.T) {
	defer swapLookPath(t, map[string]bool{})()
	dir := t.TempDir()
	src := filepath.Join(dir, "hello.nako3")
	if err := os.WriteFile(src, []byte("「こんにちは」と表示。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := buildWithGo(src, filepath.Join(dir, "hello"), true)
	if res.OK {
		t.Fatal("道具が足りないのにビルドが成功してしまった")
	}
	if len(res.Missing) != 2 {
		t.Fatalf("Missing = %v, want GoとCコンパイラの2件", res.Missing)
	}
	if !res.GUI {
		t.Error("GUI=true で呼んだのに結果の GUI が false")
	}
}

// TestPluginsForGoBuild は、コンソール用一覧に guilib が含まれず、
// GUI用にだけ加わること、元の一覧が書き換わらないことを確かめる。
func TestPluginsForGoBuild(t *testing.T) {
	before := append([]string(nil), goBuildPlugins...)
	want := []string{"nodelib", "csvlib", "mathlib", "tomllib", "inilib", "sqlitelib", "officelib", "pdflib", "imagelib", "maillib"}
	if !slices.Equal(before, want) {
		t.Fatalf("Goビルドの既定プラグイン = %v, want %v", before, want)
	}
	console := pluginsForGoBuild(false)
	if !slices.Equal(console, want) {
		t.Fatalf("コンソール用プラグイン = %v, want %v", console, want)
	}
	for _, name := range console {
		if name == "guilib" {
			t.Fatal("コンソール用に guilib が入っている")
		}
	}
	gui := pluginsForGoBuild(true)
	wantGUI := append(append([]string(nil), want...), "guilib")
	if !slices.Equal(gui, wantGUI) {
		t.Fatalf("GUI用プラグイン = %v, want %v", gui, wantGUI)
	}
	console[0] = "changed"
	gui[0] = "changed"
	found := false
	for _, name := range gui {
		if name == "guilib" {
			found = true
		}
	}
	if !found {
		t.Fatal("GUI用に guilib が入っていない")
	}
	if strings.Join(before, ",") != strings.Join(goBuildPlugins, ",") {
		t.Fatal("元の goBuildPlugins が書き換わった")
	}
}

// TestGoBuildNativeHelpMatchesDocs は、埋め込みヘルプと正本
// docs/gobuild-native.md が一致すること (ドリフト防止) と、
// Issue #426 が求める3点 (Goのインストール、GitHubからのソース取得、
// GUIにはCコンパイラが必要) が書かれていることを確かめる。
func TestGoBuildNativeHelpMatchesDocs(t *testing.T) {
	help := goBuildNativeHelp()
	docsPath := filepath.Join(repoRoot(t), "docs", "gobuild-native.md")
	docs, err := os.ReadFile(docsPath)
	if err != nil {
		t.Fatalf("docs/gobuild-native.md が読めない: %v", err)
	}
	if help != string(docs) {
		t.Error("埋め込みヘルプが docs/gobuild-native.md と一致しない")
	}
	for _, want := range []string{"Go言語のインストール", "GitHub", "Cコンパイラ"} {
		if !strings.Contains(help, want) {
			t.Errorf("ヘルプに %q の説明がない", want)
		}
	}
}

// TestGoModContentForBuildWebViewReplace は、GUIビルドの一時 go.mod に
// 同梱 webview_go への replace が入ることを確かめる。依存先の replace は
// 伝播しないため、これが無いと上流の webview_go が取得されてしまう。
func TestGoModContentForBuildWebViewReplace(t *testing.T) {
	srcDir := filepath.Join(t.TempDir(), "source checkout")
	webviewDir := filepath.Join(srcDir, "third_party", "webview_go")

	console := goModContentForBuild(srcDir, "")
	if strings.Contains(console, "webview_go") {
		t.Errorf("コンソール用 go.mod に webview_go の replace が入った:\n%s", console)
	}
	gui := goModContentForBuild(srcDir, webviewDir)
	token := replacePathToken(t, gui[strings.Index(gui, "replace github.com/webview"):])
	got, err := strconv.Unquote(token)
	if err != nil {
		t.Fatalf("webview_go の replace 先が引用として解釈できない: %v", err)
	}
	if want := filepath.ToSlash(webviewDir); got != want {
		t.Errorf("webview_go の replace 先 = %q, want %q", got, want)
	}
}

// TestWebViewDirForBuild は、同梱 webview_go がある場合だけ場所が
// 返ることを確かめる。
func TestWebViewDirForBuild(t *testing.T) {
	srcDir := t.TempDir()
	if got := webviewDirForBuild(srcDir, true); got != "" {
		t.Errorf("同梱が無いのに %q が返った", got)
	}
	cand := filepath.Join(srcDir, "third_party", "webview_go")
	if err := os.MkdirAll(cand, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := webviewDirForBuild(srcDir, false); got != "" {
		t.Errorf("コンソールビルドで %q が返った", got)
	}
	if got := webviewDirForBuild(srcDir, true); got != cand {
		t.Errorf("GUIビルド = %q, want %q", got, cand)
	}
}

// TestWebkitGTKBuildTag は、WebKitGTK 4.1 だけの環境でのみ
// ビルドタグが選ばれることを確かめる。
func TestWebkitGTKBuildTag(t *testing.T) {
	cases := []struct {
		goos         string
		has40, has41 bool
		want         string
	}{
		{"linux", false, true, "webkit2gtk_4_1"},
		{"linux", true, true, ""},
		{"linux", true, false, ""},
		{"linux", false, false, ""},
		{"darwin", false, true, ""},
		{"windows", false, true, ""},
	}
	for _, tc := range cases {
		if got := webkitGTKBuildTag(tc.goos, tc.has40, tc.has41); got != tc.want {
			t.Errorf("webkitGTKBuildTag(%q, %v, %v) = %q, want %q", tc.goos, tc.has40, tc.has41, got, tc.want)
		}
	}
}

// TestSourceCacheStale は、ダウンロード済みソースの版記録による
// 取り直し判定を確かめる。記録のないフォルダは対象外。
func TestSourceCacheStale(t *testing.T) {
	dir := t.TempDir()
	if sourceCacheStale(dir) {
		t.Error("記録がないのに stale と判定された")
	}
	if err := os.WriteFile(sourceVersionPath(dir), []byte(appVersion), 0o644); err != nil {
		t.Fatal(err)
	}
	if sourceCacheStale(dir) {
		t.Error("現在の版なのに stale と判定された")
	}
	if err := os.WriteFile(sourceVersionPath(dir), []byte("0.0.0-old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !sourceCacheStale(dir) {
		t.Error("古い版なのに stale と判定されなかった")
	}
}

// TestBuildWithGoGUIProgram は、GUIビルドで『ウィンドウ作成』を使う
// プログラムがビルドできることを確かめる (Issue #426)。ウィンドウは
// 開かない (ビルドのみ)。コンソールビルドでは同じプログラムが
// 命令不足で失敗することもあわせて確かめる。
func TestBuildWithGoGUIProgram(t *testing.T) {
	if testing.Short() {
		t.Skip("go mod tidy/go build; skipped under -short")
	}
	root := repoRoot(t)
	restore := swapSourceDir(t, func() (string, error) { return root, nil })
	defer restore()

	dir := t.TempDir()
	src := filepath.Join(dir, "win.nako3")
	code := "「https://example.com」のウィンドウ作成。\n"
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}

	// コンソールビルドでは guilib が無いので失敗するはず。
	if res := buildWithGo(src, filepath.Join(dir, "win-console"), false); res.OK {
		t.Fatal("コンソールビルドで『ウィンドウ作成』がビルドできてしまった")
	}

	res := buildWithGo(src, filepath.Join(dir, "win-gui"), true)
	if !res.OK {
		t.Fatalf("GUIビルドに失敗した: %s", res.Error)
	}
	if !res.GUI {
		t.Fatal("GUIビルドなのに結果の GUI が false")
	}
	if _, err := os.Stat(res.Path); err != nil {
		t.Fatalf("成果物がない: %v", err)
	}
}

// TestBuildWithGoGUIConsoleProgramRuns は、GUIビルドでも通常の
// プログラムがビルドでき、実行できることを確かめる。
func TestBuildWithGoGUIConsoleProgramRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("go mod tidy/go build; skipped under -short")
	}
	root := repoRoot(t)
	restore := swapSourceDir(t, func() (string, error) { return root, nil })
	defer restore()

	dir := t.TempDir()
	src := filepath.Join(dir, "hello.nako3")
	if err := os.WriteFile(src, []byte("「こんにちは、GUIビルド！」と表示。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := buildWithGo(src, filepath.Join(dir, "hello"), true)
	if !res.OK {
		t.Fatalf("GUIビルドに失敗した: %s", res.Error)
	}
	outBytes, err := exec.Command(res.Path).CombinedOutput()
	if err != nil {
		t.Fatalf("ビルドした実行ファイルが動かない: %v\n%s", err, outBytes)
	}
	if string(outBytes) != "こんにちは、GUIビルド！\n" {
		t.Fatalf("出力が違う: %q", outBytes)
	}
}

// TestBuildWithGoConfigPlugins はエディタのメニュー経由の実ビルドで、
// TOML と INI の命令がコンソール版・GUI版とも利用できることを確かめる。
func TestBuildWithGoConfigPlugins(t *testing.T) {
	if testing.Short() {
		t.Skip("go mod tidy/go build; skipped under -short")
	}
	root := repoRoot(t)
	restore := swapSourceDir(t, func() (string, error) { return root, nil })
	defer restore()

	dir := t.TempDir()
	src := filepath.Join(dir, "config.nako3")
	code := `A=『title = "hoge"』のTOML取得
A["title"]を表示
B=『k=v』のINI取得
B["k"]を表示
`
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		gui  bool
	}{
		{name: "console"},
		{name: "gui", gui: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := buildWithGo(src, filepath.Join(dir, tc.name), tc.gui)
			if !res.OK || res.GUI != tc.gui {
				t.Fatalf("ビルドに失敗した: %+v", res)
			}
			got, err := exec.Command(res.Path).CombinedOutput()
			if err != nil || string(got) != "hoge\nv\n" {
				t.Fatalf("出力が違う: got %q, err %v", got, err)
			}
		})
	}
}
