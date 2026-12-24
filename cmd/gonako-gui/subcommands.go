package main

// gonako-gui のサブコマンド (Issue #551)。
//
// 従来の gonako-gui は「引数なし＝エディタ」「ファイル・フォルダ・URLを
// 位置引数で渡す」だけだったが、gonako (CUI版) と同じサブコマンド体系を
// 揃える。GUIを起動しないサブコマンド (help / version / doc / doctest /
// lint / format / build / gengo / install / compat) はこのファイルで処理し、
// GUIを起動するもの (run / edit / -e) は main 側で処理する。
//
// 互換性のため、サブコマンドでない従来の引数 (ファイル・フォルダ・URL・
// 各種 -フラグ) は今までどおり受け付ける。

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/cliextra"
	"github.com/kujirahand/nadesiko3go/internal/cligogen"
	"github.com/kujirahand/nadesiko3go/internal/cliutil"
	"github.com/kujirahand/nadesiko3go/internal/commanddoc"
	"github.com/kujirahand/nadesiko3go/internal/format"
	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

// subcommandNames は help の一覧と未知コマンド判定に使う公開サブコマンド。
var subcommandNames = []string{
	"run", "edit", "help", "version", "doc", "doctest",
	"lint", "format", "build", "gengo", "install", "compat",
}

// subcommandUsage はサブコマンドごとの使い方。`gonako-gui help <名前>` と
// `gonako-gui <名前> --help` で表示する。
var subcommandUsage = map[string]string{
	"run": `gonako-gui run <ファイル.nako3> - GUIプログラムをエディタを開かずに直接実行する

指定したファイルは削除されません。ファイルはちょうど1つだけ指定します。
作業ディレクトリはファイルのあるフォルダになります。
`,
	"edit": `gonako-gui edit [ファイル] - 内蔵エディタで開く

ファイルを指定しない場合は、新規プログラムでエディタを起動します。
従来どおり gonako-gui <ファイル> でも同じ動作になります。
`,
	"version": `gonako-gui version - バージョン情報を表示する (-v / --version / -version も同じ)
`,
	"doc": `gonako-gui doc <キーワード> [オプション] - 命令やマニュアルを検索する

オプション:
  --command, -c    命令一覧(JSON)から検索する (既定)
  --web, -w        Webのマニュアル(https://nadesi.com/v3/doc/)も検索する
  --wnako          本家ブラウザ版(wnako3)の命令一覧から検索する
  --json           結果をJSONで出力する (AI向け)
  --limit N        表示する件数の上限 (既定: 20、0で全件)
`,
	"doctest": `gonako-gui doctest [オプション] [パス...] - DocTestのサンプルを実行して確かめる

オプション:
  --max N          失敗の詳細を表示する件数 (既定: 10、0で全件)
  --runtime PATH   サンプルを実行するランタイム (既定: 内蔵VM)
  --subcommand NAME ランタイムに渡すサブコマンド (例: run)
  --label NAME     対象にする表示結果ラベル (カンマ区切りで複数指定可)
  --json[=FILE]    失敗した結果をJSONで出力する (ファイル名を省略すると標準出力)
  --usage          使い方を表示する
パスを省略すると manual/plugin_system と manual/gonako と testdata/doctest を対象にします。
`,
	"lint": `gonako-gui lint <ファイル> - 文法をチェックする (実行はしません)
`,
	"format": `gonako-gui format <ファイル> [オプション] - コードを整形する

オプション:
  --force, -f      結果をファイルへ書き戻す (省略時は標準出力に表示するだけ)
  --colon          『ここまで』で閉じるブロックをコロン記法に書き換える
`,
	"build": `gonako-gui build <ファイル> [オプション] - 単一の実行ファイルに固める

土台にするランタイムは gonako-gui 自身なので、固めたファイルは
GUIアプリとして起動します (gonako build の GUI版)。

オプション:
  --out NAME       出力する実行ファイル名 (既定: ソース名から作る)
  --resource DIR   同梱するリソースのフォルダ
  --runtime PATH   土台にするランタイム (既定: 実行中の gonako-gui)
  --list           同梱されているリソースの一覧を表示する
  --include-symlink フォルダ外を指すシンボリックリンクも辿って梱包する
`,
	"gengo": `gonako-gui gengo <ファイル> [オプション] - Goソースに変換する

オプション:
  --out NAME       出力するGoソースファイル名 (既定: ソース名から作る)
  --plugins LIST   生成コードに含めるプラグイン (カンマ区切り)
  --package NAME   生成するGoソースのパッケージ名 (既定: main)
`,
	"install": `gonako-gui install <ファイル> [オプション] - bin/に起動用スクリプトを配置する

配置したスクリプトは gonako-gui run <ファイル> で起動します。

オプション:
  --bin DIR        配置先 (既定: カレントディレクトリのbin/)
  --name NAME      コマンド名 (既定: gonako-gui-ソース名)
  --runtime PATH   使用する gonako-gui (既定: 現在の実行ファイル)
  --force          既存の起動用ファイルを置き換える
`,
	"compat": `gonako-gui compat <サブコマンド> - 本家との互換性チェック

  gonako-gui compat run [--cases DIR] [--out DIR]   差分fixtureを実行する
  gonako-gui compat commands [--source FILE]        命令一覧を本家と比較する
`,
	"help": `gonako-gui help [サブコマンド] - ヘルプを表示する
`,
}

// runSubcommand は GUI を起動しないサブコマンドを処理する。
// 処理した場合は handled=true を返し、err が終了コード1に相当する。
// サブコマンドでない引数 (従来のファイル・フォルダ・URL・フラグ) の場合は
// handled=false を返し、呼び出し元 (main) が従来どおり処理する。
func runSubcommand(args []string, stdout, stderr io.Writer) (handled bool, err error) {
	if len(args) == 0 {
		return false, nil
	}
	switch args[0] {
	case "help":
		if len(args) == 1 {
			fmt.Fprint(stdout, usage)
			return true, nil
		}
		if text, ok := subcommandUsage[args[1]]; ok {
			fmt.Fprint(stdout, text)
			return true, nil
		}
		return true, fmt.Errorf("不明なサブコマンドです: %s", args[1])
	case "-h", "--help":
		fmt.Fprint(stdout, usage)
		return true, nil
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, guiVersionText())
		return true, nil
	case "doc":
		return true, searchDocGUI(args[1:], stdout, stderr)
	case "doctest":
		return true, runDocTestsGUI(args[1:], stdout, stderr)
	case "lint":
		return true, lintFileGUI(args[1:], stdout)
	case "format":
		return true, formatFileGUI(args[1:], stdout, stderr)
	case "build":
		return true, buildBundleGUI(args[1:], stdout, stderr)
	case "gengo":
		return true, genGoGUI(args[1:], stdout, stderr)
	case "install":
		return true, installScriptGUI(args[1:], stdout, stderr)
	case "compat":
		return true, runCompatGUI(args[1:], stdout, stderr)
	}
	// 未知の単語は、存在しないファイル名としてではなく、未知の
	// サブコマンドとして知らせる (gonako と同じ)。パス区切りや拡張子を
	// 含むもの・実在するものは従来の引数として main に任せる。
	if !strings.HasPrefix(args[0], "-") && !strings.ContainsAny(args[0], "/\\.") &&
		!strings.HasPrefix(args[0], "http://") && !strings.HasPrefix(args[0], "https://") {
		if _, statErr := os.Stat(args[0]); statErr != nil {
			fmt.Fprint(stderr, usage)
			return true, fmt.Errorf("不明なサブコマンドです: %s", args[0])
		}
	}
	return false, nil
}

// isSubcommandHelp は `gonako-gui <サブコマンド> --help` の形かどうか。
// GUIを起動するサブコマンド (run / edit) の --help もここで受ける。
func isSubcommandHelp(args []string) (name string, ok bool) {
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		if _, exists := subcommandUsage[args[0]]; exists {
			return args[0], true
		}
	}
	return "", false
}

// --- doc (gonako doc と同じ検索。internal/commanddoc を使う) ---

type docResultGUI struct {
	Keywords []string               `json:"keywords"`
	Target   string                 `json:"target"`
	Count    int                    `json:"count"`
	Commands []commanddoc.Command   `json:"commands"`
	Web      []commanddoc.WebResult `json:"web,omitempty"`
	WebError string                 `json:"web_error,omitempty"`
}

func searchDocGUI(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("doc", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var commandOnly, web, asJSON, wnako bool
	flags.BoolVar(&commandOnly, "command", false, "命令一覧から検索する")
	flags.BoolVar(&commandOnly, "c", false, "命令一覧から検索する")
	flags.BoolVar(&web, "web", false, "Webのマニュアルも検索する")
	flags.BoolVar(&web, "w", false, "Webのマニュアルも検索する")
	flags.BoolVar(&wnako, "wnako", false, "wnako3の命令一覧から検索する")
	flags.BoolVar(&asJSON, "json", false, "結果をJSONで出力する")
	limit := flags.Int("limit", 20, "表示する件数の上限")
	keywords, rest := splitDocKeywords(args, "limit")
	if err := flags.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	keywords = append(keywords, flags.Args()...)
	if len(keywords) == 0 {
		return errors.New("検索するキーワードを指定してください (例: gonako-gui doc 秒待)")
	}
	list, err := commanddoc.Commands()
	if wnako {
		list, err = commanddoc.WNakoCommands()
	}
	if err != nil {
		return err
	}
	found := commanddoc.Search(list, keywords)
	total := len(found)
	if *limit > 0 && len(found) > *limit {
		found = found[:*limit]
	}
	target := "gonako"
	if wnako {
		target = "wnako"
	}
	result := docResultGUI{Keywords: keywords, Target: target, Count: total, Commands: found}
	if result.Commands == nil {
		result.Commands = []commanddoc.Command{}
	}
	if web {
		results, werr := commanddoc.SearchWeb(keywords)
		if werr != nil {
			result.WebError = werr.Error()
		}
		result.Web = results
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(result)
	}
	writeDocTextGUI(stdout, stderr, result, web, total-len(found))
	return nil
}

func writeDocTextGUI(stdout, stderr io.Writer, result docResultGUI, web bool, omitted int) {
	keyword := strings.Join(result.Keywords, " ")
	target := ""
	if result.Target == "wnako" {
		target = "(wnako) "
	}
	if len(result.Commands) == 0 {
		fmt.Fprintf(stdout, "%s『%s』に一致する命令はありませんでした。\n", target, keyword)
	} else {
		fmt.Fprintf(stdout, "%s『%s』に一致する命令: %d件\n\n", target, keyword, result.Count)
	}
	for _, cmd := range result.Commands {
		fmt.Fprintf(stdout, "■ %s%s\n", cmd.Name, formatDocOrigin(cmd))
		if cmd.Template != "" && cmd.Template != cmd.Name {
			fmt.Fprintf(stdout, "  書式: %s\n", cmd.Template)
		}
		if cmd.Yomi != "" {
			fmt.Fprintf(stdout, "  読み: %s\n", cmd.Yomi)
		}
		if cmd.Desc != "" {
			fmt.Fprintf(stdout, "  説明: %s\n", cmd.Desc)
		}
		fmt.Fprintf(stdout, "  マニュアル: %s\n", cmd.DocURL)
		if cmd.File != "" {
			fmt.Fprintf(stdout, "  ソース: %s:%d\n", cmd.File, cmd.Line)
		}
		fmt.Fprintln(stdout)
	}
	if omitted > 0 {
		fmt.Fprintf(stdout, "(ほか %d件は省略しました。--limit 0 で全件表示します)\n\n", omitted)
	}
	if !web {
		return
	}
	if result.WebError != "" {
		fmt.Fprintf(stderr, "Web検索に失敗しました: %s\n", result.WebError)
		return
	}
	if len(result.Web) == 0 {
		fmt.Fprintf(stdout, "Webのマニュアルに『%s』の該当ページはありませんでした。\n", keyword)
		return
	}
	fmt.Fprintf(stdout, "Webのマニュアル (%d件):\n", len(result.Web))
	for _, page := range result.Web {
		fmt.Fprintf(stdout, "  %s\n    %s\n", page.Title, page.URL)
	}
}

func formatDocOrigin(cmd commanddoc.Command) string {
	var parts []string
	if cmd.Plugin != "" {
		parts = append(parts, cmd.Plugin)
	}
	if cmd.Category != "" {
		parts = append(parts, cmd.Category)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, " / ") + ")"
}

// splitDocKeywords はフラグでない引数 (=キーワード) を先に取り出す。
// flag は最初の非フラグ引数で解析を止めるため。
func splitDocKeywords(args []string, valueFlags ...string) (keywords, rest []string) {
	valueExpected := false
	for _, a := range args {
		switch {
		case valueExpected:
			valueExpected = false
			rest = append(rest, a)
		case strings.HasPrefix(a, "-") && a != "-":
			name := strings.TrimLeft(strings.Split(a, "=")[0], "-")
			valueExpected = !strings.Contains(a, "=") && slices.Contains(valueFlags, name)
			rest = append(rest, a)
		default:
			keywords = append(keywords, a)
		}
	}
	return keywords, rest
}

// --- lint / format (エディタ内蔵の checkNakoSyntax / formatNakoCode を使う) ---

func lintFileGUI(args []string, stdout io.Writer) error {
	return cliextra.LintFile(args, stdout, func(code, source string) error {
		res := checkNakoSyntax(code, source, lintModeGonako)
		if !res.OK {
			return errors.New(res.Error)
		}
		return nil
	})
}

func formatFileGUI(args []string, stdout, stderr io.Writer) error {
	return cliextra.FormatFile(args, stdout, stderr, func(code, source string, colon bool) (string, error) {
		res := formatNakoCode(code, source, colon, lintModeGonako)
		if !res.OK {
			if strings.Contains(res.Error, format.ErrStructureChanged.Error()) {
				return "", format.ErrStructureChanged
			}
			return "", errors.New(res.Error)
		}
		return res.Formatted, nil
	})
}

// --- doctest (gonako doctest と同じ。internal/doctest を使う) ---

var defaultDocTestTargetsGUI = []string{"manual/plugin_system", "manual/gonako", "testdata/doctest"}

func runDocTestsGUI(args []string, stdout, stderr io.Writer) error {
	return cliutil.RunDocTests(args, stdout, stderr, cliutil.DocTestOptions{
		DefaultTargets: defaultDocTestTargetsGUI, Usage: subcommandUsage["doctest"], Tool: "gonako-gui-doctest",
		MaxHelp: "失敗の詳細を表示する件数", RuntimeHelp: "サンプルを実行するランタイムのパス",
		SubcommandHelp: "ランタイムに渡すサブコマンド", LabelHelp: "対象にする表示結果ラベル", JSONHelp: "失敗した結果をJSONで出力する",
	})
}

// --- build (gonako build の GUI版。土台は gonako-gui 自身) ---

func buildBundleGUI(args []string, stdout, stderr io.Writer) error {
	// GUI命令を含むレジストリで梱包する。
	compile := func(code, source string) (*ir.Program, error) {
		return vm.CompileWithRegistry(code, source, stdlib.NewRegistry(guiPlugins()...))
	}
	return cliutil.BuildBundle(args, stdout, stderr, compile, cliutil.BundleOptions{
		ListHelp: "同梱リソースの一覧を表示する", SymlinkHelp: "フォルダ外のシンボリックリンクも辿って梱包する", StrictList: true,
	})
}

// --- gengo (gonako gengo と同じ。internal/gogen を使う) ---

var defaultGoGenPluginsGUI = []string{"nodelib", "csvlib", "mathlib", "tomllib", "inilib", "sqlitelib", "officelib", "pdflib", "imagelib"}

func genGoGUI(args []string, stdout, stderr io.Writer) error {
	return cligogen.Generate(args, stdout, stderr, defaultGoGenPluginsGUI, "生成コードに含めるプラグイン", false)
}

// --- install (gonako install の GUI版。起動は gonako-gui run 経由) ---

func installScriptGUI(args []string, stdout, stderr io.Writer) error {
	return cliextra.InstallScript(args, stdout, stderr, cliextra.InstallOptions{
		NameHelp: "コマンド名", RuntimeHelp: "使用する gonako-gui", NamePrefix: "gonako-gui-", TempPattern: ".gonako-gui-install-*", Script: installedScriptGUI,
	})
}

// installedScriptGUI は gonako-gui run で起動するスクリプトを作る。
func installedScriptGUI(source, runtimePath, platform string) (string, string) {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	if platform == "windows" {
		quote = func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		return "$ErrorActionPreference = 'Stop'\n" +
			"$runtime = $env:GONAKO_GUI_RUNTIME\nif (-not $runtime) { $runtime = " + quote(runtimePath) + " }\n" +
			"& $runtime run " + quote(source) + " @args\n    $code = $LASTEXITCODE\n" +
			"exit $code\n", ".ps1"
	}
	return "#!/bin/sh\n# gonako-gui installで生成した起動用スクリプト。\nset -eu\n" +
		"runtime=${GONAKO_GUI_RUNTIME:-" + quote(runtimePath) + "}\n" +
		"exec \"$runtime\" run " + quote(source) + " \"$@\"\n", ""
}

// --- compat ---

func runCompatGUI(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("compat のサブコマンド (run / commands) を指定してください")
	}
	switch args[0] {
	case "run":
		return cliutil.RunCompat(args[1:], stdout, stderr)
	case "commands":
		return runCommandDiffGUI(args[1:], stdout, stderr)
	}
	return fmt.Errorf("不明な compat サブコマンドです: %s", args[0])
}

func runCommandDiffGUI(args []string, stdout, stderr io.Writer) error {
	return cliextra.RunCommandDiff(args, stdout, stderr, "比較元のコミットID")
}
