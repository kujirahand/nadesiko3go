package cliextra

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/kujirahand/nadesiko3go/internal/cliopt"
	"github.com/kujirahand/nadesiko3go/internal/cliutil"
	"github.com/kujirahand/nadesiko3go/internal/format"
)

// LintFile は構文解析の呼び出しと結果表示を共通化する。
func LintFile(args []string, stdout io.Writer, check func(string, string) error) error {
	if len(args) != 1 {
		return errors.New("文法チェックするファイルを1つ指定してください")
	}
	source := args[0]
	code, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("ファイル『%s』を読み込めません: %w", source, err)
	}
	if err := check(string(code), source); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: 文法エラーはありません\n", source)
	return nil
}

// FormatFile はフォーマッターの呼び出しと書き戻しを共通化する。
func FormatFile(args []string, stdout, stderr io.Writer, formatter func(string, string, bool) (string, error)) error {
	flags := flag.NewFlagSet("format", flag.ContinueOnError)
	flags.SetOutput(stderr)
	force := flags.Bool("force", false, "結果をファイルへ書き戻す")
	flags.BoolVar(force, "f", false, "結果をファイルへ書き戻す (--forceの短縮形)")
	colon := flags.Bool("colon", false, "ブロックをコロン記法に書き換える")
	source, rest := cliopt.SplitSource(args)
	if err := flags.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if source == "" && flags.NArg() > 0 {
		source = flags.Arg(0)
	}
	if source == "" || flags.NArg() > 0 {
		return errors.New("整形するファイルを1つ指定してください")
	}

	info, err := os.Stat(source)
	if err != nil {
		return fmt.Errorf("ファイル『%s』を読み込めません: %w", source, err)
	}
	code, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("ファイル『%s』を読み込めません: %w", source, err)
	}
	formatted, err := formatter(string(code), source, *colon)
	if errors.Is(err, format.ErrStructureChanged) {
		return fmt.Errorf("『%s』は%w", source, err)
	}
	if err != nil {
		return err
	}
	unchanged := formatted == string(code)

	if !*force {
		fmt.Fprint(stdout, formatted)
		return nil
	}
	if unchanged {
		fmt.Fprintf(stdout, "%s: 変更はありません\n", source)
		return nil
	}
	if err := cliutil.AtomicWriteFile(source, []byte(formatted), info.Mode()); err != nil {
		return fmt.Errorf("ファイル『%s』へ書き戻せません: %w", source, err)
	}
	fmt.Fprintf(stdout, "%s を整形しました\n", source)
	return nil
}
