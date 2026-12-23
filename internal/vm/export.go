package vm

// The gogen backend generates Go source whose functions replace bytecode
// (AGENTS.md §12): SetNative (vm.go) tells callClosure to run one instead of
// interpreting Funcs[index].Code. Everything that same source needs to call —
// operators, indexing, stdlib dispatch, the error-monitor recover — has to
// come from here rather than being reimplemented, or the two backends could
// silently drift apart. Every method below is a thin pass-through to the
// unexported one the interpreter already uses, so there is exactly one
// implementation of each piece of behaviour.
//
// Generated code does not import this package directly — it goes through
// pkg/runtime, which is outside internal/ and so can be imported from a
// generated program built as its own module.

import (
	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/ops"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// ConstValue is OpLoadConst's value.
func (m *VM) ConstValue(i int) value.Value { return m.constValue(i) }

// Binary is OpBinary.
func (m *VM) Binary(op ir.BinaryOp, a, b value.Value) value.Value { return ops.Binary(op, a, b) }

// Unary is OpUnary.
func (m *VM) Unary(op ir.UnaryOp, v value.Value) value.Value { return ops.Unary(op, v) }

// IndexGet is OpIndexGet.
func (m *VM) IndexGet(container value.Value, indexes []value.Value, pos int) value.Value {
	return m.indexGet(container, indexes, pos)
}

// IndexSet is OpIndexSet.
func (m *VM) IndexSet(container value.Value, indexes []value.Value, v value.Value, pos int) value.Value {
	return m.indexSet(container, indexes, v, pos)
}

// IndexGet1 is OpIndexGet / OpIndexGetAt with exactly one index, which is
// what 『A[I]』 compiles to. Passing the index on its own keeps generated code
// from allocating a one-element slice on every array read.
func (m *VM) IndexGet1(container, index value.Value, pos int) value.Value {
	return m.indexGet1(container, index, pos)
}

// IndexSet1 is OpIndexSet with exactly one index — 『A[I]=値』.
func (m *VM) IndexSet1(container, index, v value.Value, pos int) value.Value {
	return m.indexSet1(container, index, v)
}

// IterKeys is OpIterKeys.
func (m *VM) IterKeys(v value.Value) value.Value { return m.iterKeys(v) }

// LenOf is OpLen.
func (m *VM) LenOf(v value.Value) value.Value {
	arr, ok := v.Array()
	if !ok {
		return value.Number(0)
	}
	return value.Number(float64(arr.Len()))
}

// MakeArray is OpMakeArray.
func (m *VM) MakeArray(items []value.Value) value.Value {
	return value.ArrayValue(value.NewArray(items...))
}

// EnsureArray は配列をそのまま返し、それ以外の値を一要素配列に包む。
func (m *VM) EnsureArray(v value.Value) value.Value {
	if _, ok := v.Array(); ok {
		return v
	}
	return value.ArrayValue(value.NewArray(v))
}

// MakeDict is OpMakeDict. items alternates key, value, key, value…
func (m *VM) MakeDict(items []value.Value) value.Value {
	d := value.NewDict()
	for i := 0; i+1 < len(items); i += 2 {
		d.Set(value.ToString(items[i]), items[i+1])
	}
	return value.DictValue(d)
}

// MakeClosure is OpMakeFunc, for a generated function that has locals and
// captures but no *frame to read them from.
func (m *VM) MakeClosure(index int, locals, captures []*value.Cell) *value.Func {
	return m.makeClosureFrom(index, locals, captures)
}

// CallStd is OpCallStd.
func (m *VM) CallStd(id int, args []value.Value, pos int) value.Value {
	return m.callStd(id, args, pos)
}

// CallUser is OpCallUser: a plain call, no captured cells.
func (m *VM) CallUser(index int, args []value.Value) value.Value { return m.call(index, args) }

// CallDynamic is OpCallValue: the callee is a value that must hold a function.
func (m *VM) CallDynamic(callee value.Value, args []value.Value, pos int) value.Value {
	fnRef, ok := callee.Func()
	if !ok {
		m.failAt("関数ではない値を呼び出そうとしました。", pos)
	}
	return m.callClosure(fnRef.ID, fnRef.Captured, args)
}

// SpecialValue reads a system value.
func (m *VM) SpecialValue(id ir.Special) value.Value {
	if !id.Valid() {
		return value.Undefined()
	}
	if id.IsFrameSpecial() && m.current != nil {
		return m.current.specials[id]
	}
	return m.specials[id]
}

// SetSpecialValue writes a system value.
func (m *VM) SetSpecialValue(id ir.Special, v value.Value) {
	if !id.Valid() {
		return
	}
	if id.IsFrameSpecial() && m.current != nil {
		m.current.specials[id] = v
		return
	}
	m.specials[id] = v
}

// GlobalCell gives direct access to a module variable's cell, so generated
// code can Get/Set/Init it exactly as a local or captured cell.
func (m *VM) GlobalCell(i int) *value.Cell { return m.globals[i] }

// Globals hands over the whole slice, which a generated function binds once
// on entry so that reading a module variable is a slice index rather than a
// method call per access.
func (m *VM) Globals() []*value.Cell { return m.globals }

// StoreCell is OpStoreLocal / OpStoreCapture / OpStoreGlobal: write a cell,
// failing the way an assignment to a constant does.
func (m *VM) StoreCell(cell *value.Cell, v value.Value, pos int) {
	m.setCell(cell, v, pos)
}

// InitCell is OpInitLocal / OpInitGlobal: write a constant cell the one time
// it is allowed to be written.
func (m *VM) InitCell(cell *value.Cell, v value.Value, pos int) {
	m.initCell(cell, v, pos)
}

// Fail raises a runtime error the way any instruction does, unwinding to the
// nearest エラー監視 in this call or, with none open, out of the program.
func (m *VM) Fail(msg string, pos int) { m.failAt(msg, pos) }

// Recover tells whether a recovered panic is a nadesiko runtime error (an
// エラー監視 candidate) and, if so, its message. Anything else must be
// re-panicked — it is a real bug, not a language-level error.
//
// 『終了』の exitPanic は nakoPanic ではないので false を返し、呼び出し側で
// 再 panic されてエラー監視を通過する (#337)。
//
// A generated function cannot type-assert this itself: nakoPanic is
// unexported, on purpose, so that only vm code can manufacture one.
// CallState is where the call stack stood at some point: the running frame and
// the call depth. Nested calls restore them on return without a defer
// (→ callClosure), so whatever catches a runtime error in the middle of nested
// calls takes one on entry and puts it back with RestoreCallState.
type CallState struct {
	current *frame
	depth   int
}

// CallState reports the current call stack position.
func (m *VM) CallState() CallState { return CallState{current: m.current, depth: m.depth} }

// RestoreCallState puts the call stack back where CallState found it. The
// frames a runtime error unwound past never reached their own clean-up, so
// the pooled ones among them are returned here.
func (m *VM) RestoreCallState(s CallState) {
	for f := m.current; f != nil && f != s.current; {
		parent := f.parent
		if f.leaf {
			m.freeLeafFrame(f)
		}
		f = parent
	}
	m.current = s.current
	m.depth = s.depth
}

// EnterDirectCall は gogen の数値直接呼び出し (numN) が callClosure の
// 深さ制限を引き継ぐための入口。false のときは深さ制限超過で、呼び出し側は
// callClosure と同じ文面で Fail する。
func (m *VM) EnterDirectCall() bool {
	m.depth++
	if m.options.MaxFrames > 0 && m.depth > m.options.MaxFrames {
		m.depth--
		return false
	}
	return true
}

// ExitDirectCall は EnterDirectCall と対になる出口。
func (m *VM) ExitDirectCall() { m.depth-- }

func (m *VM) Recover(r any) (msg string, isNako bool) {
	np, ok := r.(nakoPanic)
	if !ok {
		return "", false
	}
	return np.err.Msg, true
}
