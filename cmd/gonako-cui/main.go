package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/cliopt"
	"github.com/kujirahand/nadesiko3go/internal/cliutil"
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

// buildBundle packs a program, and optionally a folder of resources, onto the
// end of a runtime executable.
func buildBundle(args []string, stdout, stderr io.Writer) error {
	return cliutil.BuildBundle(args, stdout, stderr, vm.CompileProgram, cliutil.BundleOptions{
		ListHelp: "同梱されているリソースの一覧を表示する", SymlinkHelp: "フォルダ外のシンボリックリンクもリンク先を辿って梱包する",
	})
}

var defaultDocTestTargets = []string{"manual/plugin_system", "testdata/doctest"}

func runDocTests(args []string, stdout, stderr io.Writer) error {
	return cliutil.RunDocTests(args, stdout, stderr, cliutil.CUIDocTestOptions(defaultDocTestTargets, usageDoctest))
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

func main() {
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
		return cliutil.RunInline(args[1:], stdout, stderr, longtimeError)
	case "build":
		return buildBundle(args[1:], stdout, stderr)
	case "doctest":
		return runDocTests(args[1:], stdout, stderr)
	}

	if len(args) >= 2 && args[0] == "compat" && args[1] == "run" {
		return cliutil.RunCompat(args[2:], stdout, stderr)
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
