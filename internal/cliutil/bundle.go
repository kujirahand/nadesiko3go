package cliutil

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/kujirahand/nadesiko3go/internal/bundle"
	"github.com/kujirahand/nadesiko3go/internal/cliopt"
	"github.com/kujirahand/nadesiko3go/internal/ir"
)

// BundleOptions はCLIごとのヘルプ文言と一覧表示の引数検査を保持する。
type BundleOptions struct {
	ListHelp, SymlinkHelp string
	StrictList            bool
}

// BuildBundle は指定されたレジストリでコンパイルし実行ファイルに梱包する。
func BuildBundle(args []string, stdout, stderr io.Writer, compile func(string, string) (*ir.Program, error), opts BundleOptions) error {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	flags.SetOutput(stderr)
	out := flags.String("out", "", "出力する実行ファイル名")
	resource := flags.String("resource", "", "同梱するリソースのフォルダ")
	runtimePath := flags.String("runtime", "", "土台にするランタイム")
	list := flags.Bool("list", false, opts.ListHelp)
	includeSymlink := flags.Bool("include-symlink", false, opts.SymlinkHelp)
	// ファイル名はオプションの前でも後ろでも書けるようにする。flagは最初の
	// 非フラグ引数で解析を止めるので、先に取り除いておく。
	source, rest := cliopt.SplitSource(args, "out", "resource", "runtime")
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
		if opts.StrictList && flags.NArg() > 0 {
			return fmt.Errorf("余分な引数があります: %s", flags.Arg(0))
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
	prog, err := compile(string(code), source)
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
		*out = DefaultOutputName(source, *runtimePath)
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
