package ir_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/ir"
)

// program builds a one-function program around the given code, with enough
// surrounding structure to be valid.
func program(code []ir.Inst, maxStack int) ir.Program {
	return ir.Program{
		Version:   ir.CurrentVersion,
		Consts:    []ir.Const{{Kind: ir.ConstNumber, Num: 1}},
		Globals:   []string{"A"},
		Sources:   []ir.SourceFile{{Name: "main.nako3"}},
		Positions: []ir.SourcePos{{}},
		Funcs:     []ir.Func{{Name: "main", NumVars: 1, Code: code, MaxStack: maxStack}},
	}
}

func TestStackDelta(t *testing.T) {
	tests := []struct {
		inst         ir.Inst
		needs, delta int
	}{
		{ir.Inst{Op: ir.OpLoadConst}, 0, +1},
		{ir.Inst{Op: ir.OpPop}, 1, -1},
		{ir.Inst{Op: ir.OpDup}, 1, +1},
		{ir.Inst{Op: ir.OpBinary}, 2, -1},
		{ir.Inst{Op: ir.OpEnsureArray}, 1, 0},
		{ir.Inst{Op: ir.OpMakeArray, B: 3}, 3, -2},
		{ir.Inst{Op: ir.OpMakeDict, B: 2}, 4, -3},
		// container と添字を取って値を1つ積む
		{ir.Inst{Op: ir.OpIndexGet, B: 2}, 3, -2},
		// container、添字、値を取って container を積む
		{ir.Inst{Op: ir.OpIndexSet, B: 1}, 3, -2},
		{ir.Inst{Op: ir.OpCallStd, B: 2}, 2, -1},
		{ir.Inst{Op: ir.OpCallValue, B: 2}, 3, -2},
		{ir.Inst{Op: ir.OpReturn, A: 1}, 1, -1},
		{ir.Inst{Op: ir.OpReturn, A: 0}, 0, 0},
		// 左辺をスタックから取り、結果を積む
		{ir.Inst{Op: ir.OpBinaryWith}, 1, 0},
		{ir.Inst{Op: ir.OpBinaryWithStoreLocal}, 1, -1},
		{ir.Inst{Op: ir.OpCopyToLocal}, 0, 0},
	}
	for _, tt := range tests {
		needs, delta := ir.StackDelta(tt.inst)
		if needs != tt.needs || delta != tt.delta {
			t.Errorf("%s(A=%d,B=%d) = (needs %d, delta %d), want (%d, %d)",
				tt.inst.Op, tt.inst.A, tt.inst.B, needs, delta, tt.needs, tt.delta)
		}
	}
}

func TestValidateAcceptsGoodProgram(t *testing.T) {
	p := program([]ir.Inst{
		{Op: ir.OpLoadConst, A: 0},
		{Op: ir.OpStoreGlobal, A: 0},
		{Op: ir.OpReturn, A: 0},
	}, 1)
	if err := p.Validate(); err != nil {
		t.Fatalf("Validate = %v, want nil", err)
	}
}

func TestValidateAcceptsPackedUnsigned16BitIndex(t *testing.T) {
	const maxUint16 = int32(65535)
	jump := program([]ir.Inst{
		{
			Op: ir.OpJumpIfNotBinaryAt,
			A:  1,
			B:  0,
			C:  ir.EncodeJumpBinaryAt(ir.BinEq, ir.SrcConst, ir.SrcConst, maxUint16),
		},
		{Op: ir.OpReturn},
	}, 0)
	jump.Consts = make([]ir.Const, int(maxUint16)+1)
	if err := jump.Validate(); err != nil {
		t.Fatalf("JumpIfNotBinaryAt Validate = %v, want nil", err)
	}

	store := program([]ir.Inst{
		{
			Op: ir.OpBinaryAtStoreLocal,
			A:  ir.EncodeBinaryAtStoreLocal(ir.BinAdd, ir.SrcConst, ir.SrcConst, maxUint16),
			B:  0,
			C:  0,
		},
		{Op: ir.OpReturn},
	}, 0)
	store.Funcs[0].NumVars = int(maxUint16) + 1
	if err := store.Validate(); err != nil {
		t.Fatalf("BinaryAtStoreLocal Validate = %v, want nil", err)
	}
}

// TestVerifyCatchesUnderflow pins the check that a broken compiler cannot ship
// code that pops from an empty stack.
func TestVerifyCatchesUnderflow(t *testing.T) {
	p := program([]ir.Inst{
		{Op: ir.OpPop},
		{Op: ir.OpReturn, A: 0},
	}, 0)
	var invalid *ir.InvalidIRError
	err := p.Validate()
	if !errors.As(err, &invalid) {
		t.Fatalf("Validate = %v, want InvalidIRError", err)
	}
	if !strings.Contains(err.Error(), "必要な値が足りません") {
		t.Errorf("メッセージ = %q", err.Error())
	}
}

// TestVerifyCatchesJoinMismatch pins the check that two paths meeting must
// agree on how deep the stack is.
func TestVerifyCatchesJoinMismatch(t *testing.T) {
	// 片方の道だけ値を1つ積んでから合流する
	p := program([]ir.Inst{
		{Op: ir.OpLoadConst, A: 0},   // 0
		{Op: ir.OpJumpIfFalse, A: 3}, // 1: 偽なら3へ(深さ0)
		{Op: ir.OpLoadConst, A: 0},   // 2: 深さ1にして落ちる
		{Op: ir.OpReturn, A: 0},      // 3: 合流点
	}, 1)
	err := p.Validate()
	if err == nil || !strings.Contains(err.Error(), "合流点のスタック深さ") {
		t.Fatalf("Validate = %v, want 合流点の不一致", err)
	}
}

func TestVerifyCatchesBadMaxStack(t *testing.T) {
	p := program([]ir.Inst{
		{Op: ir.OpLoadConst, A: 0},
		{Op: ir.OpPop},
		{Op: ir.OpReturn, A: 0},
	}, 99)
	err := p.Validate()
	if err == nil || !strings.Contains(err.Error(), "MaxStack") {
		t.Fatalf("Validate = %v, want MaxStackの不一致", err)
	}
}

func TestValidateCatchesBadIndexes(t *testing.T) {
	tests := []struct {
		name string
		code []ir.Inst
		want string
	}{
		{"定数", []ir.Inst{{Op: ir.OpLoadConst, A: 9}, {Op: ir.OpPop}, {Op: ir.OpReturn}}, "定数の添字"},
		{"ローカル", []ir.Inst{{Op: ir.OpLoadLocal, A: 9}, {Op: ir.OpPop}, {Op: ir.OpReturn}}, "ローカルスロット"},
		{"グローバル", []ir.Inst{{Op: ir.OpLoadGlobal, A: 9}, {Op: ir.OpPop}, {Op: ir.OpReturn}}, "グローバルスロット"},
		{"関数", []ir.Inst{{Op: ir.OpCallUser, A: 9}, {Op: ir.OpPop}, {Op: ir.OpReturn}}, "関数の添字"},
		{"飛び先", []ir.Inst{{Op: ir.OpJump, A: 99}, {Op: ir.OpReturn}}, "飛び先が命令範囲外"},
		{"末尾", []ir.Inst{{Op: ir.OpNop}}, "Returnで終わっていません"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := program(tt.code, 1).Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Validate = %v, want %q を含む", err, tt.want)
			}
		})
	}
}

func TestValidateRejectsWrongVersion(t *testing.T) {
	p := program([]ir.Inst{{Op: ir.OpReturn}}, 0)
	p.Version = ir.CurrentVersion + 1
	if err := p.Validate(); err == nil {
		t.Fatal("違うバージョンのIRを受理しました")
	}
}

// TestValidateConstCells pins the rules that keep a constant constant: a
// constant slot may only be written with Init, and a variable slot may not be.
func TestValidateConstCells(t *testing.T) {
	withConst := func(code []ir.Inst, constVars []int, maxStack int) ir.Program {
		p := program(code, maxStack)
		p.Funcs[0].ConstVars = constVars
		return p
	}
	tests := []struct {
		name string
		prog ir.Program
		want string
	}{
		{
			name: "定数へのStore",
			prog: withConst([]ir.Inst{
				{Op: ir.OpLoadConst}, {Op: ir.OpStoreLocal}, {Op: ir.OpReturn},
			}, []int{0}, 1),
			want: "定数スロット0へStoreLocal",
		},
		{
			name: "変数へのInit",
			prog: withConst([]ir.Inst{
				{Op: ir.OpLoadConst}, {Op: ir.OpInitLocal}, {Op: ir.OpReturn},
			}, nil, 1),
			want: "変数スロット0へInitLocal",
		},
		{
			name: "定数スロットの重複",
			prog: withConst([]ir.Inst{{Op: ir.OpReturn}}, []int{0, 0}, 0),
			want: "定数スロットが重複",
		},
		{
			name: "定数スロットが範囲外",
			prog: withConst([]ir.Inst{{Op: ir.OpReturn}}, []int{5}, 0),
			want: "定数スロットが範囲外",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.prog.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Validate = %v, want %q を含む", err, tt.want)
			}
		})
	}
}

func TestValidateCaptureAndSpecial(t *testing.T) {
	tests := []struct {
		name string
		code []ir.Inst
		fix  func(*ir.Func)
		want string
	}{
		{
			name: "捕捉スロットが範囲外",
			code: []ir.Inst{{Op: ir.OpLoadCapture, A: 3}, {Op: ir.OpPop}, {Op: ir.OpReturn}},
			want: "捕捉スロットが範囲外",
		},
		{
			name: "システム値の番号が範囲外",
			code: []ir.Inst{{Op: ir.OpLoadSpecial, A: 99}, {Op: ir.OpPop}, {Op: ir.OpReturn}},
			want: "システム値の番号が範囲外",
		},
		{
			name: "NumCapturesとCapturesの食い違い",
			code: []ir.Inst{{Op: ir.OpReturn}},
			fix:  func(f *ir.Func) { f.NumCaptures = 2 },
			want: "食い違っています",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := program(tt.code, 1)
			if tt.fix != nil {
				tt.fix(&p.Funcs[0])
			}
			err := p.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Validate = %v, want %q を含む", err, tt.want)
			}
		})
	}
}

func TestValidateCallUserRejectsCapturingFunc(t *testing.T) {
	p := ir.Program{
		Version:   ir.CurrentVersion,
		Consts:    []ir.Const{{Kind: ir.ConstNumber, Num: 1}},
		Globals:   []string{"A"},
		Sources:   []ir.SourceFile{{Name: "main.nako3"}},
		Positions: []ir.SourcePos{{}},
		Funcs: []ir.Func{
			{
				Name:     "main",
				NumVars:  1,
				Code:     []ir.Inst{{Op: ir.OpCallUser, A: 1}, {Op: ir.OpPop}, {Op: ir.OpReturn}},
				MaxStack: 1,
			},
			{
				Name:        "closure",
				NumVars:     1,
				NumCaptures: 1,
				Captures:    []ir.Capture{{FromParent: 0}},
				Code:        []ir.Inst{{Op: ir.OpReturn}},
				MaxStack:    0,
			},
		},
	}
	err := p.Validate()
	if err == nil || !strings.Contains(err.Error(), "捕捉を必要とする関数") {
		t.Fatalf("Validate = %v, want error containing '捕捉を必要とする関数'", err)
	}
}

func TestValidateNewFusedInstructions(t *testing.T) {
	good := program([]ir.Inst{
		{Op: ir.OpCopyToLocal, A: int32(ir.SrcSpecial), B: int32(ir.SpecialKaisu), C: 0},
		{Op: ir.OpLoadLocal, A: 0},
		{Op: ir.OpBinaryWith, A: ir.EncodeBinaryWith(ir.BinAdd, ir.SrcConst), B: 0},
		{Op: ir.OpBinaryWithStoreLocal, A: ir.EncodeBinaryWith(ir.BinAdd, ir.SrcSpecial), B: int32(ir.SpecialSore), C: 0},
		{Op: ir.OpReturn, A: 0},
	}, 1)
	if err := good.Validate(); err != nil {
		t.Fatalf("正しい命令列を拒否した: %v", err)
	}

	bad := []struct {
		name string
		code []ir.Inst
		want string
	}{
		{"システム値の番号が範囲外", []ir.Inst{
			{Op: ir.OpCopyToLocal, A: int32(ir.SrcSpecial), B: int32(ir.SpecialCount), C: 0},
			{Op: ir.OpReturn, A: 0},
		}, "範囲外"},
		{"代入先が範囲外", []ir.Inst{
			{Op: ir.OpCopyToLocal, A: int32(ir.SrcConst), B: 0, C: 5},
			{Op: ir.OpReturn, A: 0},
		}, "代入先"},
		{"左辺がスタックに無い", []ir.Inst{
			{Op: ir.OpBinaryWith, A: ir.EncodeBinaryWith(ir.BinAdd, ir.SrcConst), B: 0},
			{Op: ir.OpReturn, A: 0},
		}, "足りません"},
	}
	for _, tt := range bad {
		p := program(tt.code, 1)
		err := p.Validate()
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q を含むエラー", tt.name, err, tt.want)
		}
	}

	// 定数スロットへの代入は拒否する
	p := program([]ir.Inst{
		{Op: ir.OpCopyToLocal, A: int32(ir.SrcConst), B: 0, C: 0},
		{Op: ir.OpReturn, A: 0},
	}, 0)
	p.Funcs[0].ConstVars = []int{0}
	if err := p.Validate(); err == nil || !strings.Contains(err.Error(), "定数スロット") {
		t.Errorf("定数スロットへの代入: err = %v", err)
	}
}

// --- Issue #602 ---

func TestStackDelta602(t *testing.T) {
	tests := []struct {
		inst         ir.Inst
		needs, delta int
	}{
		{ir.Inst{Op: ir.OpIndexSetAt}, 0, +1},
		{ir.Inst{Op: ir.OpReturnAt}, 0, 0},
		{ir.Inst{Op: ir.OpBinaryReturn}, 2, -2},
		{ir.Inst{Op: ir.OpBinaryAtReturn}, 0, 0},
	}
	for _, tt := range tests {
		needs, delta := ir.StackDelta(tt.inst)
		if needs != tt.needs || delta != tt.delta {
			t.Errorf("%s = (needs %d, delta %d), want (%d, %d)", tt.inst.Op, needs, delta, tt.needs, tt.delta)
		}
	}
	if ir.CurrentVersion != 10 {
		t.Errorf("CurrentVersion = %d, want 10", ir.CurrentVersion)
	}
}

func TestValidate602(t *testing.T) {
	good := []struct {
		name string
		prog ir.Program
	}{
		{"IndexSetAtで終わる形", program([]ir.Inst{
			{Op: ir.OpIndexSetAt, A: ir.EncodeIndexSetAt(ir.SrcLocal, ir.SrcConst, ir.SrcConst), B: 0, C: ir.EncodeIndexSetAtOperands(0, 0)},
			{Op: ir.OpPop},
			{Op: ir.OpReturn, A: 0},
		}, 1)},
		{"ReturnAtが終端", program([]ir.Inst{
			{Op: ir.OpReturnAt, A: int32(ir.SrcLocal), B: 0},
		}, 0)},
		{"BinaryReturnが終端", program([]ir.Inst{
			{Op: ir.OpLoadConst, A: 0},
			{Op: ir.OpLoadConst, A: 0},
			{Op: ir.OpBinaryReturn, A: int32(ir.BinAdd)},
		}, 2)},
		{"BinaryAtReturnが終端", program([]ir.Inst{
			{Op: ir.OpBinaryAtReturn, A: ir.EncodeBinaryAt(ir.BinAdd, ir.SrcLocal, ir.SrcConst), B: 0, C: 0},
		}, 0)},
	}
	for _, tt := range good {
		if err := tt.prog.Validate(); err != nil {
			t.Errorf("%s: Validate = %v, want nil", tt.name, err)
		}
	}
	bad := []struct {
		name string
		code []ir.Inst
	}{
		{"IndexSetAtの値の添字が範囲外", []ir.Inst{
			{Op: ir.OpIndexSetAt, A: ir.EncodeIndexSetAt(ir.SrcLocal, ir.SrcConst, ir.SrcConst), B: 0, C: ir.EncodeIndexSetAtOperands(0, 9)},
			{Op: ir.OpPop},
			{Op: ir.OpReturn, A: 0},
		}},
		{"IndexSetAtの添字が範囲外", []ir.Inst{
			{Op: ir.OpIndexSetAt, A: ir.EncodeIndexSetAt(ir.SrcLocal, ir.SrcConst, ir.SrcConst), B: 0, C: ir.EncodeIndexSetAtOperands(9, 0)},
			{Op: ir.OpPop},
			{Op: ir.OpReturn, A: 0},
		}},
		{"ReturnAtの添字が範囲外", []ir.Inst{
			{Op: ir.OpReturnAt, A: int32(ir.SrcConst), B: 9},
		}},
		{"BinaryAtReturnの右辺が範囲外", []ir.Inst{
			{Op: ir.OpBinaryAtReturn, A: ir.EncodeBinaryAt(ir.BinAdd, ir.SrcLocal, ir.SrcConst), B: 0, C: 9},
		}},
	}
	for _, tt := range bad {
		if err := program(tt.code, 2).Validate(); err == nil {
			t.Errorf("%s: Validate = nil, want error", tt.name)
		}
	}
}

func TestReadsSpecial602(t *testing.T) {
	kaisu := int32(ir.SpecialKaisu)
	if !ir.ReadsSpecial(ir.Inst{Op: ir.OpReturnAt, A: int32(ir.SrcSpecial), B: kaisu}, ir.SpecialKaisu) {
		t.Error("ReturnAt の SrcSpecial を検出できない")
	}
	if !ir.ReadsSpecial(ir.Inst{Op: ir.OpIndexSetAt, A: ir.EncodeIndexSetAt(ir.SrcLocal, ir.SrcConst, ir.SrcSpecial), B: 0, C: ir.EncodeIndexSetAtOperands(0, kaisu)}, ir.SpecialKaisu) {
		t.Error("IndexSetAt の値 SrcSpecial を検出できない")
	}
	if !ir.ReadsSpecial(ir.Inst{Op: ir.OpBinaryAtReturn, A: ir.EncodeBinaryAt(ir.BinAdd, ir.SrcSpecial, ir.SrcConst), B: kaisu, C: 0}, ir.SpecialKaisu) {
		t.Error("BinaryAtReturn の SrcSpecial を検出できない")
	}
	if ir.ReadsSpecial(ir.Inst{Op: ir.OpBinaryReturn, A: int32(ir.BinAdd)}, ir.SpecialKaisu) {
		t.Error("BinaryReturn は Src を持たない")
	}
}
