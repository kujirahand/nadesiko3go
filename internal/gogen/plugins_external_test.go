package gogen

import (
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/compiler"
	"github.com/kujirahand/nadesiko3go/internal/inilib"
	"github.com/kujirahand/nadesiko3go/internal/parser"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
)

// TestRegisterExternalPlugin は、外部プラグインを登録すると BuildRegistry と
// Generate の両方で使えるようになり、生成コードへ追加 import と
// コンストラクタ呼び出しが入ることを確かめる (Issue #426)。
// guilib のように、gogen 自身は import できないプラグインのための仕組み。
func TestRegisterExternalPlugin(t *testing.T) {
	err := RegisterExternalPlugin("testlib426", ExternalPlugin{
		Plugin:      func() stdlib.Plugin { return inilib.New() },
		Call:        "rtx.TestLib()",
		ImportPath:  "example.com/rtx426",
		ImportAlias: "rtx",
	})
	if err != nil {
		t.Fatalf("登録に失敗した: %v", err)
	}
	defer delete(pluginConstructors, "testlib426")

	registry, err := BuildRegistry([]string{"testlib426"})
	if err != nil {
		t.Fatalf("BuildRegistry が失敗した: %v", err)
	}
	tree, err := parser.ParseSource("「あ」と表示。\n", "main.nako3", registry.FuncList())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	prog, err := compiler.Compile(tree, "main.nako3", registry)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	src, err := Generate(prog, Options{Plugins: []string{"testlib426"}})
	if err != nil {
		t.Fatalf("Generate が失敗した: %v", err)
	}
	got := string(src)
	if !strings.Contains(got, "rtx \"example.com/rtx426\"") {
		t.Errorf("生成コードに追加 import がない:\n%s", got)
	}
	if !strings.Contains(got, "rtx.TestLib()") {
		t.Errorf("生成コードに外部プラグインのコンストラクタ呼び出しがない:\n%s", got)
	}

	// 通常プラグインだけの生成では、追加 import が入らないことも確かめる。
	registry2, err := BuildRegistry([]string{"inilib"})
	if err != nil {
		t.Fatal(err)
	}
	tree2, err := parser.ParseSource("「あ」と表示。\n", "main.nako3", registry2.FuncList())
	if err != nil {
		t.Fatal(err)
	}
	prog2, err := compiler.Compile(tree2, "main.nako3", registry2)
	if err != nil {
		t.Fatal(err)
	}
	src2, err := Generate(prog2, Options{Plugins: []string{"inilib"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src2), "example.com/rtx426") {
		t.Errorf("通常プラグインの生成コードへ外部 import が混入した:\n%s", src2)
	}
}

// TestRegisterExternalPluginErrors は、重複登録と必須項目の不足が
// エラーになることを確かめる。
func TestRegisterExternalPluginErrors(t *testing.T) {
	valid := ExternalPlugin{
		Plugin:      func() stdlib.Plugin { return inilib.New() },
		Call:        "rtx.TestLib()",
		ImportPath:  "example.com/rtx426",
		ImportAlias: "rtx",
	}
	if err := RegisterExternalPlugin("nodelib", valid); err == nil {
		t.Error("既存プラグインと同名の登録が成功してしまった")
	}
	if err := RegisterExternalPlugin("", valid); err == nil {
		t.Error("名前が空の登録が成功してしまった")
	}
	broken := valid
	broken.Plugin = nil
	if err := RegisterExternalPlugin("broken426", broken); err == nil {
		t.Error("Plugin が nil の登録が成功してしまった")
	}
	broken = valid
	broken.ImportPath = ""
	if err := RegisterExternalPlugin("broken426", broken); err == nil {
		t.Error("ImportPath が空の登録が成功してしまった")
	}
	if _, ok := pluginConstructors["broken426"]; ok {
		t.Error("失敗した登録がプラグイン表に残っている")
	}
}
