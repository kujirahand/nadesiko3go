package gogen

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/compiler"
	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/parser"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
)

// unfuseForTest は Generate が型推論の前に行う展開を、解析関数を直接
// 呼ぶテストでも同じように行う。
func unfuseForTest(t *testing.T, prog *ir.Program) *ir.Program {
	t.Helper()
	out, err := unfuseProgram(prog)
	if err != nil {
		t.Fatalf("unfuse: %v", err)
	}
	return out
}

// 展開で命令が増えた分、エラー監視 (OpTry) の飛び先も後ろへずれることを
// 確かめる。ずれないと、ハンドラの途中へ飛んでしまう。
func TestUnfuseRetargetsTry(t *testing.T) {
	code := []ir.Inst{
		{Op: ir.OpTry, A: 3},
		{Op: ir.OpCopyToLocal, A: int32(ir.SrcConst), B: 0, C: 0}, // 2命令へ展開
		{Op: ir.OpEndTry},
		{Op: ir.OpLoadConst, A: 0}, // ハンドラの先頭 (元の3番)
		{Op: ir.OpReturn},
	}
	out, changed := unfuseCode(code)
	if !changed {
		t.Fatal("展開されませんでした")
	}
	if got, want := out[0].A, int32(4); got != want {
		t.Errorf("OpTry の飛び先 = %d, want %d (ハンドラの先頭)", got, want)
	}
	if out[4].Op != ir.OpLoadConst {
		t.Errorf("飛び先の命令 = %s, want OpLoadConst", out[4].Op)
	}
}

// 展開後には、型推論が扱わない融合命令が残らず、検証も通ることを確かめる。
func TestUnfuseRemovesNewFusedInstructions(t *testing.T) {
	const source = `●(Nの)融合確認とは
  S = 0
  X = N
  Y = X
  (回数 < N)の間
    S = (X * 2) + Y
    回数 = 回数 + 1
  ここまで
  B = (X + 1) * Y
  S + Bを戻す
ここまで
3の融合確認を表示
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
	// 前提: 最適化後の命令列には新しい融合命令が出ている
	fused := 0
	for _, fn := range prog.Funcs {
		for _, inst := range fn.Code {
			if _, ok := expandFused(inst); ok {
				fused++
			}
		}
	}
	if fused == 0 {
		t.Fatal("テストの前提が崩れています: 展開する命令がありません")
	}

	out := unfuseForTest(t, prog)
	for fi, fn := range out.Funcs {
		for pc, inst := range fn.Code {
			if _, ok := expandFused(inst); ok {
				t.Errorf("Funcs[%d].Code[%d] に %s が残っています", fi, pc, inst.Op)
			}
		}
	}
	if err := out.Validate(); err != nil {
		t.Fatalf("展開後のIRが検証を通りません: %v", err)
	}
	// 元のプログラムは書き換えない
	again := 0
	for _, fn := range prog.Funcs {
		for _, inst := range fn.Code {
			if _, ok := expandFused(inst); ok {
				again++
			}
		}
	}
	if again != fused {
		t.Fatalf("元のプログラムが書き換えられました: %d → %d", fused, again)
	}
}
