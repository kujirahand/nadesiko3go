package cliutil

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/doctest"
)

// DocTestOptions は各CLIの既定対象・ヘルプ・JSON識別子を保持する。
type DocTestOptions struct {
	DefaultTargets                                            []string
	Usage, Tool                                               string
	MaxHelp, RuntimeHelp, SubcommandHelp, LabelHelp, JSONHelp string
}

// CUIDocTestOptions はCUIの従来のヘルプを持つオプションを返す。
func CUIDocTestOptions(targets []string, usage string) DocTestOptions {
	return DocTestOptions{
		DefaultTargets: targets, Usage: usage, Tool: "gonako-doctest",
		MaxHelp:        "失敗の詳細を表示する件数 (0で全件)",
		RuntimeHelp:    "サンプルを実行するランタイムのパス (省略時は内蔵VM)",
		SubcommandHelp: "ランタイムに渡すサブコマンド (例: run)",
		LabelHelp:      "対象にする表示結果ラベル (カンマ区切りで複数指定可)",
		JSONHelp:       "失敗した結果をJSONで出力する (省略時は標準出力)",
	}
}

// RunDocTests はサンプルの収集・実行・結果の出力を行う。
func RunDocTests(args []string, stdout, stderr io.Writer, opts DocTestOptions) error {
	flags := flag.NewFlagSet("doctest", flag.ContinueOnError)
	flags.SetOutput(stderr)
	max := flags.Int("max", 10, opts.MaxHelp)
	runtimePath := flags.String("runtime", "", opts.RuntimeHelp)
	subcommand := flags.String("subcommand", "", opts.SubcommandHelp)
	label := flags.String("label", "", opts.LabelHelp)
	jsonOut := &JSONFlag{}
	flags.Var(jsonOut, "json", opts.JSONHelp)
	usage := flags.Bool("usage", false, "使い方を表示する")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *usage {
		fmt.Fprint(stdout, opts.Usage)
		return nil
	}
	targets := flags.Args()
	if len(targets) == 0 {
		targets = ExistingDocTestTargets(opts.DefaultTargets)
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
			return WriteJSONReport(stdout, jsonOut.File(), opts.Tool, 0, 0, 0, 0, nil)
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
		if err := WriteJSONReport(stdout, jsonOut.File(), opts.Tool, len(tests), passed, failed, skipped, jsonResults); err != nil {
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
