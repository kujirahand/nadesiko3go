package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/cliextra"
	"github.com/kujirahand/nadesiko3go/internal/cligogen"
	"github.com/kujirahand/nadesiko3go/internal/cliopt"
	"github.com/kujirahand/nadesiko3go/internal/cliutil"
	"github.com/kujirahand/nadesiko3go/internal/format"
	"github.com/kujirahand/nadesiko3go/internal/gogen"
	"github.com/kujirahand/nadesiko3go/internal/imagelib"
	"github.com/kujirahand/nadesiko3go/internal/maillib"
	"github.com/kujirahand/nadesiko3go/internal/officelib"
	"github.com/kujirahand/nadesiko3go/internal/pdflib"
	"github.com/kujirahand/nadesiko3go/internal/sqlitelib"
	"github.com/kujirahand/nadesiko3go/internal/version"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

func init() {
	vm.RegisterPlugin(sqlitelib.New(), officelib.New(), pdflib.New(), imagelib.New(), maillib.New())
}

// Version is the current release version of gonako.
var Version = version.Version

const usage = `gonako - なでしこ3 Go言語版

使い方:
  gonako <ファイル> [引数...]       なでしこのプログラムを実行する
  gonako run <ファイル> [引数...]   なでしこのプログラムを実行する
  gonako -e <プログラム> [引数...]  その場でプログラムを実行する
  gonako build <ファイル> [オプション] 単一の実行ファイルに固める
  gonako gengo <ファイル> [オプション] Goソースに変換する（段階10・gogen）
  gonako doc <キーワード> [オプション] 命令やマニュアルを検索する（"*" で全命令をJSON出力）
  gonako doctest [パス...]          DocTestのサンプルを実行して確かめる
  gonako install <ファイル> [オプション] bin/に起動用スクリプトを配置する
  gonako lint <ファイル>             文法をチェックする
  gonako format <ファイル> [-f] [--colon] コードを整形する
  gonako compat run [--cases DIR] [--out DIR]
  gonako compat commands [--source FILE]
  gonako version                    バージョン情報を表示する

ファイル名に - を指定すると標準入力から読み込みます。

実行のオプション:
  --longtime-error ファイルやプログラムの前に指定すると、命令数の上限に
                   達したときに継続するか尋ねず、エラーで停止する
                   (既定では上限に達したら継続するか質問する)

build のオプション:
  --out NAME       出力する実行ファイル名 (既定: ソース名から作る)
  --resource DIR   同梱するリソースのフォルダ
  --runtime PATH   土台にするランタイム (既定: 実行中のgonako)
                   他のOS向けのランタイムを指定すれば、そのOS向けに固められる
  --list           同梱されているリソースの一覧を表示する
  --include-symlink
                   フォルダ外を指すシンボリックリンクも、警告を出して
                   リンク先を辿って梱包する (既定ではエラー)

install のオプション:
  --bin DIR        配置先 (既定: カレントディレクトリのbin/)
  --name NAME      コマンド名 (既定: gonako-ソース名)
  --runtime PATH   使用するgonako (既定: 現在の実行ファイル)
  --force          既存の起動用ファイルを置き換える

doc のオプション:
  --command, -c    命令一覧(JSON)から検索する (既定)
  --web, -w        Webのマニュアル(https://nadesi.com/v3/doc/)も検索する
  --wnako          本家ブラウザ版(wnako3)の命令一覧から検索する
  --json           結果をJSONで出力する (AI向け)
  --limit N        表示する件数の上限 (既定: 20、0で全件。"*" では無視)
  gonako doc "*" または gonako doc --json "*" で全命令を出力する。
  * はシェルによるファイル名への展開を防ぐため引用する。

doctest のオプション:
  --max N          失敗の詳細を表示する件数 (既定: 10、0で全件)
  --runtime PATH   サンプルを実行するランタイム (既定: 内蔵VM)
  --subcommand NAME ランタイムに渡すサブコマンド (例: run → lnako run ファイル)
  --label NAME     対象にする表示結果ラベル (既定: 表示結果とGO表示結果。カンマ区切りで複数指定可)
  --json[=FILE]    失敗した結果をJSONで出力する (ファイル名を省略すると標準出力)
  --usage          使い方を表示する
  パスを省略すると manual/plugin_system と manual/gonako と testdata/doctest を対象にします。

format のオプション:
  --force, -f      結果をファイルへ書き戻す（省略時は標準出力に表示するだけ）
  --colon          『ここまで』で閉じるブロックを『3回:』のようなコロン記法に書き換える
`

// buildBundle packs a program, and optionally a folder of resources, onto the
// end of a runtime executable.
func buildBundle(args []string, stdout, stderr io.Writer) error {
	return cliutil.BuildBundle(args, stdout, stderr, vm.CompileProgram, cliutil.BundleOptions{
		ListHelp: "同梱されているリソースの一覧を表示する", SymlinkHelp: "フォルダ外のシンボリックリンクもリンク先を辿って梱包する",
	})
}

// defaultGoGenPlugins matches this binary's own registry (init above plus
// vm's own defaultPlugins), so a program compiled for the ordinary gonako
// runtime compiles for gengo's output the same way, command for command
// (AGENTS.md §12: the registry gengo compiles the source against and the one
// generated code builds at run time must agree exactly, or a command's ID
// silently resolves to the wrong one).
var defaultGoGenPlugins = gogen.DefaultPlugins()

// genGo writes a Go source file that, once built with `go build`, is the
// program — no Go toolchain needed to receive it, only to make it (AGENTS.md
// §10, §12).
func genGo(args []string, stdout, stderr io.Writer) error {
	return cligogen.Generate(args, stdout, stderr, defaultGoGenPlugins, "生成コードのレジストリに含めるプラグイン（カンマ区切り、空文字で標準命令のみ）", true)
}

// defaultDocTestTargets are the manual and repository-owned fixtures used when
// no path is given. Keeping fixed tests outside manual makes them available in
// environments where the nadesiko3doc symlink is absent.
var defaultDocTestTargets = []string{"manual/plugin_system", "manual/gonako", "testdata/doctest"}

// runDocTests runs sample code from the manual and fixed test data, then
// reports what did not match. Failures are summarised by reason and only the
// first few are shown.
func runDocTests(args []string, stdout, stderr io.Writer) error {
	return cliutil.RunDocTests(args, stdout, stderr, cliutil.CUIDocTestOptions(defaultDocTestTargets, usageDoctest))
}

// usageDoctest は doctest サブコマンドの使い方。
const usageDoctest = `DocTest の使い方:

gonako doctest [オプション] [パス...]

オプション:
  --max N          失敗の詳細を表示する件数 (既定: 10、0で全件)
  --runtime PATH   サンプルを実行するランタイム (省略時は内蔵VM)
  --subcommand NAME ランタイムに渡すサブコマンド (例: run → lnako run ファイル)
  --label NAME     対象にする表示結果ラベル (既定: 表示結果とGO表示結果。カンマ区切りで複数指定可)
  --json[=FILE]    失敗した結果をJSONで出力する (ファイル名を省略すると標準出力)
  --usage          この使い方を表示する

パスを省略すると manual/plugin_system と manual/gonako と testdata/doctest を対象にします。
`

// lintFile はプログラムを実行せずに構文解析だけ行う。間違いは、実行中に
// 途中で失敗するのではなく、位置付きの文法エラーとして表れる。
func lintFile(args []string, stdout io.Writer) error {
	return cliextra.LintFile(args, stdout, func(code, source string) error {
		_, err := vm.ParseProgram(code, source)
		return err
	})
}

// formatFile は、構文解析済みのブロック構造からプログラムのインデントを
// 付け直し、行の中身の書き方(空白・全角記号・演算子)を揃える。--colonを
// 付けるとブロックをコロン記法に書き換える。--forceを付けなければ結果を
// 表示するだけで、gofmtの既定動作と同じく、書き戻しを求められるまで
// ファイルには手を付けない。
func formatFile(args []string, stdout, stderr io.Writer) error {
	return cliextra.FormatFile(args, stdout, stderr, func(code, source string, colon bool) (string, error) {
		return format.Program(code, source, vm.ParseProgram, format.Options{Colon: colon})
	})
}

func main() {
	// 自分自身にプログラムが同梱されていれば、それを実行する
	if ran, err := cliutil.RunBundled(); ran {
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
		case "build", "gengo", "doc", "doctest", "install", "lint", "format", "compat", "version", "-v", "--version":
			return errors.New("--longtime-error はプログラムを実行するときだけ指定できます")
		}
	}
	switch args[0] {
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "gonako v%s (%s/%s)\n", Version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "run":
		return cliutil.RunFile(args[1:], stdout, stderr, longtimeError)
	case "-e":
		return cliutil.RunInline(args[1:], stdout, stderr, longtimeError)
	case "build":
		return buildBundle(args[1:], stdout, stderr)
	case "gengo":
		return genGo(args[1:], stdout, stderr)
	case "doc":
		return searchDoc(args[1:], stdout, stderr)
	case "doctest":
		return runDocTests(args[1:], stdout, stderr)
	case "install":
		return installScript(args[1:], stdout, stderr)
	case "lint":
		return lintFile(args[1:], stdout)
	case "format":
		return formatFile(args[1:], stdout, stderr)
	}

	if len(args) >= 2 && args[0] == "compat" && args[1] == "run" {
		return cliutil.RunCompat(args[2:], stdout, stderr)
	}
	if len(args) >= 2 && args[0] == "compat" && args[1] == "commands" {
		return runCommandDiff(args[2:], stdout, stderr)
	}

	// ファイル直接指定の場合 (例: gonako main.nako3, gonako index.html, gonako -)
	if isRunnableFileArg(args[0]) {
		return cliutil.RunFile(args, stdout, stderr, longtimeError)
	}

	fmt.Fprint(stderr, usage)
	return fmt.Errorf("不明なサブコマンドです: %s", args[0])
}

// isRunnableFileArg は、サブコマンドを省略して `gonako run` のショートカットとして
// 扱ってよい引数かどうかを判定する。拡張子が.nako3/.nako/.html/.htmなら、
// ファイルが存在しなくても『ファイルを読み込めません』という分かりやすいエラーを
// runFile側で出すため、ここでは常にrunFileへ回す。それ以外の拡張子は、
// 存在するファイルであればrunFileへ回す。
func isRunnableFileArg(arg string) bool {
	if arg == "-" {
		return true
	}
	switch strings.ToLower(filepath.Ext(arg)) {
	case ".nako3", ".nako", ".html", ".htm":
		return true
	}
	_, err := os.Stat(arg)
	return err == nil
}

func runCommandDiff(args []string, stdout, stderr io.Writer) error {
	return cliextra.RunCommandDiff(args, stdout, stderr, "比較元のコミットID（省略時はGitから取得）")
}
