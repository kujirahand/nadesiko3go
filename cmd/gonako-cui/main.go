package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/bundle"
	"github.com/kujirahand/nadesiko3go/internal/cliopt"
	"github.com/kujirahand/nadesiko3go/internal/cliutil"
	"github.com/kujirahand/nadesiko3go/internal/compat"
	"github.com/kujirahand/nadesiko3go/internal/doctest"
	"github.com/kujirahand/nadesiko3go/internal/version"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

// Version is the current release version of gonako-cui.
var Version = version.Version

const usage = `gonako-cui - なでしこ3 Go言語版 (軽量CUI版)

使い方:
  gonako-cui <ファイル> [引数...]       なでしこのプログラムを実行する
  gonako-cui run <ファイル> [引数...]   なでしこのプログラムを実行する
  gonako-cui -e <プログラム> [引数...]  その場でプログラムを実行する
  gonako-cui build <ファイル> [オプション] 単一の実行ファイルに固める
  gonako-cui doctest [パス...]          DocTestのサンプルを実行して確かめる
  gonako-cui compat run [--cases DIR] [--out DIR]
  gonako-cui version                    バージョン情報を表示する

ファイル名に - を指定すると標準入力から読み込みます。

実行のオプション:
  --longtime-error ファイルやプログラムの前に指定すると、命令数の上限に
                   達したときに継続するか尋ねず、エラーで停止する
                   (既定では上限に達したら継続するか質問する)

build のオプション:
  --out NAME       出力する実行ファイル名 (既定: ソース名から作る)
  --resource DIR   同梱するリソースのフォルダ
  --runtime PATH   土台にするランタイム (既定: 実行中のgonako-cui)
                   他のOS向けのランタイムを指定すれば、そのOS向けに固められる
  --list           同梱されているリソースの一覧を表示する
  --include-symlink
                   フォルダ外を指すシンボリックリンクも、警告を出して
                   リンク先を辿って梱包する (既定ではエラー)

doctest のオプション:
  --max N          失敗の詳細を表示する件数 (既定: 10、0で全件)
  --runtime PATH   サンプルを実行するランタイム (既定: 内蔵VM)
  --subcommand NAME ランタイムに渡すサブコマンド (例: run → lnako run ファイル)
  --label NAME     対象にする表示結果ラベル (既定: 表示結果とGO表示結果。カンマ区切りで複数指定可)
  --json[=FILE]    失敗した結果をJSONで出力する (ファイル名を省略すると標準出力)
  --usage          使い方を表示する
  パスを省略すると manual/plugin_system と testdata/doctest を対象にします。
`

// runInline runs a program given on the command line.
func runInline(args []string, stdout, stderr io.Writer, longtimeError bool) error {
	if len(args) == 0 {
		return errors.New("実行するプログラムを指定してください")
	}
	host := vm.NewCUIHost(stdout, os.Stdin, args[1:])
	host.Err = stderr
	options := vm.DefaultOptions()
	options.LongtimeError = longtimeError
	return cliutil.Finish(vm.RunProgramWithOptions(args[0], "main.nako3", host, options), host)
}

// buildBundle packs a program, and optionally a folder of resources, onto the
// end of a runtime executable.
func buildBundle(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	flags.SetOutput(stderr)
	out := flags.String("out", "", "出力する実行ファイル名")
	resource := flags.String("resource", "", "同梱するリソースのフォルダ")
	runtimePath := flags.String("runtime", "", "土台にするランタイム")
	list := flags.Bool("list", false, "同梱されているリソースの一覧を表示する")
	includeSymlink := flags.Bool("include-symlink", false, "フォルダ外のシンボリックリンクもリンク先を辿って梱包する")
	source, rest := splitSource(args)
	if err := flags.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if source == "" && flags.NArg() > 0 {
		source = flags.Arg(0)
	}
	if *list {
		if source == "" {
			return errors.New("一覧を表示する実行ファイルを指定してください")
		}
		packed, err := bundle.Open(source)
		if err != nil {
			return fmt.Errorf("バンドルを読み込めません: %w", err)
		}
		defer packed.Close()
		fmt.Fprintf(stdout, "プログラム: %s\n", packed.Name)
		resources := packed.Resources()
		if len(resources) == 0 {
			fmt.Fprintln(stdout, "同梱リソース: なし")
		} else {
			fmt.Fprintln(stdout, "同梱リソース:")
			for _, r := range resources {
				fmt.Fprintf(stdout, "  %s\n", r)
			}
		}
		return nil
	}
	if source == "" || flags.NArg() > 0 {
		return errors.New("固めるファイルを1つ指定してください")
	}

	code, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("ファイル『%s』を読み込めません: %w", source, err)
	}
	prog, err := vm.CompileProgram(string(code), source)
	if err != nil {
		return err
	}

	if *runtimePath == "" {
		self, err := os.Executable()
		if err != nil {
			return fmt.Errorf("ランタイムの場所が分かりません: %w", err)
		}
		*runtimePath = self
	}
	if *out == "" {
		*out = cliutil.DefaultOutputName(source, *runtimePath)
	}

	// 出力ファイルがリソースフォルダ内にあっても同梱しないようにする (Issue #209)
	outAbs, err := filepath.Abs(*out)
	if err != nil {
		return fmt.Errorf("出力パスを解決できません: %w", err)
	}
	skip := map[string]bool{outAbs: true}

	if err := bundle.BuildSpec(*out, *runtimePath, bundle.Spec{
		Kind:           bundle.KindProgram,
		Program:        prog,
		Name:           source,
		ResourceDir:    *resource,
		IncludeSymlink: *includeSymlink,
		Skip:           skip,
		Warn: func(format string, args ...any) {
			fmt.Fprintf(stderr, "警告: "+format+"\n", args...)
		},
	}); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s を作りました\n", *out)
	return nil
}

func splitSource(args []string) (source string, rest []string) {
	valueExpected := false
	for _, a := range args {
		switch {
		case valueExpected:
			valueExpected = false
		case strings.HasPrefix(a, "-"):
			name := strings.TrimLeft(strings.Split(a, "=")[0], "-")
			valueExpected = !strings.Contains(a, "=") && (name == "out" || name == "resource" || name == "runtime")
		case source == "":
			source = a
			continue
		}
		rest = append(rest, a)
	}
	return source, rest
}

var defaultDocTestTargets = []string{"manual/plugin_system", "testdata/doctest"}

func runDocTests(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("doctest", flag.ContinueOnError)
	flags.SetOutput(stderr)
	max := flags.Int("max", 10, "失敗の詳細を表示する件数 (0で全件)")
	runtimePath := flags.String("runtime", "", "サンプルを実行するランタイムのパス (省略時は内蔵VM)")
	subcommand := flags.String("subcommand", "", "ランタイムに渡すサブコマンド (例: run)")
	label := flags.String("label", "", "対象にする表示結果ラベル (カンマ区切りで複数指定可)")
	jsonOut := &cliutil.JSONFlag{}
	flags.Var(jsonOut, "json", "失敗した結果をJSONで出力する (省略時は標準出力)")
	usage := flags.Bool("usage", false, "使い方を表示する")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *usage {
		fmt.Fprint(stdout, usageDoctest)
		return nil
	}
	targets := flags.Args()
	if len(targets) == 0 {
		targets = cliutil.ExistingDocTestTargets(defaultDocTestTargets)
	}

	labels := doctest.DefaultLabels
	if *label != "" {
		// カンマ区切りで複数指定可能にする
		parts := strings.Split(*label, ",")
		labels = make([]string, 0, len(parts))
		for _, p := range parts {
			if n := doctest.NormalizeLabel(p); n != "" {
				labels = append(labels, n)
			}
		}
	}
	runOne := doctest.Run
	if *runtimePath != "" {
		resolved, err := exec.LookPath(*runtimePath)
		if err != nil {
			return fmt.Errorf("DocTestのランタイム『%s』が見つかりません: %w", *runtimePath, err)
		}
		if *subcommand != "" {
			runOne = doctest.ExternalRunner(resolved, *subcommand)
		} else {
			runOne = doctest.ExternalRunner(resolved)
		}
	} else if *subcommand != "" {
		return errors.New("--subcommand は --runtime と一緒に指定してください")
	}

	tests, err := doctest.CollectByLabel(targets, labels...)
	if err != nil {
		return fmt.Errorf("DocTest対象を読み込めません: %w", err)
	}
	if len(tests) == 0 {
		if jsonOut.Enabled() {
			return cliutil.WriteJSONReport(stdout, jsonOut.File(), "gonako-doctest", 0, 0, 0, 0, nil)
		}
		fmt.Fprintln(stdout, "[DocTest] 対象のサンプルコードがありません。")
		return nil
	}
	if !jsonOut.Enabled() {
		fmt.Fprintf(stdout, "[DocTest] %d件のサンプルコードを実行します。\n", len(tests))
	}

	root, _ := os.Getwd()
	shown, passed, skipped := 0, 0, 0
	skipReasons := map[string]int{}
	byReason := map[doctest.Failure]int{}
	var jsonResults []doctest.JSONResult
	for _, test := range tests {
		result := runOne(test)
		if result.Skipped {
			skipped++
			skipReasons[result.SkipReason]++
			continue
		}
		if result.OK {
			passed++
			continue
		}
		byReason[doctest.Classify(result)]++
		if jsonOut.Enabled() {
			jsonResults = append(jsonResults, doctest.FormatJSONResult(test, result, root))
		} else if *max == 0 || shown < *max {
			shown++
			fmt.Fprintln(stderr, doctest.FormatFailure(test, result, root))
			fmt.Fprintln(stderr)
		}
	}

	failed := len(tests) - passed - skipped

	// JSON出力モード
	if jsonOut.Enabled() {
		if err := cliutil.WriteJSONReport(stdout, jsonOut.File(), "gonako-doctest", len(tests), passed, failed, skipped, jsonResults); err != nil {
			return err
		}
		if failed > 0 {
			return fmt.Errorf("DocTestが%d件失敗しました", failed)
		}
		return nil
	}

	if failed == 0 {
		fmt.Fprintf(stdout, "[DocTest] %d件成功・%d件省略・失敗なし。\n", passed, skipped)
		for _, reason := range slices.Sorted(maps.Keys(skipReasons)) {
			fmt.Fprintf(stdout, "  %s: %d件\n", reason, skipReasons[reason])
		}
		return nil
	}
	if shown < failed {
		fmt.Fprintf(stderr, "(ほか %d件の失敗は省略しました。--max 0 で全件表示します)\n\n", failed-shown)
	}
	fmt.Fprintf(stdout, "[DocTest] %d/%d件成功 (%.1f%%)\n", passed, len(tests),
		float64(passed)/float64(len(tests))*100)
	if skipped > 0 {
		fmt.Fprintf(stdout, "  省略: %d件\n", skipped)
	}
	for _, reason := range []doctest.Failure{
		doctest.FailMissingCommand, doctest.FailMismatch,
		doctest.FailSyntax, doctest.FailRuntime,
	} {
		if n := byReason[reason]; n > 0 {
			fmt.Fprintf(stdout, "  %s: %d件\n", reason, n)
		}
	}
	return fmt.Errorf("DocTestが%d件失敗しました", failed)
}

// usageDoctest は doctest サブコマンドの使い方。
const usageDoctest = `DocTest の使い方:

gonako-cui doctest [オプション] [パス...]

オプション:
  --max N          失敗の詳細を表示する件数 (既定: 10、0で全件)
  --runtime PATH   サンプルを実行するランタイム (省略時は内蔵VM)
  --subcommand NAME ランタイムに渡すサブコマンド (例: run → lnako run ファイル)
  --label NAME     対象にする表示結果ラベル (既定: 表示結果とGO表示結果。カンマ区切りで複数指定可)
  --json[=FILE]    失敗した結果をJSONで出力する (ファイル名を省略すると標準出力)
  --usage          この使い方を表示する

パスを省略すると manual/plugin_system と testdata/doctest を対象にします。
`

func runBundled() (ran bool, err error) {
	self, err := os.Executable()
	if err != nil {
		return false, nil
	}
	packed, err := bundle.Open(self)
	if err != nil {
		return false, nil
	}
	defer packed.Close()

	// HTML種バンドルはGUI専用なのでCUIでは実行できない
	if packed.Kind == bundle.KindHTML {
		return true, fmt.Errorf("この実行ファイルはGUI用です（HTML種バンドル）。gonako-guiで実行してください")
	}

	// 梱包版でも先頭引数の --longtime-error だけはオプションとして解釈する。
	// ただし梱包版では残りの全引数がプログラムへの引数になるため、
	// プログラム自身が先頭引数として "--longtime-error" を受け取りたい
	// 場合はこのフラグと衝突する（仕様、#453）。
	args := os.Args[1:]
	longtimeError := false
	if len(args) > 0 && args[0] == "--longtime-error" {
		args = args[1:]
		longtimeError = true
	}
	host := vm.NewCUIHost(os.Stdout, os.Stdin, args)
	host.Err = os.Stderr
	host.Bundle = packed
	options := vm.DefaultOptions()
	options.LongtimeError = longtimeError
	return true, cliutil.Finish(vm.RunCompiledWithOptions(packed.Program, host, options), host)
}

func main() {
	if ran, err := runBundled(); ran {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	args, longtimeError := cliopt.TakeLongtimeError(args)
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(stdout, usage)
		return nil
	}
	// --longtime-error は実行系以外では黙って無視せずエラーにする (#449 レビュー対応)。
	if longtimeError {
		switch args[0] {
		case "build", "doctest", "compat", "version", "-v", "--version":
			return errors.New("--longtime-error はプログラムを実行するときだけ指定できます")
		}
	}
	switch args[0] {
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "gonako-cui v%s (%s/%s)\n", Version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "run":
		return cliutil.RunFile(args[1:], stdout, stderr, longtimeError)
	case "-e":
		return runInline(args[1:], stdout, stderr, longtimeError)
	case "build":
		return buildBundle(args[1:], stdout, stderr)
	case "doctest":
		return runDocTests(args[1:], stdout, stderr)
	}

	if len(args) >= 2 && args[0] == "compat" && args[1] == "run" {
		flags := flag.NewFlagSet("compat run", flag.ContinueOnError)
		flags.SetOutput(stderr)
		casesDir := flags.String("cases", "./testdata/compat/cases", "compat case JSONのディレクトリ")
		outDir := flags.String("out", "./out", "結果JSONの出力ディレクトリ")
		if err := flags.Parse(args[2:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if flags.NArg() != 0 {
			return fmt.Errorf("余分な引数があります: %s", flags.Arg(0))
		}

		summary, err := compat.Run(*casesDir, *outDir)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%dグループ・%dケースを実行し、結果を%sへ出力しました\n", summary.Groups, summary.Cases, *outDir)
		return nil
	}

	if args[0] == "-" || strings.HasSuffix(args[0], ".nako3") || strings.HasSuffix(args[0], ".nako") {
		return cliutil.RunFile(args, stdout, stderr, longtimeError)
	}
	if _, err := os.Stat(args[0]); err == nil {
		return cliutil.RunFile(args, stdout, stderr, longtimeError)
	}

	fmt.Fprint(stderr, usage)
	return fmt.Errorf("不明なサブコマンドです: %s", args[0])
}
