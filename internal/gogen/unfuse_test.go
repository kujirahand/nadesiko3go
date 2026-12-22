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

// --- Issue #602: 新融合命令はすべて元の並びへ戻す ---

func TestExpand602(t *testing.T) {
	tests := []struct {
		name string
		inst ir.Inst
		want []ir.Op
	}{
		{"IndexSetAt", ir.Inst{Op: ir.OpIndexSetAt, A: ir.EncodeIndexSetAt(ir.SrcLocal, ir.SrcConst, ir.SrcGlobal), B: 1, C: ir.EncodeIndexSetAtOperands(2, 3)},
			[]ir.Op{ir.OpLoadLocal, ir.OpLoadConst, ir.OpLoadGlobal, ir.OpIndexSet}},
		{"ReturnAt", ir.Inst{Op: ir.OpReturnAt, A: int32(ir.SrcLocal), B: 2},
			[]ir.Op{ir.OpLoadLocal, ir.OpReturn}},
		{"BinaryReturn", ir.Inst{Op: ir.OpBinaryReturn, A: int32(ir.BinAdd)},
			[]ir.Op{ir.OpBinary, ir.OpReturn}},
		{"BinaryAtReturn", ir.Inst{Op: ir.OpBinaryAtReturn, A: ir.EncodeBinaryAt(ir.BinMul, ir.SrcLocal, ir.SrcConst), B: 1, C: 2},
			[]ir.Op{ir.OpLoadLocal, ir.OpLoadConst, ir.OpBinary, ir.OpReturn}},
	}
	for _, tt := range tests {
		seq, ok := expandFused(tt.inst)
		if !ok {
			t.Errorf("%s: 展開されませんでした", tt.name)
			continue
		}
		if len(seq) != len(tt.want) {
			t.Errorf("%s: 展開後の命令数 = %d, want %d (%v)", tt.name, len(seq), len(tt.want), seq)
			continue
		}
		for i, op := range tt.want {
			if seq[i].Op != op {
				t.Errorf("%s: seq[%d] = %s, want %s", tt.name, i, seq[i].Op, op)
			}
		}
	}
	// IndexSetAt の展開では IndexSet の B=1 と、値の添字が保たれること
	seq, _ := expandFused(ir.Inst{Op: ir.OpIndexSetAt, A: ir.EncodeIndexSetAt(ir.SrcLocal, ir.SrcConst, ir.SrcGlobal), B: 1, C: ir.EncodeIndexSetAtOperands(2, 3)})
	if seq[3].B != 1 {
		t.Errorf("IndexSet の B = %d, want 1", seq[3].B)
	}
	if seq[2].A != 3 {
		t.Errorf("値の Load の A = %d, want 3", seq[2].A)
	}
	if seq[1].A != 2 {
		t.Errorf("添字の Load の A = %d, want 2", seq[1].A)
	}
	// Return 系の展開では Return の A=1 が保たれること
	seq, _ = expandFused(ir.Inst{Op: ir.OpReturnAt, A: int32(ir.SrcLocal), B: 2})
	if seq[1].A != 1 {
		t.Errorf("Return の A = %d, want 1", seq[1].A)
	}
}
