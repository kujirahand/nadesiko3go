package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/bundle"
	"github.com/kujirahand/nadesiko3go/internal/cliutil"
	"github.com/kujirahand/nadesiko3go/internal/doctest"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

func TestRunHelp(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"--help"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "gonako compat run") {
		t.Fatalf("ヘルプにcompat runがありません: %q", stdout.String())
	}
}

func TestRunCompatCommands(t *testing.T) {
	source := filepath.Join(t.TempDir(), "command_list.json")
	data := `[{"plugin":"plugin_system","type":"関数","name":"表示"},{"plugin":"plugin_system","type":"関数","name":"本家のみ"}]`
	if err := os.WriteFile(source, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := run([]string{"compat", "commands", "--source", source, "--source-ref", "test-ref"}, &stdout, &stderr); err != nil {
		t.Fatalf("compat commands: %v; stderr=%s", err, stderr.String())
	}
	for _, want := range []string{"比較元コミット: test-ref", "未実装 (1):\n  本家のみ", "Go版のみ"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("出力に%qがありません:\n%s", want, stdout.String())
		}
	}
}

func TestRunRejectsUnknownCommand(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := run([]string{"unknown"}, &stdout, &stderr); err == nil {
		t.Fatal("不明なコマンドでエラーになりませんでした")
	}
}

func TestRunInline(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"-e", "「やあ」と表示"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(out.String(), "\n"); got != "やあ" {
		t.Errorf("出力 = %q, want \"やあ\"", got)
	}
}

func TestRunFileFromDisk(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.nako3")
	if err := os.WriteFile(path, []byte("3回\n回数を表示\nここまで"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"run", path}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(out.String(), "\n"); got != "1\n2\n3" {
		t.Errorf("出力 = %q, want \"1\\n2\\n3\"", got)
	}
}

func TestRunFileDirect(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "direct.nako3")
	if err := os.WriteFile(path, []byte("A=コマンドライン\n「引数: {A}」と表示"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{path, "foo", "bar"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(out.String(), "\n"); got != "引数: foo,bar" {
		t.Errorf("出力 = %q, want \"引数: foo,bar\"", got)
	}
}

func TestRunFileWithShebang(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shebang.nako3")
	code := "#!/usr/bin/env gonako\n「shebang動いた」と表示"
	if err := os.WriteFile(path, []byte(code), 0o755); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{path}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(out.String(), "\n"); got != "shebang動いた" {
		t.Errorf("出力 = %q, want \"shebang動いた\"", got)
	}
}

// TestRunRequiresLocalFile は、`!「file」を取込` でローカルの.nako3ファイル
// を読み込み、取り込んだ関数を呼び出せることを確認する (#58)。
func TestRunRequiresLocalFile(t *testing.T) {
	dir := t.TempDir()
	lib := "●（Aを）二倍表示とは\n    (A*2)を表示\nここまで"
	if err := os.WriteFile(filepath.Join(dir, "lib.nako3"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	main := "!「./lib.nako3」を取込。\n21を二倍表示。"
	path := filepath.Join(dir, "main.nako3")
	if err := os.WriteFile(path, []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"run", path}, &out, &errOut); err != nil {
		t.Fatalf("run: %v; stderr=%s", err, errOut.String())
	}
	if got := strings.TrimRight(out.String(), "\n"); got != "42" {
		t.Errorf("出力 = %q, want \"42\"", got)
	}
}

// TestRunRequiresDedupesAndAllowsCircular は、同じファイルを（直接2回、
// または循環取込を通じて）何度取り込んでも一度しか読み込まれないことを
// 確認する。本家TypeScript版のNakoRequireLoaderのグローバルなinclude
// guardと同じ挙動。
func TestRunRequiresDedupesAndAllowsCircular(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a.nako3": "!「./b.nako3」を取込。\n●A命令とは\n    「A」と表示\n    B命令\nここまで",
		"b.nako3": "!「./a.nako3」を取込。\n●B命令とは\n    「B」と表示\nここまで",
	}
	for name, code := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(code), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	main := "!「./a.nako3」を取込。\n!「./a.nako3」を取込。\nA命令。"
	path := filepath.Join(dir, "main.nako3")
	if err := os.WriteFile(path, []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"run", path}, &out, &errOut); err != nil {
		t.Fatalf("run: %v; stderr=%s", err, errOut.String())
	}
	if got := strings.TrimRight(out.String(), "\n"); got != "A\nB" {
		t.Errorf("出力 = %q, want \"A\\nB\"", got)
	}
}

// TestRunRequiresMissingFileReportsError は、存在しない取込先ファイルが
// Goのエラーそのままではなくなでしこのエラーとして報告されることを確認する。
func TestRunRequiresMissingFileReportsError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.nako3")
	if err := os.WriteFile(path, []byte("!「no_such_file.nako3」を取込。"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	err := run([]string{"run", path}, &out, &errOut)
	if err == nil {
		t.Fatal("存在しないファイルの取込でエラーになりませんでした")
	}
	if !strings.Contains(err.Error(), "no_such_file.nako3") {
		t.Errorf("エラー = %v, ファイル名を含んでいません", err)
	}
}

// TestRunRequiresDedupesRelativeAndAbsolutePaths は、同じファイルを相対パス
// と絶対パスの両方で取込しても一度しか読み込まれないことを確認する
// (PR #61 レビュー指摘の回帰テスト)。
func TestRunRequiresDedupesRelativeAndAbsolutePaths(t *testing.T) {
	dir := t.TempDir()
	side := filepath.Join(dir, "side.nako3")
	if err := os.WriteFile(side, []byte("「LOAD」と表示"), 0o644); err != nil {
		t.Fatal(err)
	}
	main := fmt.Sprintf("!「./side.nako3」を取込。\n!「%s」を取込。\n", side)
	path := filepath.Join(dir, "main.nako3")
	if err := os.WriteFile(path, []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relPath, err := filepath.Rel(workDir, path)
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"run", relPath}, &out, &errOut); err != nil {
		t.Fatalf("run: %v; stderr=%s", err, errOut.String())
	}
	if got := strings.TrimRight(out.String(), "\n"); got != "LOAD" {
		t.Errorf("出力 = %q, want \"LOAD\"（相対パスと絶対パスの取込は同一ファイルとして1回だけ実行されるべき）", got)
	}
}

func TestRunVersion(t *testing.T) {
	for _, flag := range []string{"version", "-v", "--version"} {
		var out, errOut bytes.Buffer
		if err := run([]string{flag}, &out, &errOut); err != nil {
			t.Fatalf("%s failed: %v", flag, err)
		}
		if !strings.HasPrefix(out.String(), "gonako v"+Version) {
			t.Errorf("%s 出力 = %q", flag, out.String())
		}
	}
}

// TestRunReportsNakoError pins that a program's own error comes back as a
// nadesiko message rather than a Go one.
func TestRunReportsNakoError(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run([]string{"-e", "「わざと」でエラー発生"}, &out, &errOut)
	if err == nil {
		t.Fatal("エラーになるはずが成功した")
	}
	if got := err.Error(); got != "[実行時エラー]main.nako3(1行目): わざと" {
		t.Errorf("Error() = %q", got)
	}
}

func TestRunNeedsAFile(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"run"}, &out, &errOut); err == nil {
		t.Error("ファイル名なしのrunが通ってしまった")
	}
}

func TestExistingDocTestTargetsSkipsMissingOptionalPaths(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "fixtures")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}

	got := cliutil.ExistingDocTestTargets([]string{filepath.Join(dir, "manual"), existing})
	if len(got) != 1 || got[0] != existing {
		t.Fatalf("existingDocTestTargets = %v, want [%s]", got, existing)
	}
}

// TestBuildAndRunBundle pins the whole packaging path from the command line:
// build a program with resources, then run the result somewhere the resources
// do not exist.
func TestBuildAndRunBundle(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("data/msg.txt", "同梱の中身")
	write("app.nako3", "A=「data/msg.txt」を開く\n「読めた: {A}」と表示")
	// 土台のランタイムは中身を問わない。バイト列を後ろに足すだけ。
	write("runtime", "ランタイムの代わり")

	previous, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(previous)

	var out, errOut bytes.Buffer
	args := []string{"build", "app.nako3", "--resource", "./data", "--runtime", "runtime", "--out", "packed"}
	if err := run(args, &out, &errOut); err != nil {
		t.Fatalf("build: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "packed を作りました") {
		t.Errorf("build の出力 = %q", out.String())
	}

	packed, err := bundle.Open(filepath.Join(dir, "packed"))
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()

	// リソースの実体がない場所で動かす
	elsewhere := t.TempDir()
	if err := os.Chdir(elsewhere); err != nil {
		t.Fatal(err)
	}
	var ranOut bytes.Buffer
	host := vm.NewCUIHost(&ranOut, strings.NewReader(""), nil)
	host.Bundle = packed
	if err := vm.RunCompiled(packed.Program, host); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(ranOut.String(), "\n"); got != "読めた: 同梱の中身" {
		t.Errorf("実行結果 = %q", got)
	}
}

// TestBuildAcceptsFileNameEitherSide pins that the source can be written
// before or after the options, which the flag package alone does not allow.
func TestBuildAcceptsFileNameEitherSide(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"app.nako3": "1を表示",
		"runtime":   "ランタイムの代わり",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	previous, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(previous)

	orders := [][]string{
		{"build", "app.nako3", "--runtime", "runtime", "--out", "a"},
		{"build", "--runtime", "runtime", "--out", "b", "app.nako3"},
		{"build", "--runtime=runtime", "app.nako3", "--out=c"},
	}
	for _, args := range orders {
		var out, errOut bytes.Buffer
		if err := run(args, &out, &errOut); err != nil {
			t.Errorf("%v: %v (%s)", args, err, errOut.String())
		}
	}
}

func TestBuildList(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "res"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "res/data.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.nako3"), []byte("1を表示"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runtime"), []byte("ランタイム"), 0o644); err != nil {
		t.Fatal(err)
	}

	previous, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(previous)

	var out, errOut bytes.Buffer
	if err := run([]string{"build", "app.nako3", "--resource", "./res", "--runtime", "runtime", "--out", "pkg"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}

	var listOut, listErr bytes.Buffer
	if err := run([]string{"build", "--list", "pkg"}, &listOut, &listErr); err != nil {
		t.Fatalf("build --list: %v", err)
	}
	if !strings.Contains(listOut.String(), "プログラム: app.nako3") || !strings.Contains(listOut.String(), "res/data.txt") {
		t.Errorf("list output = %q", listOut.String())
	}
}

// TestBuildIncludeSymlink pins the --include-symlink flag end to end: without
// it a link reaching outside the resource folder fails the build, with it the
// link's target is packed under the link's name (Issue #263)。
func TestBuildIncludeSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "res"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "outside.txt"), []byte("外部の実体"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "outside.txt"), filepath.Join(dir, "res", "link.txt")); err != nil {
		t.Skipf("シンボリックリンクを作れない環境なので飛ばす: %v", err)
	}
	for name, body := range map[string]string{
		"app.nako3": "1を表示",
		"runtime":   "ランタイムの代わり",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	previous, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(previous)

	var out, errOut bytes.Buffer
	args := []string{"build", "app.nako3", "--resource", "./res", "--runtime", "runtime", "--out", "pkg"}
	if err := run(args, &out, &errOut); err == nil {
		t.Fatal("オプションなしではフォルダ外リンクでエラーになるはず")
	}

	out.Reset()
	errOut.Reset()
	args = append(args, "--include-symlink")
	if err := run(args, &out, &errOut); err != nil {
		t.Fatalf("build --include-symlink: %v (%s)", err, errOut.String())
	}
	// 範囲外を指すリンクは警告を出す (Issue #263 のレビュー指定)
	if !strings.Contains(errOut.String(), "警告") {
		t.Errorf("警告が stderr に出ていない: %q", errOut.String())
	}

	packed, err := bundle.Open(filepath.Join(dir, "pkg"))
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()
	got, ok := packed.ReadResource("res/link.txt")
	if !ok {
		t.Fatalf("res/link.txt が見つからない (入っているのは %v)", packed.Resources())
	}
	if string(got) != "外部の実体" {
		t.Errorf("res/link.txt = %q, want 外部の実体", got)
	}
}

func TestBundledExitCode(t *testing.T) {
	dir := t.TempDir()
	code := "3で強制終了"
	prog, err := vm.CompileProgram(code, "exit.nako3")
	if err != nil {
		t.Fatal(err)
	}
	packedPath := filepath.Join(dir, "packed")
	if err := bundle.Build(packedPath, filepath.Join(dir, "rt"), prog, "exit.nako3", ""); err != nil {
		// rt doesn't exist, create it first
		_ = os.WriteFile(filepath.Join(dir, "rt"), []byte("rt"), 0o755)
		if err := bundle.Build(packedPath, filepath.Join(dir, "rt"), prog, "exit.nako3", ""); err != nil {
			t.Fatal(err)
		}
	}
	packed, err := bundle.Open(packedPath)
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()

	var buf bytes.Buffer
	host := vm.NewCUIHost(&buf, strings.NewReader(""), nil)
	host.Bundle = packed
	err = vm.RunCompiled(packed.Program, host)
	if err != nil {
		t.Fatalf("RunCompiled returned unexpected error: %v", err)
	}
	if !host.Exited || host.ExitCode != 3 {
		t.Errorf("host.Exited = %v, host.ExitCode = %d, want true, 3", host.Exited, host.ExitCode)
	}
}

// TestBuildOutputNotIncludedInResources pins Issue #209: when the output file
// lives inside the resource folder, it must not be packed into itself.
func TestBuildOutputNotIncludedInResources(t *testing.T) {
	dir := t.TempDir()
	resDir := filepath.Join(dir, "res")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resDir, "data.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.nako3"), []byte("1を表示"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runtime"), []byte("ランタイム"), 0o644); err != nil {
		t.Fatal(err)
	}

	previous, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(previous)

	// 出力先をリソースフォルダ内にする (Issue #209 の再現条件)
	outPath := filepath.Join("res", "myapp")
	var out, errOut bytes.Buffer
	if err := run([]string{"build", "app.nako3", "--resource", "./res", "--runtime", "runtime", "--out", outPath}, &out, &errOut); err != nil {
		t.Fatalf("build: %v; stderr=%s", err, errOut.String())
	}

	// 同梱一覧を確認
	var listOut, listErr bytes.Buffer
	if err := run([]string{"build", "--list", outPath}, &listOut, &listErr); err != nil {
		t.Fatalf("build --list: %v", err)
	}
	listStr := listOut.String()
	// data.txt は含まれているべき
	if !strings.Contains(listStr, "res/data.txt") {
		t.Errorf("list output should contain res/data.txt, got %q", listStr)
	}
	// myapp (出力自身) は含まれてはいけない
	if strings.Contains(listStr, "myapp") {
		t.Errorf("list output should not contain the output itself (myapp), got %q", listStr)
	}
}

func TestLintOK(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ok.nako3")
	if err := os.WriteFile(path, []byte("「やあ」と表示。"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"lint", path}, &out, &errOut); err != nil {
		t.Fatalf("lint: %v; stderr=%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "文法エラーはありません") {
		t.Errorf("出力 = %q", out.String())
	}
}

func TestLintSyntaxError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.nako3")
	if err := os.WriteFile(path, []byte("もし1=1ならば\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"lint", path}, &out, &errOut); err == nil {
		t.Fatal("文法エラーのあるファイルでエラーになりませんでした")
	}
}

func TestFormatPrintsToStdoutByDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.nako3")
	original := "もし、1=1ならば\n「やあ」と表示。\nここまで\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"format", path}, &out, &errOut); err != nil {
		t.Fatalf("format: %v; stderr=%s", err, errOut.String())
	}
	want := "もし、1 = 1ならば\n    「やあ」と表示。\nここまで\n"
	if out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Errorf("--forceなしでファイルが書き換わりました: %q", got)
	}
}

func TestFormatForceWritesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.nako3")
	original := "もし、1=1ならば\n「やあ」と表示。\nここまで\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"format", "--force", path}, &out, &errOut); err != nil {
		t.Fatalf("format --force: %v; stderr=%s", err, errOut.String())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "もし、1 = 1ならば\n    「やあ」と表示。\nここまで\n"
	if string(got) != want {
		t.Errorf("ファイルの内容 = %q, want %q", got, want)
	}

	// 整形済みなら2回目は変更なしと報告する
	out.Reset()
	if err := run([]string{"format", "-f", path}, &out, &errOut); err != nil {
		t.Fatalf("format -f: %v; stderr=%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "変更はありません") {
		t.Errorf("出力 = %q", out.String())
	}
}

// TestFormatDoesNotConfuseRequiredFileLineNumbers は、『!「file」を取込』で
// 展開される取込先ファイルの行番号(そちらも0始まりなので本体の行番号と
// 衝突しうる)が、本体側のインデント計算に紛れ込まないことを確かめる
// (取込先ファイルのトップレベルの行が、本体のもし文の中の同じ行番号の
// 文を、より浅い深さで上書きしてしまう不具合の回帰テスト)。
func TestFormatDoesNotConfuseRequiredFileLineNumbers(t *testing.T) {
	dir := t.TempDir()
	lib := "「lib1」と表示。\n「lib2」と表示。\n「lib3」と表示。\n"
	if err := os.WriteFile(filepath.Join(dir, "lib.nako3"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	main := "!「./lib.nako3」を取込。\n" +
		"もし、1=1ならば\n" +
		"「A」と表示。\n" +
		"「B」と表示。\n" +
		"「C」と表示。\n" +
		"ここまで\n"
	path := filepath.Join(dir, "main.nako3")
	if err := os.WriteFile(path, []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"format", path}, &out, &errOut); err != nil {
		t.Fatalf("format: %v; stderr=%s", err, errOut.String())
	}
	want := "!「./lib.nako3」を取込。\n" +
		"もし、1 = 1ならば\n" +
		"    「A」と表示。\n" +
		"    「B」と表示。\n" +
		"    「C」と表示。\n" +
		"ここまで\n"
	if out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
}

// --forceでの書き戻しは、既存ファイルのパーミッションを保つ(一時ファイル
// を作ってリネームする実装なので、既定のパーミッションで新規作成される
// ことがないかを確かめる)。
func TestFormatForcePreservesFileMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.nako3")
	original := "もし、1=1ならば\n「やあ」と表示。\nここまで\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"format", "--force", path}, &out, &errOut); err != nil {
		t.Fatalf("format --force: %v; stderr=%s", err, errOut.String())
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("パーミッション = %v, want %v", info.Mode().Perm(), os.FileMode(0o600))
	}
}

// 行末の『:』でブロックを表すファイルも、構文構造を保ったまま整形できる(#120)。
func TestFormatColonSyntaxFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "colon.nako3")
	original := "3回:\n  「A」と表示。\n「終」と表示。\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"format", path}, &out, &errOut); err != nil {
		t.Fatalf("format: %v; stderr=%s", err, errOut.String())
	}
	want := "3回:\n    「A」と表示。\n「終」と表示。\n"
	if out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
}

// --colon を付けると、『ここまで』で閉じるブロックをコロン記法に書き換える。
func TestFormatColonOption(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "block.nako3")
	original := "3回\n「A」 を表示\nここまで\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"format", path, "--colon"}, &out, &errOut); err != nil {
		t.Fatalf("format --colon: %v; stderr=%s", err, errOut.String())
	}
	want := "3回:\n    「A」を表示\n"
	if out.String() != want {
		t.Errorf("出力 = %q, want %q", out.String(), want)
	}
}

// インデント構文でも、デデントした行がブロックの外に出たままであることを確かめる。
func TestFormatKeepsIndentSyntaxMeaning(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "indent.nako3")
	original := "!インデント構文\n3回\n    「A」と表示。\n「終わり」と表示。\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"format", path}, &out, &errOut); err != nil {
		t.Fatalf("format: %v", err)
	}
	if out.String() != original {
		t.Errorf("出力 = %q, want %q", out.String(), original)
	}
}

// パッケージ入口のファイル名を分け、同名の内部関数を上書きしないことを確認する。
func TestRunFlatPackagesKeepNamespaces(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GONAKO_PACKAGE_PATH", dir)
	files := map[string]string{
		"alpha.nako3": "●計算とは\n「A」と表示\nここまで\n●アルファ実行とは\n計算\nここまで",
		"beta.nako3":  "●計算とは\n「B」と表示\nここまで\n●ベータ実行とは\n計算\nここまで",
		"main.nako3":  "!「alpha」を取り込む。\n!「beta.nako3」を取り込む。\nアルファ実行。\nベータ実行。",
	}
	for name, code := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out, errOut bytes.Buffer
	if err := run([]string{filepath.Join(dir, "main.nako3")}, &out, &errOut); err != nil {
		t.Fatalf("実行: %v; %s", err, errOut.String())
	}
	if out.String() != "A\nB\n" {
		t.Fatalf("名前空間が衝突しました: %q", out.String())
	}
}

// DocTest の JSON 出力をテストする。
func TestRunDocTestJSON(t *testing.T) {
	dir := t.TempDir()
	// 失敗するサンプルを作成
	text := "{{{#nako3\n「さようなら」と表示。\n### 表示結果: こんにちは\n}}}\n"
	path := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	// JSON出力で実行
	err := run([]string{"doctest", "--json", path}, &stdout, &stderr)
	if err == nil {
		t.Fatal("失敗するDocTestでエラーになりませんでした")
	}
	// JSONとしてパースできることを確認
	var report doctest.JSONReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("JSON出力がパースできません: %v\n出力: %s", err, stdout.String())
	}
	if report.Tool != "gonako-doctest" {
		t.Errorf("ツール名 = %q, want gonako-doctest", report.Tool)
	}
	if report.Count != 1 {
		t.Errorf("件数 = %d, want 1", report.Count)
	}
	if report.Failed != 1 {
		t.Errorf("失敗数 = %d, want 1", report.Failed)
	}
	if len(report.Results) != 1 {
		t.Fatalf("結果数 = %d, want 1", len(report.Results))
	}
	if report.Results[0].Expect != "こんにちは" {
		t.Errorf("期待値 = %q, want こんにちは", report.Results[0].Expect)
	}
	if report.Results[0].Actual != "さようなら" {
		t.Errorf("実際値 = %q, want さようなら", report.Results[0].Actual)
	}
}

// DocTest の JSON 出力でスキップが正しくカウントされることをテストする。
func TestRunDocTestJSONSkipped(t *testing.T) {
	dir := t.TempDir()
	// 成功するサンプルと、省略される命令（JS実行）を含むサンプル
	text := "{{{#nako3\n「こんにちは」と表示。\n### 表示結果: こんにちは\n}}}\n" +
		"{{{#nako3\n1をJS実行して表示。\n### 表示結果: 1\n}}}\n"
	path := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	// JSON出力で実行（成功するのでエラーは返らない）
	err := run([]string{"doctest", "--json", path}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("DocTestが失敗しました: %v", err)
	}
	// JSONとしてパースできることを確認
	var report doctest.JSONReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("JSON出力がパースできません: %v\n出力: %s", err, stdout.String())
	}
	if report.Count != 2 {
		t.Errorf("件数 = %d, want 2", report.Count)
	}
	if report.Passed != 1 {
		t.Errorf("成功数 = %d, want 1", report.Passed)
	}
	if report.Skipped != 1 {
		t.Errorf("省略数 = %d, want 1", report.Skipped)
	}
	if report.Failed != 0 {
		t.Errorf("失敗数 = %d, want 0", report.Failed)
	}
}

// DocTest の JSON ファイル出力をテストする。
func TestRunDocTestJSONFile(t *testing.T) {
	dir := t.TempDir()
	text := "{{{#nako3\n「さようなら」と表示。\n### 表示結果: こんにちは\n}}}\n"
	path := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	jsonFile := filepath.Join(dir, "result.json")
	var stdout, stderr bytes.Buffer
	_ = run([]string{"doctest", "--json=" + jsonFile, path}, &stdout, &stderr)
	// ファイルが作成されたことを確認
	data, err := os.ReadFile(jsonFile)
	if err != nil {
		t.Fatalf("JSONファイルが作成されていません: %v", err)
	}
	var report doctest.JSONReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("JSONファイルがパースできません: %v", err)
	}
	if report.Failed != 1 {
		t.Errorf("失敗数 = %d, want 1", report.Failed)
	}
}

// DocTest の --label カンマ区切り複数指定をテストする。
func TestRunDocTestMultipleLabels(t *testing.T) {
	dir := t.TempDir()
	text := "{{{#nako3\n1を表示\n### 表示結果: 1\n}}}\n" +
		"{{{#nako3\n2を表示\n### L表示結果: 2\n}}}\n" +
		"{{{#nako3\n3を表示\n### GO表示結果: 3\n}}}\n"
	path := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	// 表示結果とL表示結果の両方を対象にする
	if err := run([]string{"doctest", "--label", "表示結果,L表示結果", path}, &stdout, &stderr); err != nil {
		t.Fatalf("doctest: %v; stderr=%s", err, stderr.String())
	}
	// 2件成功するはず
	if !strings.Contains(stdout.String(), "2件成功") {
		t.Errorf("出力に '2件成功' がありません: %s", stdout.String())
	}
}

// DocTest の --usage をテストする。
func TestRunDocTestUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"doctest", "--usage"}, &stdout, &stderr); err != nil {
		t.Fatalf("doctest --usage: %v", err)
	}
	if !strings.Contains(stdout.String(), "DocTest の使い方") {
		t.Errorf("出力に使い方がありません: %s", stdout.String())
	}
}

// TestHTMLBundleReportsKind は、HTML種バンドルを開いたときにKindが正しく
// 設定され、Programがnilになることを確認する（Issue #198 の前提条件）。
func TestHTMLBundleReportsKind(t *testing.T) {
	dir := t.TempDir()
	// リソースフォルダにindex.htmlを作成
	resDir := filepath.Join(dir, "html")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resDir, "index.html"), []byte("<html><body>test</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	// ランタイムの代わり
	runtimePath := filepath.Join(dir, "runtime")
	if err := os.WriteFile(runtimePath, []byte("ランタイム"), 0o755); err != nil {
		t.Fatal(err)
	}
	// HTML種バンドルを作成
	outPath := filepath.Join(dir, "html_app")
	spec := bundle.Spec{
		Kind:        bundle.KindHTML,
		Entry:       "index.html",
		Title:       "テストHTMLアプリ",
		ResourceDir: resDir,
	}
	if err := bundle.BuildSpec(outPath, runtimePath, spec); err != nil {
		t.Fatal(err)
	}
	// バンドルを開いてKindとProgramを確認
	packed, err := bundle.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer packed.Close()
	if packed.Kind != bundle.KindHTML {
		t.Errorf("Kind = %q, want %q", packed.Kind, bundle.KindHTML)
	}
	if packed.Program != nil {
		t.Errorf("Program = %v, want nil（HTML種バンドルにプログラムはない）", packed.Program)
	}
	if packed.Entry != "index.html" {
		t.Errorf("Entry = %q, want index.html", packed.Entry)
	}
}

// TestHTMLBundleCUIRejects は、HTML種バンドルをCUIで実行したときに
// panicせず明示的なエラーメッセージを返すことを確認する（Issue #198）。
func TestHTMLBundleCUIRejects(t *testing.T) {
	if testing.Short() {
		t.Skip("go build が必要なので --short では飛ばす")
	}
	dir := t.TempDir()
	// リソースフォルダにindex.htmlを作成
	resDir := filepath.Join(dir, "html")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resDir, "index.html"), []byte("<html><body>test</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// gonakoバイナリをビルド
	gonakoPath := filepath.Join(dir, "gonako")
	buildCmd := exec.Command("go", "build", "-o", gonakoPath, ".")
	buildCmd.Dir = filepath.Join(findRepoRoot(t), "cmd", "gonako")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build 失敗: %v\n%s", err, out)
	}

	// HTML種バンドルを作成（gonakoをランタイムとして使用）
	htmlAppPath := filepath.Join(dir, "html_app")
	spec := bundle.Spec{
		Kind:        bundle.KindHTML,
		Entry:       "index.html",
		Title:       "テストHTMLアプリ",
		ResourceDir: resDir,
	}
	if err := bundle.BuildSpec(htmlAppPath, gonakoPath, spec); err != nil {
		t.Fatal(err)
	}

	// HTML種バンドルを実行してエラーになることを確認
	cmd := exec.Command(htmlAppPath)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("HTML種バンドルを実行してもエラーになりませんでした")
	}
	// panicではなく明示的なエラーメッセージが出ることを確認
	if strings.Contains(string(out), "panic") {
		t.Errorf("panicが発生しました（明示的なエラーになるべき）:\n%s", out)
	}
	if !strings.Contains(string(out), "GUI用") {
		t.Errorf("エラーメッセージに「GUI用」がありません:\n%s", out)
	}
}

// findRepoRoot はテスト実行中のリポジトリルートを返す。
func findRepoRoot(t *testing.T) string {
	t.Helper()
	// go.mod を探す
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod が見つかりません")
		}
		dir = parent
	}
}
