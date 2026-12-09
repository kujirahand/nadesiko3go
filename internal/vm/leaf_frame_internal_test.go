package vm

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/compiler"
	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/parser"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

func TestLeafFrameReturnedAfterMonitoredError(t *testing.T) {
	const source = `●(Xで)失敗とは
「失敗」のエラー発生
ここまで
●呼ぶとは
エラー監視
  0で失敗
エラーならば
ここまで
ここまで
呼ぶ
`
	registry := stdlib.NewRegistry()
	tree, err := parser.ParseSource(source, "main.nako3", registry.FuncList())
	if err != nil {
		t.Fatal(err)
	}
	prog, err := compiler.Compile(tree, "main.nako3", registry)
	if err != nil {
		t.Fatal(err)
	}
	machine := New(prog, registry, &Collector{}, DefaultOptions())
	if err := machine.Run(); err != nil {
		t.Fatal(err)
	}

	// main -> 呼ぶ -> 失敗 are all leaf activations. The innermost frame
	// unwinds by panic and must be returned just like the two normal returns.
	if got, want := len(machine.leafFrames), 3; got != want {
		t.Fatalf("returned leaf frames = %d, want %d", got, want)
	}
}

// エラー監視で受け止められない実行時エラーが入れ子の呼び出しから抜けた
// ときも、呼び出し深さが元に戻ることを確かめる。戻らないと、VMを使い回す
// GUI実行で深さの数えがずれ続ける (Run / runDynamicMain も受け止め側)。
func TestCallDepthRestoredAfterUnhandledNestedError(t *testing.T) {
	const source = `●失敗とは
「失敗」のエラー発生
ここまで
●呼ぶとは
失敗
ここまで
呼ぶ
`
	registry := stdlib.NewRegistry()
	tree, err := parser.ParseSource(source, "main.nako3", registry.FuncList())
	if err != nil {
		t.Fatal(err)
	}
	prog, err := compiler.Compile(tree, "main.nako3", registry)
	if err != nil {
		t.Fatal(err)
	}
	machine := New(prog, registry, &Collector{}, DefaultOptions())
	if err := machine.Run(); err == nil {
		t.Fatal("エラーが返りませんでした")
	}
	if machine.depth != 0 {
		t.Errorf("呼び出し深さが戻っていません: %d", machine.depth)
	}
	if machine.current != nil {
		t.Error("実行中フレームが残っています")
	}
}

func TestFreeLeafFrameClearsReferences(t *testing.T) {
	stack := []value.Value{value.String("stack reference")}
	f := &frame{
		// Returning a value pops it before the frame is freed, leaving its slot
		// outside the live slice but still inside the backing array.
		stack: stack[:0],
		cells: []value.Cell{{Value: value.String("cell reference")}},
	}
	f.specials[ir.SpecialSore] = value.String("special reference")

	machine := &VM{}
	machine.freeLeafFrame(f)

	if got := f.stack[:cap(f.stack)][0].Kind(); got != value.KindUndefined {
		t.Errorf("pooled stack slot kind = %v, want undefined", got)
	}
	if got := f.cells[0].Value.Kind(); got != value.KindUndefined {
		t.Errorf("pooled cell kind = %v, want undefined", got)
	}
	if got := f.specials[ir.SpecialSore].Kind(); got != value.KindUndefined {
		t.Errorf("pooled special kind = %v, want undefined", got)
	}
}
