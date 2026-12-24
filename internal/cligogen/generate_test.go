package cligogen

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/compiler"
	"github.com/kujirahand/nadesiko3go/internal/gogen"
	"github.com/kujirahand/nadesiko3go/internal/parser"
)

func TestGenerateOptions(t *testing.T) {
	dir := t.TempDir()
	code := "1を表示。\n"
	source := filepath.Join(dir, "test.nako3")
	out := filepath.Join(dir, "test.go")
	if err := os.WriteFile(source, []byte(code), 0644); err != nil {
		t.Fatal(err)
	}
	// CLIの既定プラグインを空で上書きしたときの生成結果を比較する。
	registry, err := gogen.BuildRegistry(nil)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := parser.ParseSource(code, source, registry.FuncList())
	if err != nil {
		t.Fatal(err)
	}
	prog, err := compiler.Compile(tree, source, registry)
	if err != nil {
		t.Fatal(err)
	}
	want, err := gogen.Generate(prog, gogen.Options{Package: "sample"})
	if err != nil {
		t.Fatal(err)
	}
	for _, showHint := range []bool{false, true} {
		var stdout, stderr bytes.Buffer
		if err := Generate([]string{"--plugins=", "--out", out, source, "--package", "sample"}, &stdout, &stderr, []string{"nonexistent"}, "plugins", showHint); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatal("生成結果が変わりました")
		}
		if strings.Contains(stdout.String(), "replace github.com/kujirahand/nadesiko3go") != showHint {
			t.Fatalf("build hint mismatch: %q", stdout.String())
		}
	}
}
