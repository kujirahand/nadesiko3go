package vm

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/errs"
	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/ops"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// run executes a frame, resuming at an error handler when a runtime error is
// raised inside an error-monitored region.
//
// The resume lives here rather than in the interpreter loop because the error
// can come from anywhere: an instruction, a command, or a nested call.
//
// hasTry says whether the function contains OpTry (エラー監視). Without one,
// protect's defer/recover would only re-panic, so the loop runs directly and
// each call saves a defer and a recover (再帰が主体のケースで効く)。
func (m *VM) run(f *frame, hasTry bool) value.Value {
	if !hasTry {
		return m.execute(f, 0)
	}
	pc := 0
	for {
		result, handled, target := m.protect(f, pc)
		if !handled {
			return result
		}
		pc = target
	}
}

// protect runs the loop from pc. When a runtime error escapes and this frame
// has an error-monitored region open, it reports where to resume instead of
// letting the error through.
func (m *VM) protect(f *frame, pc int) (result value.Value, handled bool, target int) {
	state := m.CallState()
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		// 終了 (exitPanic) は nakoPanic ではないので、ここで再 panic されて
		// エラー監視を通過する (#337)
		np, isNako := r.(nakoPanic)
		if !isNako || len(f.handlers) == 0 {
			panic(r)
		}
		// 途中の入れ子の呼び出しは後始末をせずに抜けているので戻す (→ callClosure)
		m.RestoreCallState(state)
		h := f.handlers[len(f.handlers)-1]
		f.handlers = f.handlers[:len(f.handlers)-1]
		f.stack = f.stack[:h.stackDepth]
		// 『エラーメッセージ』で捕まえた内容を読めるようにする
		f.specials[ir.SpecialErrorMessage] = value.String(np.err.Msg)
		result, handled, target = value.Undefined(), true, h.target
	}()
	return m.execute(f, pc), false, 0
}

// execute is the interpreter loop for one frame.
func (m *VM) execute(f *frame, pc int) value.Value {
	// 命令列と上限はループの間ずっと同じ。毎回たどり直さない。
	code := f.fn.Code
	maxInstructions := m.options.MaxInstructions
	// 以前のフレームで継続が選ばれて延長済みなら、その上限を引き継ぐ (#449)。
	if m.extendedMaxInstructions > maxInstructions {
		maxInstructions = m.extendedMaxInstructions
	}
dispatch:
	for pc < len(code) {
		if m.hasExternal {
			m.PollExternalEvents()
		}
		// 外部からの停止要求 (#590)。ブロックを数える前に確認する。
		if m.stopRequested.Load() {
			panic(stopPanic{})
		}
		// Jump targets and the instruction after a control transfer are basic
		// block starts. Charge a straight-line block once here instead of doing
		// an increment and comparison for every dispatch in the hot loop.
		blockEnd := pc + 1
		if pc < len(f.blockEnds) && f.blockEnds[pc] > int32(pc) {
			blockEnd = int(f.blockEnds[pc])
		}
		limitReached := false
		blockCount := uint64(blockEnd - pc)
		if maxInstructions > 0 && (m.executed >= maxInstructions || blockCount > maxInstructions-m.executed) {
			// Keep the old boundary exact: run the remaining permitted
			// instructions, then fail at the first instruction over the limit.
			// m.executed can already sit past the limit: the limit error is
			// catchable by エラー監視, and protect() resumes at the handler with
			// the over-limit count kept. Both are uint64, so the subtraction
			// must be clamped or it wraps and blockEnd runs past the block.
			var allowed uint64
			if m.executed < maxInstructions {
				allowed = maxInstructions - m.executed
			}
			blockEnd = pc + int(allowed)
			m.executed += allowed
			limitReached = true
		} else {
			m.executed += blockCount
		}

		for pc < blockEnd {
			// 命令は20バイトある。1命令ごとに丸ごと写さず、参照で読む。
			inst := &code[pc]
			pc++

			switch inst.Op {
			case ir.OpNop:

			case ir.OpLoadConst:
				f.push(m.constValue(int(inst.A)))

			case ir.OpPop:
				f.pop()

			case ir.OpDup:
				v := f.pop()
				f.push(v)
				f.push(v)

			case ir.OpLoadLocal:
				f.push(f.locals[inst.A].Get())

			case ir.OpStoreLocal:
				m.setCell(f.locals[inst.A], f.pop(), int(inst.Pos))

			case ir.OpInitLocal:
				m.initCell(f.locals[inst.A], f.pop(), int(inst.Pos))

			case ir.OpLoadCapture:
				f.push(f.captures[inst.A].Get())

			case ir.OpStoreCapture:
				m.setCell(f.captures[inst.A], f.pop(), int(inst.Pos))

			case ir.OpLoadGlobal:
				f.push(m.getGlobal(m.globals[inst.A]))

			case ir.OpStoreGlobal:
				m.setCell(m.globals[inst.A], f.pop(), int(inst.Pos))

			case ir.OpInitGlobal:
				m.initCell(m.globals[inst.A], f.pop(), int(inst.Pos))

			case ir.OpLoadSpecial:
				f.push(m.loadSpecial(f, ir.Special(inst.A)))

			case ir.OpStoreSpecial:
				m.storeSpecial(f, ir.Special(inst.A), f.pop())

			case ir.OpStoreSoreAndLocal:
				v := f.locals[inst.A].Get()
				f.specials[ir.SpecialSore] = v
				m.setCell(f.locals[inst.B], v, int(inst.Pos))

			case ir.OpStoreSoreAndGlobal:
				v := f.locals[inst.A].Get()
				f.specials[ir.SpecialSore] = v
				m.setCell(m.globals[inst.B], v, int(inst.Pos))

			case ir.OpBinary:
				b := f.pop()
				a := f.pop()
				f.push(ops.Binary(ir.BinaryOp(inst.A), a, b))

			case ir.OpBinaryStoreLocal:
				b := f.pop()
				a := f.pop()
				m.setCell(f.locals[inst.B], ops.Binary(ir.BinaryOp(inst.A), a, b), int(inst.Pos))

			case ir.OpBinaryStoreGlobal:
				b := f.pop()
				a := f.pop()
				m.setCell(m.globals[inst.B], ops.Binary(ir.BinaryOp(inst.A), a, b), int(inst.Pos))

			case ir.OpBinaryAt:
				// 取得を関数に切り出すと、その1段だけで測れるほど遅くなる
				// (AGENTS.md §6)。ここは展開したまま置く。
				op, left, right := ir.DecodeBinaryAt(inst.A)
				var a, b value.Value
				switch left {
				case ir.SrcLocal:
					a = f.locals[inst.B].Get()
				case ir.SrcConst:
					a = m.constValue(int(inst.B))
				case ir.SrcGlobal:
					a = m.getGlobal(m.globals[inst.B])
				case ir.SrcSpecial:
					a = m.loadSpecial(f, ir.Special(inst.B))
				default:
					a = f.captures[inst.B].Get()
				}
				switch right {
				case ir.SrcLocal:
					b = f.locals[inst.C].Get()
				case ir.SrcConst:
					b = m.constValue(int(inst.C))
				case ir.SrcGlobal:
					b = m.getGlobal(m.globals[inst.C])
				case ir.SrcSpecial:
					b = m.loadSpecial(f, ir.Special(inst.C))
				default:
					b = f.captures[inst.C].Get()
				}
				f.push(ops.Binary(op, a, b))

			case ir.OpBinaryAtStoreLocal:
				op, left, right, dst := ir.DecodeBinaryAtStoreLocal(inst.A)
				var a, b value.Value
				switch left {
				case ir.SrcLocal:
					a = f.locals[inst.B].Get()
				case ir.SrcConst:
					a = m.constValue(int(inst.B))
				case ir.SrcGlobal:
					a = m.getGlobal(m.globals[inst.B])
				case ir.SrcSpecial:
					a = m.loadSpecial(f, ir.Special(inst.B))
				default:
					a = f.captures[inst.B].Get()
				}
				switch right {
				case ir.SrcLocal:
					b = f.locals[inst.C].Get()
				case ir.SrcConst:
					b = m.constValue(int(inst.C))
				case ir.SrcGlobal:
					b = m.getGlobal(m.globals[inst.C])
				case ir.SrcSpecial:
					b = m.loadSpecial(f, ir.Special(inst.C))
				default:
					b = f.captures[inst.C].Get()
				}
				m.setCell(f.locals[dst], ops.Binary(op, a, b), int(inst.Pos))

			case ir.OpBinaryWith, ir.OpBinaryWithStoreLocal:
				// 『(式) + X』の形。左辺は式の結果としてスタックにあり、
				// 右辺だけを取得元から直に読む。展開したまま置く (§6)。
				op, right := ir.DecodeBinaryWith(inst.A)
				var b value.Value
				switch right {
				case ir.SrcLocal:
					b = f.locals[inst.B].Get()
				case ir.SrcConst:
					b = m.constValue(int(inst.B))
				case ir.SrcGlobal:
					b = m.getGlobal(m.globals[inst.B])
				case ir.SrcSpecial:
					b = m.loadSpecial(f, ir.Special(inst.B))
				default:
					b = f.captures[inst.B].Get()
				}
				v := ops.Binary(op, f.pop(), b)
				if inst.Op == ir.OpBinaryWith {
					f.push(v)
				} else {
					m.setCell(f.locals[inst.C], v, int(inst.Pos))
				}

			case ir.OpCopyToLocal:
				var v value.Value
				switch ir.Src(inst.A) {
				case ir.SrcLocal:
					v = f.locals[inst.B].Get()
				case ir.SrcConst:
					v = m.constValue(int(inst.B))
				case ir.SrcGlobal:
					v = m.getGlobal(m.globals[inst.B])
				case ir.SrcSpecial:
					v = m.loadSpecial(f, ir.Special(inst.B))
				default:
					v = f.captures[inst.B].Get()
				}
				m.setCell(f.locals[inst.C], v, int(inst.Pos))

			case ir.OpUnary:
				f.push(ops.Unary(ir.UnaryOp(inst.A), f.pop()))

			case ir.OpMakeArray:
				f.push(value.ArrayValue(value.NewArray(f.popN(int(inst.B))...)))

			case ir.OpEnsureArray:
				f.push(m.EnsureArray(f.pop()))

			case ir.OpMakeDict:
				items := f.popN(int(inst.B) * 2)
				d := value.NewDict()
				for i := 0; i+1 < len(items); i += 2 {
					d.Set(value.ToString(items[i]), items[i+1])
				}
				f.push(value.DictValue(d))

			case ir.OpIndexGet:
				indexes := f.popN(int(inst.B))
				container := f.pop()
				f.push(m.indexGet(container, indexes, int(inst.Pos)))

			case ir.OpIndexGetAt:
				arrSrc, idxSrc := ir.DecodeIndexGetAt(inst.A)
				var container, idxVal value.Value
				switch arrSrc {
				case ir.SrcLocal:
					container = f.locals[inst.B].Get()
				case ir.SrcGlobal:
					container = m.getGlobal(m.globals[inst.B])
				case ir.SrcCapture:
					container = f.captures[inst.B].Get()
				case ir.SrcSpecial:
					container = m.loadSpecial(f, ir.Special(inst.B))
				default:
					container = m.constValue(int(inst.B))
				}
				switch idxSrc {
				case ir.SrcLocal:
					idxVal = f.locals[inst.C].Get()
				case ir.SrcConst:
					idxVal = m.constValue(int(inst.C))
				case ir.SrcGlobal:
					idxVal = m.getGlobal(m.globals[inst.C])
				case ir.SrcSpecial:
					idxVal = m.loadSpecial(f, ir.Special(inst.C))
				default:
					idxVal = f.captures[inst.C].Get()
				}

				if arr, ok := container.Array(); ok {
					if num, ok := idxVal.Number(); ok {
						i := int(num)
						if float64(i) == num && i >= 0 && i < arr.Len() {
							f.push(arr.Get(i))
							continue
						}
					}
				}
				f.push(m.indexGet(container, []value.Value{idxVal}, int(inst.Pos)))

			case ir.OpIndexSet:
				v := f.pop()
				indexes := f.popN(int(inst.B))
				container := f.pop()
				f.push(m.indexSet(container, indexes, v, int(inst.Pos)))

			case ir.OpIndexSetAt:
				// 『A[I]=V』の形。container・添字・値を取得元から直に読む。
				// 取得は展開したまま置く (§6)。
				arrSrc, idxSrc, valSrc := ir.DecodeIndexSetAt(inst.A)
				idx, val := ir.DecodeIndexSetAtOperands(inst.C)
				var container, idxVal, v value.Value
				switch arrSrc {
				case ir.SrcLocal:
					container = f.locals[inst.B].Get()
				case ir.SrcGlobal:
					container = m.getGlobal(m.globals[inst.B])
				case ir.SrcCapture:
					container = f.captures[inst.B].Get()
				case ir.SrcSpecial:
					container = m.loadSpecial(f, ir.Special(inst.B))
				default:
					container = m.constValue(int(inst.B))
				}
				switch idxSrc {
				case ir.SrcLocal:
					idxVal = f.locals[idx].Get()
				case ir.SrcConst:
					idxVal = m.constValue(int(idx))
				case ir.SrcGlobal:
					idxVal = m.getGlobal(m.globals[idx])
				case ir.SrcSpecial:
					idxVal = m.loadSpecial(f, ir.Special(idx))
				default:
					idxVal = f.captures[idx].Get()
				}
				switch valSrc {
				case ir.SrcLocal:
					v = f.locals[val].Get()
				case ir.SrcConst:
					v = m.constValue(int(val))
				case ir.SrcGlobal:
					v = m.getGlobal(m.globals[val])
				case ir.SrcSpecial:
					v = m.loadSpecial(f, ir.Special(val))
				default:
					v = f.captures[val].Get()
				}

				// 配列への非負整数の添字なら直に書く。範囲外でも Array.Set が
				// 伸ばすのでここで済む。負数・小数・巨大な添字は storeOne に任せる
				// (配列要素ではなくプロパティになる)。
				if arr, ok := container.Array(); ok {
					if num, ok := idxVal.Number(); ok && num >= 0 && num <= value.MaxArrayIndex {
						i := int(num)
						if float64(i) == num {
							arr.Set(i, v)
							f.push(container)
							continue
						}
					}
				}
				f.push(m.indexSet1(container, idxVal, v))

			case ir.OpIterKeys:
				f.push(m.iterKeys(f.pop()))

			case ir.OpLen:
				arr, ok := f.pop().Array()
				if !ok {
					f.push(value.Number(0))
					break
				}
				f.push(value.Number(float64(arr.Len())))

			case ir.OpMakeFunc:
				f.push(value.FuncValue(m.makeClosure(int(inst.A), f)))

			case ir.OpCallStd:
				args := f.popN(int(inst.B))
				f.push(m.callStd(int(inst.A), args, int(inst.Pos)))

			case ir.OpCallUser:
				// 引数はコピーせずスタックの一部を貸す。呼び出し先は
				// 受け取った値をセルへ写して、それきり持たない。
				args := f.borrowN(int(inst.B))
				f.push(m.call(int(inst.A), args))

			case ir.OpCallValue:
				args := f.borrowN(int(inst.B))
				callee := f.pop()
				fnRef, ok := callee.Func()
				if !ok {
					m.failAt("関数ではない値を呼び出そうとしました。", int(inst.Pos))
				}
				f.push(m.callClosure(fnRef.ID, fnRef.Captured, args))

			case ir.OpJump:
				pc = int(inst.A)
				continue dispatch

			case ir.OpJumpIfFalse:
				if !value.ToBool(f.pop()) {
					pc = int(inst.A)
					continue dispatch
				}

			case ir.OpJumpIfTrue:
				if value.ToBool(f.pop()) {
					pc = int(inst.A)
					continue dispatch
				}

			case ir.OpJumpIfBinaryAt, ir.OpJumpIfNotBinaryAt:
				op, left, right, rightIdx := ir.DecodeJumpBinaryAt(inst.C)
				var a, b value.Value
				switch left {
				case ir.SrcLocal:
					a = f.locals[inst.B].Get()
				case ir.SrcConst:
					a = m.constValue(int(inst.B))
				case ir.SrcGlobal:
					a = m.getGlobal(m.globals[inst.B])
				case ir.SrcSpecial:
					a = m.loadSpecial(f, ir.Special(inst.B))
				default:
					a = f.captures[inst.B].Get()
				}
				switch right {
				case ir.SrcLocal:
					b = f.locals[rightIdx].Get()
				case ir.SrcConst:
					b = m.constValue(int(rightIdx))
				case ir.SrcGlobal:
					b = m.getGlobal(m.globals[rightIdx])
				case ir.SrcSpecial:
					b = m.loadSpecial(f, ir.Special(rightIdx))
				default:
					b = f.captures[rightIdx].Get()
				}

				var cond bool
				if x, ok := a.Number(); ok {
					if y, ok := b.Number(); ok {
						switch op {
						case ir.BinLt:
							cond = x < y
						case ir.BinLtEq:
							cond = x <= y
						case ir.BinGt:
							cond = x > y
						case ir.BinGtEq:
							cond = x >= y
						case ir.BinEq, ir.BinStrictEq:
							cond = x == y
						case ir.BinNotEq, ir.BinStrictNotEq:
							cond = x != y
						default:
							cond = value.ToBool(ops.Binary(op, a, b))
						}
						if inst.Op == ir.OpJumpIfBinaryAt {
							if cond {
								pc = int(inst.A)
							}
						} else {
							if !cond {
								pc = int(inst.A)
							}
						}
						continue dispatch
					}
				}
				cond = value.ToBool(ops.Binary(op, a, b))
				if inst.Op == ir.OpJumpIfBinaryAt {
					if cond {
						pc = int(inst.A)
					}
				} else {
					if !cond {
						pc = int(inst.A)
					}
				}
				continue dispatch

			case ir.OpTry:
				f.handlers = append(f.handlers, handler{target: int(inst.A), stackDepth: len(f.stack)})

			case ir.OpEndTry:
				if n := len(f.handlers); n > 0 {
					f.handlers = f.handlers[:n-1]
				}

			case ir.OpThrow:
				m.failAt(value.ToString(f.pop()), int(inst.Pos))

			case ir.OpReturn:
				if inst.A == 0 {
					return value.Undefined()
				}
				return f.pop()

			case ir.OpReturnAt:
				// 『Nで戻る』の形。値をスタックに積まずにそのまま戻す。
				switch ir.Src(inst.A) {
				case ir.SrcLocal:
					return f.locals[inst.B].Get()
				case ir.SrcConst:
					return m.constValue(int(inst.B))
				case ir.SrcGlobal:
					return m.getGlobal(m.globals[inst.B])
				case ir.SrcSpecial:
					return m.loadSpecial(f, ir.Special(inst.B))
				default:
					return f.captures[inst.B].Get()
				}

			case ir.OpBinaryReturn:
				b := f.pop()
				a := f.pop()
				return ops.Binary(ir.BinaryOp(inst.A), a, b)

			case ir.OpBinaryAtReturn:
				op, left, right := ir.DecodeBinaryAt(inst.A)
				var a, b value.Value
				switch left {
				case ir.SrcLocal:
					a = f.locals[inst.B].Get()
				case ir.SrcConst:
					a = m.constValue(int(inst.B))
				case ir.SrcGlobal:
					a = m.getGlobal(m.globals[inst.B])
				case ir.SrcSpecial:
					a = m.loadSpecial(f, ir.Special(inst.B))
				default:
					a = f.captures[inst.B].Get()
				}
				switch right {
				case ir.SrcLocal:
					b = f.locals[inst.C].Get()
				case ir.SrcConst:
					b = m.constValue(int(inst.C))
				case ir.SrcGlobal:
					b = m.getGlobal(m.globals[inst.C])
				case ir.SrcSpecial:
					b = m.loadSpecial(f, ir.Special(inst.C))
				default:
					b = f.captures[inst.C].Get()
				}
				return ops.Binary(op, a, b)

			default:
				m.failAt(fmt.Sprintf("未知の命令です: %s", inst.Op), int(inst.Pos))
			}
		}
		if limitReached {
			// 呼び出し先のフレームで既に延長済みなら、質問せずにその上限へ
			// 同期して再判定する。実行中の呼び出し元フレームは execute 冒頭の
			// 引き継ぎでは更新されないため、ここでも同期が要る (#449 レビュー)。
			if m.extendedMaxInstructions > maxInstructions {
				maxInstructions = m.extendedMaxInstructions
				continue dispatch
			}
			// pc は上限を超える最初の未実行命令を指している。継続する
			// 場合はこの命令をまだ課金・実行せず、上限だけを延長して
			// dispatch の先頭から同じ pc で再開する (#449)。
			if !m.options.LongtimeError && m.continueAfterInstructionLimit() {
				// 次の実行枠として、現在の上限を2倍にする。
				// 延長は VM にも記録し、呼び出し元フレームや再開後の実行でも
				// すぐ再び質問にならないようにする。上の同期を経ているため
				// maxInstructions は extended 以上であり、記録は単調に増える。
				maxInstructions = extendInstructionLimit(maxInstructions)
				m.extendedMaxInstructions = maxInstructions
				continue dispatch
			}
			// 停止する場合（質問できない環境を含む）は、従来と同じ
			// 順序・同じ位置で失敗させる。エラー監視で捕捉可能な
			// nakoPanic の経路も failAt により維持される。
			m.executed++
			m.failAt(instructionLimitMessage, int(code[pc].Pos))
		}
	}
	return value.Undefined()
}

// findBlockEnds records the exclusive end PC only at basic-block starts.
// Calls end a block so the caller is charged before the callee, and exception
// region changes end one so a limit error observes the same active handlers.
func findBlockEnds(code []ir.Inst) []int32 {
	ends := make([]int32, len(code))
	if len(code) == 0 {
		return ends
	}
	starts := make([]bool, len(code)+1)
	starts[0] = true
	starts[len(code)] = true
	for pc := range code {
		inst := &code[pc]
		switch inst.Op {
		case ir.OpJump, ir.OpJumpIfFalse, ir.OpJumpIfTrue,
			ir.OpJumpIfBinaryAt, ir.OpJumpIfNotBinaryAt, ir.OpTry:
			target := int(inst.A)
			if target >= 0 && target < len(code) {
				starts[target] = true
			}
		}
		switch inst.Op {
		case ir.OpCallStd, ir.OpCallUser, ir.OpCallValue,
			ir.OpJump, ir.OpJumpIfFalse, ir.OpJumpIfTrue,
			ir.OpJumpIfBinaryAt, ir.OpJumpIfNotBinaryAt,
			ir.OpTry, ir.OpEndTry, ir.OpThrow, ir.OpReturn,
			ir.OpReturnAt, ir.OpBinaryReturn, ir.OpBinaryAtReturn:
			starts[pc+1] = true
		}
	}
	start := 0
	for end := 1; end <= len(code); end++ {
		if !starts[end] {
			continue
		}
		ends[start] = int32(end)
		start = end
	}
	return ends
}

// constValue turns a constant pool entry into a runtime value.
func (m *VM) constValue(i int) value.Value {
	if i < 0 || i >= len(m.prog.Consts) {
		return value.Undefined()
	}
	k := m.prog.Consts[i]
	switch k.Kind {
	case ir.ConstNull:
		return value.Null()
	case ir.ConstBool:
		return value.Bool(k.Bool)
	case ir.ConstNumber:
		return value.Number(k.Num)
	case ir.ConstString:
		return value.String(k.Str)
	}
	return value.Undefined()
}

func (m *VM) constString(i int) string {
	if i < 0 || i >= len(m.prog.Consts) {
		return ""
	}
	return m.prog.Consts[i].Str
}

// setCell writes a variable cell. A constant getting here means the compiler
// let an assignment through, which is broken IR rather than a bad program.
func (m *VM) setCell(cell *value.Cell, v value.Value, pos int) {
	if cell == m.logCell {
		// 『表示ログ』への代入は、貯めた分を書き戻してから行い、その後バッファを空に戻す
		m.flushPrintLog()
		ok := cell.Set(v)
		m.syncPrintLog()
		if !ok {
			m.failAt("定数へ代入しようとしました。", pos)
		}
		return
	}
	if !cell.Set(v) {
		m.failAt("定数へ代入しようとしました。", pos)
	}
}

// initCell writes a constant cell for the first time.
func (m *VM) initCell(cell *value.Cell, v value.Value, pos int) {
	if cell == m.logCell {
		m.flushPrintLog()
		ok := cell.Init(v)
		m.syncPrintLog()
		if !ok {
			m.failAt("定数を二度初期化しようとしました。", pos)
		}
		return
	}
	if !cell.Init(v) {
		m.failAt("定数を二度初期化しようとしました。", pos)
	}
}

// loadSpecial reads a system value. Frame specials come from the running frame;
// the rest are shared by the program.
func (m *VM) loadSpecial(f *frame, id ir.Special) value.Value {
	if !id.Valid() {
		return value.Undefined()
	}
	if id.IsFrameSpecial() {
		return f.specials[id]
	}
	return m.specials[id]
}

func (m *VM) storeSpecial(f *frame, id ir.Special, v value.Value) {
	if !id.Valid() {
		return
	}
	if id.IsFrameSpecial() {
		f.specials[id] = v
		return
	}
	m.specials[id] = v
}

// loadGlobalByName reads a value the way a command names it, rather than by
// the slot the IR uses. A system value is found by name too, because that is
// how the commands refer to 『対象』 and 『抽出文字列』.
func (m *VM) loadGlobalByName(name string) value.Value {
	if id, ok := ir.SpecialByName(name); ok {
		if id.IsFrameSpecial() {
			if m.current != nil {
				return m.current.specials[id]
			}
			return m.specials[id]
		}
		return m.specials[id]
	}
	if i, ok := m.globalIndex[name]; ok {
		return m.getGlobal(m.globals[i])
	}
	if name == "母艦パス" && m.bokanPath != "" {
		return value.String(m.bokanPath)
	}
	if v, ok := m.registry.Const(name); ok {
		return v
	}
	return value.Undefined()
}

// storeGlobalByName writes a value a command names.
func (m *VM) storeGlobalByName(name string, v value.Value) {
	if id, ok := ir.SpecialByName(name); ok {
		if id.IsFrameSpecial() {
			if m.current != nil {
				m.current.specials[id] = v
				return
			}
			m.specials[id] = v
			return
		}
		m.specials[id] = v
		return
	}
	if i, ok := m.globalIndex[name]; ok {
		if name == logVarName {
			m.resolveLogCell()
			m.flushPrintLog()
			// システム命令による更新は、言語コードからの定数代入とは別の内部操作。
			m.globals[i].Value = v
			m.syncPrintLog()
			return
		}
		// システム命令による更新は、言語コードからの定数代入とは別の内部操作。
		m.globals[i].Value = v
	}
}

// makeClosure builds a function value, taking a reference to each cell the
// function closes over from the frame creating it.
//
// A capture can come from the creating frame's own locals or from its
// captures, which is how a function nested two deep reaches an outer variable.
//
// A function with nothing to capture gets a shared value, so two references to
// the same plain function compare equal.
func (m *VM) makeClosure(index int, f *frame) *value.Func {
	// FindFunc calls this with f == nil for a plain (uncaptured) function,
	// relying on makeClosureFrom never touching locals/captures in that case.
	if f == nil {
		return m.makeClosureFrom(index, nil, nil)
	}
	return m.makeClosureFrom(index, f.locals, f.captures)
}

// makeClosureFrom is makeClosure without a *frame, for the gogen backend
// (AGENTS.md §12), whose generated functions have no frame — just the same
// locals and captures slices callClosure already built for the call.
func (m *VM) makeClosureFrom(index int, locals, captures []*value.Cell) *value.Func {
	fn := &m.prog.Funcs[index]
	if len(fn.Captures) == 0 {
		if fv, ok := m.funcValues[index]; ok {
			return fv
		}
		fv := &value.Func{ID: index}
		m.funcValues[index] = fv
		return fv
	}
	captured := make([]*value.Cell, 0, len(fn.Captures))
	for _, cap := range fn.Captures {
		source := locals
		if cap.ParentIsCapture {
			source = captures
		}
		if cap.FromParent >= 0 && cap.FromParent < len(source) {
			captured = append(captured, source[cap.FromParent])
			continue
		}
		captured = append(captured, value.NewCell(true))
	}
	return &value.Func{ID: index, Captured: captured}
}

// callStd runs a standard library command.
func (m *VM) callStd(id int, args []value.Value, pos int) value.Value {
	m.currentPos = pos
	e := m.registry.Entry(id)
	if e == nil {
		m.failAt(fmt.Sprintf("命令が見つかりません: %d", id), pos)
	}
	if e.Fn == nil {
		m.failAt(fmt.Sprintf("命令『%s』はまだ実装されていません。", e.Name), pos)
	}
	v, err := e.Fn(m, args)
	if err != nil {
		m.failAt(err.Error(), pos)
	}
	return v
}

// --- 演算 ---

// --- 添字アクセス ---

// indexGet reads through a chain of indexes, so that 『A[1][2]』 is one
// instruction with two indexes.
func (m *VM) indexGet(container value.Value, indexes []value.Value, pos int) value.Value {
	cur := container
	for _, idx := range indexes {
		cur = m.indexGet1(cur, idx, pos)
	}
	return cur
}

// indexGet1 is one step of that chain. gogen calls it directly for 『A[I]』 so
// that the generated code does not have to build a one-element slice — which
// escapes into the call and costs an allocation per array read.
func (m *VM) indexGet1(container value.Value, index value.Value, pos int) value.Value {
	switch container.Kind() {
	case value.KindArray:
		arr, _ := container.Array()
		if idx, ok := value.AsArrayIndex(index); ok {
			return arr.Get(idx)
		}
		// 範囲オブジェクトの添字は末尾を含まないスライス (#2599)
		if start, end, ok := asRange(index); ok {
			return sliceArray(arr, start, end)
		}
		return arr.GetProp(value.ToString(index))
	case value.KindDict:
		d, _ := container.Dict()
		v, _ := d.Get(value.ToString(index))
		return v
	case value.KindString:
		s, _ := container.String()
		return m.stringIndex(s, index)
	}
	return value.Undefined()
}

// indexSet writes through a chain of indexes and returns the outermost
// container, which the caller stores back into the variable.
//
// A missing intermediate container is created, so 『A[0][1]=値』 works even when
// A held nothing.
func (m *VM) indexSet(container value.Value, indexes []value.Value, v value.Value, pos int) value.Value {
	if len(indexes) == 0 {
		return v
	}
	if len(indexes) == 1 {
		return m.indexSet1(container, indexes[0], v)
	}
	cur := m.ensureContainer(container, indexes[0])
	root := cur
	for i := 0; i < len(indexes)-1; i++ {
		next := m.indexGet(cur, indexes[i:i+1], pos)
		next = m.ensureContainer(next, indexes[i+1])
		m.storeOne(cur, indexes[i], next)
		cur = next
	}
	m.storeOne(cur, indexes[len(indexes)-1], v)
	return root
}

// indexSet1 is indexSet with a single index — the shape 『A[I]=値』 compiles
// to. gogen calls it directly, for the same reason as indexGet1.
func (m *VM) indexSet1(container value.Value, index value.Value, v value.Value) value.Value {
	root := m.ensureContainer(container, index)
	m.storeOne(root, index, v)
	return root
}

// ensureContainer returns v when it can already hold the index, and a fresh
// array or dictionary otherwise.
func (m *VM) ensureContainer(v value.Value, index value.Value) value.Value {
	switch v.Kind() {
	case value.KindArray, value.KindDict:
		return v
	}
	if index.Kind() == value.KindString {
		return value.DictValue(value.NewDict())
	}
	return value.ArrayValue(value.NewArray())
}

func (m *VM) storeOne(container value.Value, index value.Value, v value.Value) {
	switch container.Kind() {
	case value.KindArray:
		arr, _ := container.Array()
		if idx, ok := value.AsArrayIndex(index); ok {
			arr.Set(idx, v)
		} else {
			arr.SetProp(value.ToString(index), v)
		}
	case value.KindDict:
		d, _ := container.Dict()
		d.Set(value.ToString(index), v)
	}
}

// iterKeys は『反復』で走査するキー一覧を返す。配列ならインデックスおよび名前付きプロパティ、
// 辞書なら挿入順のキー一覧。
func (m *VM) iterKeys(v value.Value) value.Value {
	switch v.Kind() {
	case value.KindArray:
		arr, _ := v.Array()
		keys := make([]value.Value, 0, arr.Len())
		for i := 0; i < arr.Len(); i++ {
			keys = append(keys, value.Number(float64(i)))
		}
		if props := arr.Props(); props != nil {
			for _, k := range props.Keys() {
				keys = append(keys, value.String(k))
			}
		}
		return value.ArrayValue(value.NewArray(keys...))
	case value.KindDict:
		d, _ := v.Dict()
		names := d.Keys()
		keys := make([]value.Value, len(names))
		for i, k := range names {
			keys[i] = value.String(k)
		}
		return value.ArrayValue(value.NewArray(keys...))
	}
	return value.ArrayValue(value.NewArray())
}

// indexToInt converts an index to an array position. A non-numeric index
// becomes -1, which reads as undefined and refuses to store.
func indexToInt(v value.Value) int {
	n := value.ToNumber(v)
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return -1
	}
	return int(n)
}

// --- エラー ---

func (m *VM) fail(msg string, pos ir.SourcePos) {
	panic(nakoPanic{&errs.NakoError{
		Kind: errs.Runtime, File: m.fileName(pos.Source), Line: pos.Line, Msg: msg,
	}})
}

func (m *VM) failAt(msg string, posIndex int) {
	pos := ir.SourcePos{}
	if posIndex >= 0 && posIndex < len(m.prog.Positions) {
		pos = m.prog.Positions[posIndex]
	}
	m.fail(msg, pos)
}

func (m *VM) fileName(i int) string {
	if i >= 0 && i < len(m.prog.Sources) {
		return m.prog.Sources[i].Name
	}
	return ""
}

// --- stdlib.Context ---

func (m *VM) Print(s string) {
	if len(m.natives) > 0 {
		// gogen が生成したコードは大域セルを直接読むので、バッファを使わず
		// 従来どおりその場でセルへ書き戻す。
		if _, ok := m.globalIndex[logVarName]; ok {
			log := value.ToString(m.loadGlobalByName(logVarName))
			if log == "" {
				log = s
			} else {
				log += "\n" + s
			}
			m.storeGlobalByName(logVarName, value.String(log))
		}
		m.host.Print(s)
		return
	}
	if cell := m.resolveLogCell(); cell != nil {
		st := m.printLogState()
		if !st.dirty {
			st.buf.WriteString(value.ToString(cell.Get()))
			st.dirty = true
		}
		if st.buf.Len() > 0 {
			st.buf.WriteByte('\n')
		}
		st.buf.WriteString(s)
	}
	m.host.Print(s)
}

func (m *VM) Write(s string) { m.host.Write(s) }

func (m *VM) ReadLine() (string, error) { return m.host.ReadLine() }

// ShowDialog forwards an optional HTML dialog request to GUI hosts. Keeping
// this outside Host lets CUI and test hosts remain small and compatible.
//
// ダイアログの応答を待っている間、プログラムは止まっているがホストの
// 時計は進む。その差をイベントループへ伝えてタイマーを止めておかないと、
// ダイアログを閉じた直後に、待ち時間の分だけタイマーがまとめて発火する
// (#592)。経過時間はホストの時計で測る。固定時刻のホストでは時計が
// 進まないので、仮想時計もそのままになる。
func (m *VM) ShowDialog(kind, message string) (string, bool, bool, error) {
	h, ok := m.host.(interface {
		ShowDialog(kind, message string) (string, bool, bool, error)
	})
	if !ok {
		return "", false, false, nil
	}
	before := m.host.Now()
	answer, accepted, supported, err := h.ShowDialog(kind, message)
	if supported {
		if after := m.host.Now(); after.After(before) {
			m.loop.Pause(after.Sub(before))
		}
	}
	return answer, accepted, supported, err
}

// instructionLimitMessage は命令数上限のエラーの文言 (#449)。
const instructionLimitMessage = "実行した命令が多すぎます。終わらない繰り返しになっていませんか。"

// instructionLimitConfirmMessage は上限到達時に継続を尋ねる文面。
const instructionLimitConfirmMessage = instructionLimitMessage + "\n実行を継続しますか？ [OK]を押したら継続します。"

// extendInstructionLimit は命令数上限を2倍にした新しい値を返す。
// 2倍が uint64 の範囲を超える場合は、事実上の上限なしとして最大値へ
// 飽和させる (#453)。
func extendInstructionLimit(current uint64) uint64 {
	if current > ^uint64(0)/2 {
		return ^uint64(0)
	}
	return current * 2
}

// continueAfterInstructionLimit は、命令数の上限に達したときに実行を
// 継続するかどうかをユーザーへ尋ね、継続なら true を返す (#449)。
// ダイアログ対応ホスト（GUI版など）では確認ダイアログを使う。
// 標準入力での確認は、InstructionLimitPromptable を明示的に実装して
// true を返すホストだけに限る（オプトイン、#453）。実装していない
// ホストまで ReadLine に進むと、将来 ReadLine がブロックし得るホストで
// 上限到達時に止まってしまうためである。現行ホスト（Collector、wasmrt、
// doctest 等）は ReadLine が EOF を返すので、この制限で挙動は変わらない。
func (m *VM) continueAfterInstructionLimit() bool {
	_, accepted, supported, err := m.ShowDialog("confirm", instructionLimitConfirmMessage)
	if supported {
		return err == nil && accepted
	}
	p, ok := m.host.(interface{ InstructionLimitPromptable() bool })
	if !ok || !p.InstructionLimitPromptable() {
		return false
	}
	// プロンプトの出力先はホストに任せる（CUIHost は標準エラー出力へ出す）。
	prompt := instructionLimitMessage + "\n継続しますか？ (y/N): "
	if w, ok := m.host.(interface{ WriteConfirmPrompt(string) }); ok {
		w.WriteConfirmPrompt(prompt)
	} else {
		m.host.Write(prompt)
	}
	answer, err := m.host.ReadLine()
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes", "はい", "継続":
		return true
	default:
		return false
	}
}

// RequestGUI は画面処理を任意のGUIホストへ委譲する。
func (m *VM) RequestGUI(kind, message string) (string, error) {
	h, ok := m.host.(interface {
		RequestGUI(string, string) (string, error)
	})
	if !ok {
		return "", errors.New("この命令はgonako-guiのウィンドウモードで実行してください。")
	}
	return h.RequestGUI(kind, message)
}

func (m *VM) Args() []string { return m.host.Args() }

func (m *VM) ReadResource(name string) ([]byte, bool) { return m.host.ReadResource(name) }

// Exit ends the program. The host decides what that means: the CUI stops the
// process, the compat runner just stops the program.
func (m *VM) Exit(code int) {
	m.host.Exit(code)
	panic(exitPanic{code})
}

func (m *VM) SysVar(name string) value.Value { return m.loadGlobalByName(name) }

func (m *VM) SetSysVar(name string, v value.Value) { m.storeGlobalByName(name, v) }

// CallFunc runs a function value on behalf of a command, converting a nadesiko
// error into an ordinary error so the command can decide what to do.
func (m *VM) CallFunc(fn *value.Func, args []value.Value) (result value.Value, err error) {
	if fn == nil {
		return value.Undefined(), errors.New("関数が指定されていません。")
	}
	// 実行の外からの直接呼び出し（GUIの画面イベントなど）なら、自身が入口になる
	top := m.entry == 0
	if top {
		defer m.enter()()
		defer m.popInstructionBudget(m.pushInstructionBudget())
	}
	state := m.CallState()
	defer func() {
		if r := recover(); r != nil {
			// 途中の入れ子の呼び出しは後始末をせずに抜けているので戻す (→ callClosure)
			m.RestoreCallState(state)
			if _, ok := r.(exitPanic); ok {
				if top {
					result, err = value.Undefined(), nil // 入口で終了を受け止める
					return
				}
				panic(r) // 実行中の命令からの呼び出しは、終了を素通りさせる (#337)
			}
			if _, ok := r.(stopPanic); ok {
				// CallFunc の開始時には停止要求を消さない。実行中に立てられた
				// 要求を、入口が消してしまわないため。
				if top {
					result, err = value.Undefined(), ErrStopped
					return
				}
				panic(r) // 停止も終了と同じく素通りさせる (#590)
			}
			np, ok := r.(nakoPanic)
			if !ok {
				panic(r)
			}
			result, err = value.Undefined(), np.err
		}
	}()
	return m.callClosure(fn.ID, fn.Captured, args), nil
}

func (m *VM) FindFunc(name string) *value.Func {
	for i := range m.prog.Funcs {
		if i == m.prog.Main {
			// 主処理はユーザーが書いた関数ではない。名前が『main』なので
			// 『「main」を実行』が拾えてしまうが、拾って呼べばプログラム
			// 全体がもう一度頭から走るだけで、意味のある動きではない。
			// gogen の大域変数の昇格 (internal/gogen/types.go) は「主処理は
			// 一度しか動かない」ことを前提にしているので、ここで閉じておく。
			continue
		}
		fn := &m.prog.Funcs[i]
		if fn.Name == name || strings.HasSuffix(fn.Name, "__"+name) {
			if len(fn.Captures) != 0 {
				return nil
			}
			return m.makeClosure(i, nil)
		}
	}
	return nil
}

func (m *VM) FindValue(name string) value.Value {
	if got := m.loadGlobalByName(name); got.Kind() != value.KindUndefined {
		return got
	}
	for qualified, i := range m.globalIndex {
		if strings.HasSuffix(qualified, "__"+name) {
			return m.getGlobal(m.globals[i])
		}
	}
	return value.Undefined()
}

func (m *VM) GlobalFuncNames() []string {
	names := make([]string, 0, len(m.prog.Funcs)-1)
	for i := range m.prog.Funcs {
		if i == m.prog.Main {
			continue
		}
		name := m.prog.Funcs[i].Name
		if _, local, ok := strings.Cut(name, "__"); ok {
			name = "main__" + local
		}
		names = append(names, name)
	}
	return names
}

func (m *VM) CallCommand(name string, args []value.Value) (value.Value, error) {
	entry, ok := m.registry.Lookup(name)
	if !ok || entry.Fn == nil {
		return value.Undefined(), fmt.Errorf("命令『%s』が見つかりません。", name)
	}
	return entry.Fn(m, args)
}

// InvokeCommand はVMの外（gonako-guiのwnako3ブリッジなど）から命令を呼ぶ。
// 命令の中で起きたなでしこのエラーを、panicではなく通常のerrorとして返す。
func (m *VM) InvokeCommand(name string, args []value.Value) (result value.Value, err error) {
	// CallFunc と同様、実行の外からの呼び出しのときだけ入口として
	// 命令数の予算を持ち直す (#588)。
	if m.entry == 0 {
		defer m.popInstructionBudget(m.pushInstructionBudget())
	}
	defer m.enter()()
	state := m.CallState()
	defer func() {
		if r := recover(); r != nil {
			// 途中の入れ子の呼び出しは後始末をせずに抜けているので戻す (→ callClosure)
			m.RestoreCallState(state)
			if _, ok := r.(exitPanic); ok {
				result, err = value.Undefined(), nil // 終了は Host に記録済み (#337)
				return
			}
			if _, ok := r.(stopPanic); ok {
				result, err = value.Undefined(), ErrStopped
				return
			}
			np, ok := r.(nakoPanic)
			if !ok {
				result, err = value.Undefined(), fmt.Errorf("命令『%s』の実行中にエラーが発生しました: %v", name, r)
				return
			}
			result, err = value.Undefined(), np.err
		}
	}()
	return m.CallCommand(name, args)
}

func (m *VM) CommandState(name string) value.Value { return m.commandState[name] }

func (m *VM) SetCommandState(name string, v value.Value) { m.commandState[name] = v }

func (m *VM) CurrentSourcePos() (file string, line int) {
	if m.currentPos >= 0 && m.currentPos < len(m.prog.Positions) {
		p := m.prog.Positions[m.currentPos]
		return m.fileName(p.Source), p.Line + 1
	}
	return "", 0
}
