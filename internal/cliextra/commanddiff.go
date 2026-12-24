package cliextra

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/commanddiff"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
)

// RunCommandDiff は本家の命令リストとの差分を表示する。
func RunCommandDiff(args []string, stdout, stderr io.Writer, refHelp string) error {
	flags := flag.NewFlagSet("compat commands", flag.ContinueOnError)
	flags.SetOutput(stderr)
	source := flags.String("source", "./nadesiko3/doc/command_list.json", "本家のcommand_list.json")
	sourceRef := flags.String("source-ref", "", refHelp)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("余分な引数があります: %s", flags.Arg(0))
	}

	f, err := os.Open(*source)
	if err != nil {
		return fmt.Errorf("比較元を開けません: %w", err)
	}
	defer f.Close()
	report, err := commanddiff.Compare(f, stdlib.ParserFuncList())
	if err != nil {
		return err
	}
	ref := *sourceRef
	if ref == "" {
		ref = findGitRevision(*source)
	}
	commanddiff.WriteText(stdout, *source, ref, report)
	return nil
}

func findGitRevision(source string) string {
	dir, err := filepath.Abs(filepath.Dir(source))
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
			if err == nil {
				return strings.TrimSpace(string(out))
			}
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
