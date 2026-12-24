package cliutil

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/kujirahand/nadesiko3go/internal/compat"
)

// RunCompat は互換性fixtureを実行して結果を出力する。
func RunCompat(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("compat run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	casesDir := flags.String("cases", "./testdata/compat/cases", "compat case JSONのディレクトリ")
	outDir := flags.String("out", "./out", "結果JSONの出力ディレクトリ")
	if err := flags.Parse(args); err != nil {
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
