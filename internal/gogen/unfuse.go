package gogen

import (
	"fmt"

	"github.com/kujirahand/nadesiko3go/internal/ir"
)

// unfuseProgram は、gogen の型推論 (types.go) がまだ知らない融合命令を、
// 覗き穴最適化 (compiler/peephole.go) がまとめる前の命令列へ戻した写しを返す。
//
// 戻すのは次のもの。
//
//   - OpBinaryWith / OpBinaryWithStoreLocal / OpCopyToLocal
//   - OpIndexSetAt / OpReturnAt / OpBinaryReturn / OpBinaryAtReturn (取得元に関係なく常に)
//   - 取得元にシステム値 (ir.SrcSpecial) を含む OpBinaryAt などの融合命令
//
// これらはVMのディスパッチを減らすための命令で、生成するGoのコードでは
// Goコンパイラが同じ最適化をするので、まとめたままにする利点がない。
// 一方、型推論は融合命令ごとに読み書きするスロットを知っている必要があり、
// 知らない命令を素通りさせると「数値と証明した変数」を取り違えかねない。
// 元の並びに戻せば、型推論も出力も最適化を入れる前と同じになる。
func unfuseProgram(prog *ir.Program) (*ir.Program, error) {
	out := *prog
	out.Funcs = make([]ir.Func, len(prog.Funcs))
	for fi := range prog.Funcs {
		fn := prog.Funcs[fi]
		code, changed := unfuseCode(fn.Code)
		if changed {
			fn.Code = code
			maxStack, _, err := ir.ComputeDepths(fi, fn)
			if err != nil {
				return nil, fmt.Errorf("融合命令を戻せません: %w", err)
			}
			fn.MaxStack = maxStack
		}
		out.Funcs[fi] = fn
	}
	return &out, nil
}

// unfuseCode は1関数分の命令列を戻す。戻す命令が無ければ元のまま返す。
func unfuseCode(code []ir.Inst) ([]ir.Inst, bool) {
	need := false
	for _, inst := range code {
		if _, ok := expandFused(inst); ok {
			need = true
			break
		}
	}
	if !need {
		return code, false
	}

	// moved[i] は元の命令 i が新しい命令列のどこから始まるか。飛び先の
	// つけ替えに使う。末尾 (len(code)) も飛び先になりうるので1つ多く取る。
	moved := make([]int, len(code)+1)
	out := make([]ir.Inst, 0, len(code)+len(code)/2)
	for pc, inst := range code {
		moved[pc] = len(out)
		if seq, ok := expandFused(inst); ok {
			out = append(out, seq...)
			continue
		}
		out = append(out, inst)
	}
	moved[len(code)] = len(out)

	for i := range out {
		switch out[i].Op {
		case ir.OpJump, ir.OpJumpIfFalse, ir.OpJumpIfTrue, ir.OpTry,
			ir.OpJumpIfBinaryAt, ir.OpJumpIfNotBinaryAt:
			if a := int(out[i].A); a >= 0 && a < len(moved) {
				out[i].A = int32(moved[a])
			}
		}
	}
	return out, true
}

// expandFused は、戻す対象の命令なら元の並びを返す。飛び先 (A) は元の
// 命令列での番号のまま入れておき、unfuseCode がまとめてつけ替える。
func expandFused(inst ir.Inst) ([]ir.Inst, bool) {
	pos := inst.Pos
	load := func(src ir.Src, index int32) ir.Inst {
		return ir.Inst{Op: loadOp(src), A: index, Pos: pos}
	}
	switch inst.Op {
	case ir.OpBinaryWith:
		op, right := ir.DecodeBinaryWith(inst.A)
		return []ir.Inst{
			load(right, inst.B),
			{Op: ir.OpBinary, A: int32(op), Pos: pos},
		}, true
	case ir.OpBinaryWithStoreLocal:
		op, right := ir.DecodeBinaryWith(inst.A)
		return []ir.Inst{
			load(right, inst.B),
			{Op: ir.OpBinary, A: int32(op), Pos: pos},
			{Op: ir.OpStoreLocal, A: inst.C, Pos: pos},
		}, true
	case ir.OpCopyToLocal:
		return []ir.Inst{
			load(ir.Src(inst.A), inst.B),
			{Op: ir.OpStoreLocal, A: inst.C, Pos: pos},
		}, true
	case ir.OpBinaryAt:
		op, left, right := ir.DecodeBinaryAt(inst.A)
		if left != ir.SrcSpecial && right != ir.SrcSpecial {
			return nil, false
		}
		return []ir.Inst{
			load(left, inst.B),
			load(right, inst.C),
			{Op: ir.OpBinary, A: int32(op), Pos: pos},
		}, true
	case ir.OpBinaryAtStoreLocal:
		op, left, right, dst := ir.DecodeBinaryAtStoreLocal(inst.A)
		if left != ir.SrcSpecial && right != ir.SrcSpecial {
			return nil, false
		}
		return []ir.Inst{
			load(left, inst.B),
			load(right, inst.C),
			{Op: ir.OpBinary, A: int32(op), Pos: pos},
			{Op: ir.OpStoreLocal, A: dst, Pos: pos},
		}, true
	case ir.OpJumpIfBinaryAt, ir.OpJumpIfNotBinaryAt:
		op, left, right, rightIdx := ir.DecodeJumpBinaryAt(inst.C)
		if left != ir.SrcSpecial && right != ir.SrcSpecial {
			return nil, false
		}
		jump := ir.OpJumpIfFalse
		if inst.Op == ir.OpJumpIfBinaryAt {
			jump = ir.OpJumpIfTrue
		}
		return []ir.Inst{
			load(left, inst.B),
			load(right, rightIdx),
			{Op: ir.OpBinary, A: int32(op), Pos: pos},
			{Op: jump, A: inst.A, Pos: pos},
		}, true
	case ir.OpIndexGetAt:
		arrSrc, idxSrc := ir.DecodeIndexGetAt(inst.A)
		if arrSrc != ir.SrcSpecial && idxSrc != ir.SrcSpecial {
			return nil, false
		}
		return []ir.Inst{
			load(arrSrc, inst.B),
			load(idxSrc, inst.C),
			{Op: ir.OpIndexGet, B: 1, Pos: pos},
		}, true
	case ir.OpIndexSetAt:
		arrSrc, idxSrc, valSrc := ir.DecodeIndexSetAt(inst.A)
		idx, val := ir.DecodeIndexSetAtOperands(inst.C)
		return []ir.Inst{
			load(arrSrc, inst.B),
			load(idxSrc, idx),
			load(valSrc, val),
			{Op: ir.OpIndexSet, B: 1, Pos: pos},
		}, true
	case ir.OpReturnAt:
		return []ir.Inst{
			load(ir.Src(inst.A), inst.B),
			{Op: ir.OpReturn, A: 1, Pos: pos},
		}, true
	case ir.OpBinaryReturn:
		return []ir.Inst{
			{Op: ir.OpBinary, A: inst.A, Pos: pos},
			{Op: ir.OpReturn, A: 1, Pos: pos},
		}, true
	case ir.OpBinaryAtReturn:
		op, left, right := ir.DecodeBinaryAt(inst.A)
		return []ir.Inst{
			load(left, inst.B),
			load(right, inst.C),
			{Op: ir.OpBinary, A: int32(op), Pos: pos},
			{Op: ir.OpReturn, A: 1, Pos: pos},
		}, true
	}
	return nil, false
}

// loadOp は取得元を、それを積む Load 命令に戻す。
func loadOp(src ir.Src) ir.Op {
	switch src {
	case ir.SrcConst:
		return ir.OpLoadConst
	case ir.SrcLocal:
		return ir.OpLoadLocal
	case ir.SrcCapture:
		return ir.OpLoadCapture
	case ir.SrcGlobal:
		return ir.OpLoadGlobal
	default:
		return ir.OpLoadSpecial
	}
}
