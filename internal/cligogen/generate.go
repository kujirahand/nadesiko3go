package cligogen

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/cliopt"
	"github.com/kujirahand/nadesiko3go/internal/compiler"
	"github.com/kujirahand/nadesiko3go/internal/gogen"
	"github.com/kujirahand/nadesiko3go/internal/parser"
)

// Generate はCLIのGoソース変換を共通化する。軽量CUIからは参照しない。
func Generate(args []string, stdout, stderr io.Writer, pluginsDefault []string, pluginHelp string, showBuildHint bool) error {
	flags := flag.NewFlagSet("gengo", flag.ContinueOnError)
	flags.SetOutput(stderr)
	out := flags.String("out", "", "出力するGoソースファイル名")
	pluginList := flags.String("plugins", strings.Join(pluginsDefault, ","),
		pluginHelp)
	pkgName := flags.String("package", "main", "生成するGoソースのパッケージ名")
	source, rest := cliopt.SplitSource(args, "out", "plugins", "package")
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
		return errors.New("Go変換するファイルを1つ指定してください")
	}

	var plugins []string
	if *pluginList != "" {
		plugins = strings.Split(*pluginList, ",")
	}
	registry, err := gogen.BuildRegistry(plugins)
	if err != nil {
		return err
	}

	code, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("ファイル『%s』を読み込めません: %w", source, err)
	}
	tree, err := parser.ParseSource(string(code), source, registry.FuncList())
	if err != nil {
		return err
	}
	prog, err := compiler.Compile(tree, source, registry)
	if err != nil {
		return err
	}

	src, err := gogen.Generate(prog, gogen.Options{Package: *pkgName, Plugins: plugins})
	if err != nil {
		return err
	}

	if *out == "" {
		*out = strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)) + ".go"
	}
	if err := os.WriteFile(*out, src, 0o644); err != nil {
		return fmt.Errorf("出力ファイル『%s』を書き出せません: %w", *out, err)
	}
	fmt.Fprintf(stdout, "%s を作りました\n", *out)
	if showBuildHint {
		fmt.Fprintf(stdout, "ビルドするには、%s と同じ場所に go.mod を用意し、以下を requireとreplaceに書いてください:\n", *out)
		fmt.Fprintf(stdout, "  require github.com/kujirahand/nadesiko3go v0.0.0\n")
		fmt.Fprintf(stdout, "  replace github.com/kujirahand/nadesiko3go => %s\n", mustAbs(mustExecutableModuleHint()))
	}
	return nil
}

func mustExecutableModuleHint() string {
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "/path/to/nadesiko3go"
}

func mustAbs(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
