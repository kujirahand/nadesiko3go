// Package vm executes IR on a value stack (AGENTS.md §6).
package vm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/errs"
	"github.com/kujirahand/nadesiko3go/internal/event"
	"github.com/kujirahand/nadesiko3go/internal/host"
	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// Host is what the VM needs from its environment. The compat runner supplies
// an implementation that only collects output; the CUI supplies the real one.
type Host interface {
	// Print writes one line of program output.
	Print(s string)
	// Write writes program output without ending the line, which is what a
	// prompt needs.
	Write(s string)
	// ReadLine reads one line of input, for 『尋ねる』.
	ReadLine() (string, error)
	// Exit ends the program with a status.
	Exit(code int)
	// Args reports the arguments the program was started with.
	Args() []string
	// ReadResource reads a file packed into the executable, if there is one.
	ReadResource(name string) ([]byte, bool)
	// Now supplies the initial event-loop clock.
	Now() time.Time
}

// VM runs one program.
type VM struct {
	prog     *ir.Program
	registry *stdlib.Registry
	host     Host

	// globals holds the module variables, indexed by the slot the IR
	// addresses them with.
	globals []*value.Cell
	// specials holds the system values that belong to the program as a whole.
	// 『それ』 is not here: it belongs to the running frame.
	specials [ir.SpecialCount]value.Value
	// globalIndex finds a global by name, for the commands that reach one
	// through stdlib.Context and for reporting values back.
	globalIndex map[string]int
	// funcValues gives every function index a stable value identity, so that
	// two references to the same function compare equal.
	funcValues   map[int]*value.Func
	commandState map[string]value.Value

	// loop orders the timer callbacks and owns the virtual clock.
	loop *event.Loop
	// 外部イベント未使用時は基本ブロックごとのポーリングを省略する。
	hasExternal bool
	// callbacks maps a scheduled callback to the function and arguments it runs.
	callbacks    map[host.CallbackID]queuedCallback
	nextCallback host.CallbackID
	// timerCallbacks はタイマーIDからコールバックを引く対応表。
	// 線形探索せずに停止時の解放ができる。
	timerCallbacks map[host.TimerID]host.CallbackID

	// dynGlobals は動的実行（『ナデシコ続』）で新規作成された大域変数の共有先。
	dynGlobals map[string]*value.Cell
	// evalDepth は動的実行の入れ子深さ。
	evalDepth int
	// carrySore は動的実行の子VMの主処理へ『それ』を引き継ぐ一時置き場。
	carrySore *value.Value

	current            *frame
	pendingTimerTarget float64
	bokanPath          string
	currentPos         int

	// isLeaf flags functions that do not create closures or capture variables,
	// allowing their frames and cells to be reused.
	isLeaf []bool
	// usesArgs flags functions whose code reads 『引数』, directly or by name at
	// run time (JSオブジェクト取得, ハテナ関数実行). Only they pay for
	// building the array of passed arguments on each call.
	usesArgs []bool
	// hasTry flags functions that contain OpTry (エラー監視). Only they need
	// run() to go through protect()'s defer/recover; the others let a runtime
	// error pass straight to the caller, which is what protect() would do
	// anyway with no handler open.
	hasTry     []bool
	leafFrames []*frame
	// blockEnds gives each function's basic-block start the exclusive end PC.
	// The interpreter charges the whole block at once instead of checking the
	// instruction limit after every dispatch.
	blockEnds [][]int32

	// depth counts the nested calls, so that a broken program stops instead
	// of hanging.
	depth int
	// executed は、現在の入口（Run / タイマーのコールバック / 外部からの
	// CallFunc・InvokeCommand）で実行した命令数。入口ごとに数え直す (#588)。
	executed uint64
	// extendedMaxInstructions は、上限到達時にユーザーが継続を選んだことで
	// 延長された命令数の上限。フレームをまたいでも延長が効くように、execute の
	// ローカルな上限ではなく VM 側に保持する (#449)。executed と同じ入口単位で
	// 退避・復元する。
	extendedMaxInstructions uint64
	options                 Options

	// entry は実行の入口（Run / InvokeCommand / 外部からの CallFunc）の
	// 入れ子の数。0 のときに CallFunc が呼ばれたら、それは実行の外からの
	// 直接呼び出しである (#337)。
	entry int

	// natives holds a Go-compiled stand-in for Funcs[index], for the gogen
	// backend (AGENTS.md §12). callClosure calls it instead of interpreting
	// bytecode, but everything around the call — depth limit, capture
	// wiring, argument binding — stays exactly as it is for every other
	// function, so the two backends cannot drift apart on that part.
	// 添字は関数の番号。呼び出しのたびに引くので map ではなくスライスに
	// している (map の参照だけで gogen の再帰の6%を占めていた)。
	natives []NativeFunc

	// runeCache は文字列の添字アクセスで使った長い文字列のrune配列 (#2590)
	runeCache [runeCacheSize]runeCacheEntry

	// closeOnce と closeErr は Close（退役）の冪等化に使う。
	// stopRequested は別goroutineからの停止要求 (#590)。GUIの停止ボタンが立てる。
	// 基本ブロックの入口で確認し、立っていれば stopPanic で実行を抜ける。
	stopRequested atomic.Bool

	closeOnce sync.Once
	closeErr  error

	// logState は『表示ログ』への追記を貯めるバッファ。参照の直前にセルへ書き戻す。
	// 子VM（動的実行）と共有する。nil なら printLogState が作る。
	logState *printLogState
	// logCell は『表示ログ』のセルのキャッシュ。nil は未解決。
	logCell *value.Cell
}

// printLogState は『表示ログ』への追記を貯めるバッファ。子VM（動的実行）と
// 共有するためポインタで持つ。
type printLogState struct {
	buf   strings.Builder
	dirty bool // buf の内容がまだセルへ書き戻されていない
}

// NativeFunc is a function body the gogen backend compiled to Go, standing in
// for a bytecode Func. It receives the same locals, captures, and frame-local
// system values callClosure gives the interpreter. Sharing the specials array
// with the frame keeps generated LoadSpecial/StoreSpecial instructions and
// stdlib Context.SysVar/SetSysVar calls on the same storage.
type NativeFunc func(m *VM, locals, captures []*value.Cell, specials *[ir.SpecialCount]value.Value) value.Value

// SetNative registers fn as Funcs[index]'s implementation. Call it once per
// function before running the program; an index without one still runs its
// bytecode normally, so a program can mix generated and interpreted functions
// (or have none registered at all, which is the plain VM).
func (m *VM) SetNative(index int, fn NativeFunc) {
	if index < 0 {
		return
	}
	for len(m.natives) <= index {
		m.natives = append(m.natives, nil)
	}
	m.natives[index] = fn
}

// Options bounds what one run may do. Without them a runaway program would
// hang the whole compat run rather than failing one case.
type Options struct {
	// MaxFrames bounds how deep calls may nest.
	MaxFrames int
	// MaxInstructions は、継続確認までに実行できる命令数の上限。
	// 1回の入口（Run、タイマーのコールバック、外部からの呼び出し）ごとの
	// 予算で、入口ごとに数え直す (#588)。
	// 0なら命令数の上限を無効にする。
	MaxInstructions uint64
	// LongtimeError は、命令数の上限に達したときに継続確認をせず、
	// 従来どおり直ちにエラーにする（gonako の --longtime-error 用）。
	LongtimeError bool
	// MaxCallbacks bounds how many timer callbacks one RunUntil/RunUntilIdle
	// call may dispatch (1回のポンプあたり。呼び出しごとに数え直す, #588).
	MaxCallbacks int
	// DrainPendingCallbacks runs callbacks left in the event queue after main
	// returns. Normal programs enable it; DocTest disables it to match cnako's
	// synchronous documentation runner.
	DrainPendingCallbacks bool
	// RealSleep makes Wait pause for the real time using time.Sleep,
	// which is what interactive CUI programs need. Tests and compat runners
	// leave it false so that runs stay instant and deterministic.
	RealSleep bool
}

// DefaultOptions is generous enough for a program that means it, and small
// enough that a mistake fails quickly.
func DefaultOptions() Options {
	return Options{
		MaxFrames:             10000,
		MaxInstructions:       600_000_000,
		MaxCallbacks:          event.DefaultMaxCallbacks,
		DrainPendingCallbacks: true,
	}
}

// New prepares a VM for a program. The loop starts at a fixed instant so that
// two runs of the same program see the same clock.
func New(prog *ir.Program, registry *stdlib.Registry, h Host, options Options) *VM {
	loop := event.New(h.Now())
	loop.MaxCallbacks = options.MaxCallbacks

	constGlobals := map[int]bool{}
	for _, slot := range prog.ConstGlobals {
		constGlobals[slot] = true
	}
	globals := make([]*value.Cell, len(prog.Globals))
	index := make(map[string]int, len(prog.Globals))
	bokan := computeBokanPath(prog.Sources)
	for i, name := range prog.Globals {
		index[name] = i
		globals[i] = value.NewCell(!constGlobals[i])
		// システム定数を持つ名前は、その値から始める
		if v, ok := registry.Const(name); ok {
			globals[i].Value = v
		}
		if name == "名前空間" && len(prog.Sources) > 0 {
			globals[i].Value = value.String(filepath.Base(prog.Sources[0].Name))
		}
		if name == "母艦パス" {
			globals[i].Value = value.String(bokan)
		}
	}

	isLeaf := make([]bool, len(prog.Funcs))
	usesArgs := make([]bool, len(prog.Funcs))
	hasTry := make([]bool, len(prog.Funcs))
	blockEnds := make([][]int32, len(prog.Funcs))
	// 『引数』を名前で動的に取得する命令 (JSオブジェクト取得、ハテナ関数実行)。
	// 見つからない命令は -1 とし、どの A とも一致しないようにする。
	jsObjID, hatenaID := int32(-1), int32(-1)
	if e, ok := registry.Lookup("JSオブジェクト取得"); ok {
		jsObjID = int32(e.ID)
	}
	if e, ok := registry.Lookup("ハテナ関数実行"); ok {
		hatenaID = int32(e.ID)
	}
	for i := range prog.Funcs {
		fn := &prog.Funcs[i]
		blockEnds[i] = findBlockEnds(fn.Code)
		for _, inst := range fn.Code {
			if inst.Op == ir.OpTry {
				hasTry[i] = true
				break
			}
		}
		for _, inst := range fn.Code {
			if ir.ReadsSpecial(inst, ir.SpecialArgs) ||
				(inst.Op == ir.OpCallStd && (inst.A == jsObjID || inst.A == hatenaID)) {
				usesArgs[i] = true
				break
			}
		}
		if fn.NumCaptures > 0 {
			continue
		}
		hasMakeFunc := false
		for _, inst := range fn.Code {
			if inst.Op == ir.OpMakeFunc {
				hasMakeFunc = true
				break
			}
		}
		isLeaf[i] = !hasMakeFunc
	}

	m := &VM{
		prog:           prog,
		registry:       registry,
		host:           h,
		globals:        globals,
		globalIndex:    index,
		funcValues:     map[int]*value.Func{},
		logState:       &printLogState{},
		commandState:   map[string]value.Value{},
		loop:           loop,
		callbacks:      map[host.CallbackID]queuedCallback{},
		timerCallbacks: map[host.TimerID]host.CallbackID{},
		isLeaf:         isLeaf,
		usesArgs:       usesArgs,
		hasTry:         hasTry,
		blockEnds:      blockEnds,
		options:        options,
		bokanPath:      bokan,
		currentPos:     -1,
		dynGlobals:     map[string]*value.Cell{},
	}
	// システム値の初期値。『それ』は空文字列、残りはstdlibの定数に従う。
	for id := ir.Special(0); id < ir.SpecialCount; id++ {
		if v, ok := registry.Const(ir.SpecialNames[id]); ok {
			m.specials[id] = v
			continue
		}
		m.specials[id] = value.String("")
	}
	return m
}

// startTime is where the virtual clock begins. A fixed instant keeps a program
// that prints the time reproducible.
var startTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// Vars reads back the final value of the named variables. Names are looked up
// with the prefix first, then bare, so that both module variables and system
// variables can be inspected.
func (m *VM) Vars(prefix string, names []string) map[string]value.Value {
	if len(names) == 0 {
		return nil
	}
	out := make(map[string]value.Value, len(names))
	for _, name := range names {
		if i, ok := m.globalIndex[prefix+name]; ok {
			out[name] = m.getGlobal(m.globals[i])
			continue
		}
		if i, ok := m.globalIndex[name]; ok {
			out[name] = m.getGlobal(m.globals[i])
			continue
		}
		if id, ok := ir.SpecialByName(name); ok {
			// 実行中ならフレーム系システム値はアクティブフレームが持つ。
			// 実行後は callClosure が最終値を m.specials へ書き戻している。
			if id.IsFrameSpecial() && m.current != nil {
				out[name] = m.current.specials[id]
				continue
			}
			out[name] = m.specials[id]
			continue
		}
		out[name] = value.Undefined()
	}
	return out
}

// nakoPanic carries a nadesiko runtime error out of the interpreter loop.
type nakoPanic struct{ err *errs.NakoError }

// exitPanic は『終了』『強制終了』が投げる (#337)。
// nakoPanic とは別の型にすることで、エラー監視（protect や生成コードの
// Recover）や CallFunc の「nakoPanic だけを捕まえる」処理を素通りし、
// 実行の最上位（Run / InvokeCommand / 外部からの CallFunc）でだけ
// 正常終了として扱われる。終了コードの正本は Host が持つ。
type exitPanic struct{ code int }

// stopPanic は外部からの停止要求 (RequestStop) で実行を抜けるための panic (#590)。
// exitPanic と同じく nakoPanic ではないので『エラー監視』では捕まえられず、
// 実行の最上位（Run / CallFunc / InvokeCommand）でだけ ErrStopped になる。
type stopPanic struct{}

// ErrStopped は停止要求によって実行が終わったことを示す。
var ErrStopped = errors.New("実行を停止しました")

// RequestStop は実行中のプログラムへ停止を要求する。別goroutineから呼んでよい。
// 要求はこのVMの寿命の間有効で、Run を呼んでも消えない。新しい実行には
// 新しいVMを使うこと（VMは1回の Run にだけ使う、という docs/vm.md の前提どおり）。
func (m *VM) RequestStop() { m.stopRequested.Store(true) }

// StopRequested は停止要求が立っているかを返す。
func (m *VM) StopRequested() bool { return m.stopRequested.Load() }

// enter は実行の入口を1つ数え、数え戻す関数を返す。
// CallFunc が「実行中の命令からの呼び出し」か「実行の外からの直接呼び出し」かを
// 区別するために使う。
func (m *VM) enter() (leave func()) {
	m.entry++
	return func() { m.entry-- }
}

// instructionBudget は入口時点の命令数カウンタの退避値。
type instructionBudget struct {
	executed uint64
	extended uint64
}

// pushInstructionBudget は命令数カウンタを0に戻し、元の値を返す。
// popInstructionBudget で必ず元に戻すこと。
// 『秒待つ』の途中で発火したコールバックはメイン実行の内側で動くので、
// リセットではなく退避／復元にして、メインの累積を保つ (#588)。
func (m *VM) pushInstructionBudget() instructionBudget {
	saved := instructionBudget{executed: m.executed, extended: m.extendedMaxInstructions}
	m.executed = 0
	m.extendedMaxInstructions = 0
	return saved
}

func (m *VM) popInstructionBudget(saved instructionBudget) {
	m.executed = saved.executed
	m.extendedMaxInstructions = saved.extended
}

// Run executes the program's entry function.
func (m *VM) Run() (err error) {
	defer m.enter()()
	// 表示ログのバッファを、ホストが読む前にセルへ書き戻す
	defer m.flushPrintLog()
	// メインには新しい予算を与える（復元はしない。Run後に executed を読める）
	m.executed = 0
	m.extendedMaxInstructions = 0
	defer func() {
		m.loop.CloseExternal()
		m.hasExternal = false
	}()
	state := m.CallState()
	defer func() {
		if r := recover(); r != nil {
			// 途中の入れ子の呼び出しは後始末をせずに抜けているので戻す (→ callClosure)。
			// 最上位のフレーム自身の defer は深さを1つしか戻さないため、
			// ここで戻さないと入れ子の分だけ深さが残り、VMを使い回す
			// GUI実行で呼び出し深さの数えがずれ続ける。
			m.RestoreCallState(state)
			if _, ok := r.(exitPanic); ok {
				err = nil // 『終了』で止めたので、エラーではない
				return
			}
			if _, ok := r.(stopPanic); ok {
				err = ErrStopped
				return
			}
			np, ok := r.(nakoPanic)
			if !ok {
				panic(r)
			}
			err = np.err
		}
	}()
	m.call(m.prog.Main, nil)
	m.PollExternalEvents()
	// main が終わった後に残っている単発のコールバックを流す
	if !m.options.DrainPendingCallbacks {
		return nil
	}
	return m.runPendingCallbacks()
}

// Close はこのVM（実行環境）を退役させ、プラグインが所有するリソース
// （SQLite接続など）を解放する。二重に呼んでも安全。
//
// Run 自体は Close しない。GUIのように main 終了後もVMを保持して
// 画面イベント（コールバック）で命令を使い続ける実行形態があり、
// 有効なコールバックが残る実行を main の終了だけで破棄してはいけない
// （#363）。一回限りの実行入口と、GUIの再実行・終了時の退役経路が、
// 実行を手放す時点で Close を呼ぶ。
func (m *VM) Close() error {
	m.closeOnce.Do(func() {
		// 保留中のタイマーとコールバックを止め、保持している関数や
		// 引数を解放する。
		m.loop.CancelAll()
		m.callbacks = map[host.CallbackID]queuedCallback{}
		m.timerCallbacks = map[host.TimerID]host.CallbackID{}
		m.loop.CloseExternal()
		m.hasExternal = false
		if m.registry != nil {
			m.closeErr = m.registry.Close()
		}
	})
	return m.closeErr
}

// frame is one function activation.
//
// Locals and captures are separate index spaces, so that the verifier can
// check each on its own and a captured cell cannot be mistaken for a local.
// Both hold cells rather than plain values, because a nested function shares
// a cell with the frame that created it.
type frame struct {
	fn        *ir.Func
	blockEnds []int32
	locals    []*value.Cell
	captures  []*value.Cell
	stack     []value.Value
	// specials holds the system values that belong to this activation:
	// 『それ』, 『対象』, 『対象キー』, 『回数』, 『エラーメッセージ』.
	specials [ir.SpecialCount]value.Value
	// handlers stacks the error-monitored regions this frame has entered.
	handlers []handler
	// cells holds the backing storage for local cells when reused by leaf frames.
	cells []value.Cell
	// parent is the frame that called this one, and leaf says whether this
	// frame came from the leaf pool. RestoreCallState follows parent from a
	// frame a runtime error left behind, returning the pooled ones.
	parent *frame
	leaf   bool
}

// handler remembers where to resume when a region raises.
type handler struct {
	target     int // 飛び先
	stackDepth int // 例外時にスタックを戻す深さ
}

type queuedCallback struct {
	fn      *value.Func
	args    []value.Value
	isTimer bool
	timerID host.TimerID
	repeat  bool
}

func (f *frame) push(v value.Value) { f.stack = append(f.stack, v) }

func (f *frame) pop() value.Value {
	if len(f.stack) == 0 {
		return value.Undefined()
	}
	v := f.stack[len(f.stack)-1]
	f.stack = f.stack[:len(f.stack)-1]
	return v
}

// popN takes the top n values in the order they were pushed.
func (f *frame) popN(n int) []value.Value {
	if n <= 0 {
		return nil
	}
	if n > len(f.stack) {
		n = len(f.stack)
	}
	out := make([]value.Value, n)
	copy(out, f.stack[len(f.stack)-n:])
	f.stack = f.stack[:len(f.stack)-n]
	return out
}

// borrowN is popN without the copy: the result points into this frame's own
// stack, which stays untouched while a call runs (the callee gets its own
// frame). Only for arguments to a なでしこ function — callClosure copies each
// one into a cell straight away and keeps nothing.
//
// A stdlib command must keep using popN: an Impl may hold on to the slice it
// is given (『配列作成』 hands it to value.NewArray, which does not copy), and
// the next thing pushed onto this stack would then change a value it kept.
func (f *frame) borrowN(n int) []value.Value {
	if n <= 0 {
		return nil
	}
	if n > len(f.stack) {
		n = len(f.stack)
	}
	at := len(f.stack) - n
	out := f.stack[at:len(f.stack):len(f.stack)]
	f.stack = f.stack[:at]
	return out
}

// call runs a named function with no captured variables.
func (m *VM) call(index int, args []value.Value) value.Value {
	return m.callClosure(index, nil, args)
}

const defaultFrameVarCap = 8
const defaultFrameStackCap = 8

func (m *VM) allocLeafFrame(fn *ir.Func, blockEnds []int32, specials *[ir.SpecialCount]value.Value, stackNeed int) *frame {
	var f *frame
	n := len(m.leafFrames)
	if n > 0 {
		f = m.leafFrames[n-1]
		m.leafFrames = m.leafFrames[:n-1]
		f.fn = fn
		f.blockEnds = blockEnds
		f.specials = *specials

		if cap(f.stack) < stackNeed {
			sz := stackNeed
			if sz < defaultFrameStackCap {
				sz = defaultFrameStackCap
			}
			f.stack = make([]value.Value, 0, sz)
		} else {
			f.stack = f.stack[:0]
		}

		if cap(f.cells) < fn.NumVars {
			sz := fn.NumVars
			if sz < defaultFrameVarCap {
				sz = defaultFrameVarCap
			}
			f.cells = make([]value.Cell, sz)
			f.locals = make([]*value.Cell, sz)
		}
		f.cells = f.cells[:fn.NumVars]
		f.locals = f.locals[:fn.NumVars]
	} else {
		var stack []value.Value
		if stackNeed > 0 {
			stackCap := stackNeed
			if stackCap < defaultFrameStackCap {
				stackCap = defaultFrameStackCap
			}
			stack = make([]value.Value, 0, stackCap)
		}
		varCap := fn.NumVars
		if varCap < defaultFrameVarCap {
			varCap = defaultFrameVarCap
		}
		f = &frame{
			fn:        fn,
			blockEnds: blockEnds,
			specials:  *specials,
			stack:     stack,
			cells:     make([]value.Cell, varCap),
			locals:    make([]*value.Cell, varCap),
		}
		f.cells = f.cells[:fn.NumVars]
		f.locals = f.locals[:fn.NumVars]
	}

	for i := 0; i < fn.NumVars; i++ {
		f.cells[i].Value = value.Undefined()
		f.cells[i].Mutable = true
		f.cells[i].Initialized = false
		f.locals[i] = &f.cells[i]
	}
	for _, slot := range fn.ConstVars {
		if slot >= 0 && slot < fn.NumVars {
			f.cells[slot].Mutable = false
		}
	}

	f.handlers = f.handlers[:0]
	return f
}

func (m *VM) freeLeafFrame(f *frame) {
	// pop/borrowN shorten the slice without clearing the removed slots. Clear
	// the whole backing array so returned values and intermediate objects do not
	// stay reachable for as long as the frame remains in the pool. A frame that
	// only ever ran gogen native functions has no backing array at all
	// (callClosure asks for no operand stack), so this costs it nothing.
	//
	// 消すのは、この関数が使いうる深さ (MaxStack) までで足りる。それより先の
	// スロットは、前に使った関数が返すときに消してあるか、確保したときの
	// ゼロのままだからである。容量いっぱい (最低8) を毎回消すと、浅い関数の
	// 再帰ではこの消去が目立つ (Fibonacci で実行時間の1割強)。
	used := cap(f.stack) // 関数が分からなければ全部消す
	if f.fn != nil {
		used = max(len(f.stack), f.fn.MaxStack)
	}
	if used > cap(f.stack) {
		used = cap(f.stack)
	}
	clear(f.stack[:used])
	f.stack = f.stack[:0]
	for i := range f.cells {
		f.cells[i].Value = value.Undefined()
	}
	// Frame-local system values can also hold arrays, dictionaries, and
	// functions. None of them belong to an idle pooled frame.
	clear(f.specials[:])
	f.parent = nil
	m.leafFrames = append(m.leafFrames, f)
}

// callClosure runs one function and returns its value. captured holds the
// cells the closure shares with the frame that created it.
//
// Leaf functions (NumCaptures == 0 && no OpMakeFunc) reuse their frames,
// stacks, locals, and cells from a pool, achieving zero allocations on recursive
// and repeated calls.
func (m *VM) callClosure(index int, captured []*value.Cell, args []value.Value) value.Value {
	if index < 0 || index >= len(m.prog.Funcs) {
		m.fail(fmt.Sprintf("関数の呼び出し先がありません: %d", index), ir.SourcePos{})
	}
	m.depth++
	if m.options.MaxFrames > 0 && m.depth > m.options.MaxFrames {
		m.depth--
		m.fail("関数の呼び出しが深すぎます。再帰が止まらなくなっていませんか。", ir.SourcePos{})
	}

	fn := &m.prog.Funcs[index]
	// A callee starts with the caller's dynamic system values, but owns a
	// copy so changes made by the callee cannot leak back into the caller.
	// The array is 7 values wide, so it is passed by pointer and copied
	// exactly once, into the new frame.
	specials := &m.specials
	if m.current != nil {
		specials = &m.current.specials
	}

	// A gogen native function holds its operands in Go variables, so its
	// frame needs no operand stack — neither allocated nor, on the way back
	// to the pool, cleared.
	var native NativeFunc
	if index < len(m.natives) {
		native = m.natives[index]
	}
	isNative := native != nil
	stackNeed := fn.MaxStack
	if isNative {
		stackNeed = 0
	}

	isLeaf := index < len(m.isLeaf) && m.isLeaf[index]
	var f *frame
	if isLeaf {
		f = m.allocLeafFrame(fn, m.blockEnds[index], specials, stackNeed)
	} else {
		f = &frame{
			fn:        fn,
			blockEnds: m.blockEnds[index],
			specials:  *specials,
		}
		// 深さは命令列から分かっている。伸ばしながら積み直さない。
		if stackNeed > 0 {
			f.stack = make([]value.Value, 0, stackNeed)
		}
		f.locals = make([]*value.Cell, fn.NumVars)
		if fn.NumVars > 0 {
			cells := make([]value.Cell, fn.NumVars)
			for i := range cells {
				cells[i].Value = value.Undefined()
				cells[i].Mutable = true
				f.locals[i] = &cells[i]
			}
			for _, slot := range fn.ConstVars {
				if slot >= 0 && slot < len(cells) {
					cells[slot].Mutable = false
				}
			}
		}
		if fn.NumCaptures > 0 {
			f.captures = make([]*value.Cell, fn.NumCaptures)
			for i := range f.captures {
				if i < len(captured) && captured[i] != nil {
					f.captures[i] = captured[i]
					continue
				}
				f.captures[i] = value.NewCell(true)
			}
		}
	}

	prev := m.current
	f.parent = prev
	f.leaf = isLeaf
	if m.carrySore != nil && prev == nil && index == m.prog.Main {
		f.specials[ir.SpecialSore] = *m.carrySore
		m.carrySore = nil
	} else {
		f.specials[ir.SpecialSore] = value.String("")
	}
	// 『引数』は宣言の個数に関わらず、渡された実引数すべての複写を入れる。
	// 呼び出し元の『引数』を引き継がないよう、使わない関数でも消しておく。
	// 配列の生成は『引数』を読む関数 (動的取得を含む) だけが負担する。
	if index < len(m.usesArgs) && m.usesArgs[index] {
		f.specials[ir.SpecialArgs] = value.ArrayValue(value.NewArray(args...))
	} else {
		f.specials[ir.SpecialArgs] = value.Undefined()
	}
	if m.pendingTimerTarget != 0 {
		f.specials[ir.SpecialTarget] = value.Number(m.pendingTimerTarget)
		m.pendingTimerTarget = 0
	}
	m.current = f
	// 後始末 (フレームの返却・深さ・現在フレームの復元) は、入れ子の呼び出し
	// では defer を使わず戻る直前に行う。呼び出し1回ごとの defer の費用が
	// 再帰で効くため。実行時エラーで途中を抜けた場合は、エラーを受け止めた
	// 側 (protect・CallFunc・InvokeCommand・gogen の exec) が、自分の入口で
	// 取った CallState へ戻す。抜けたフレームはプールへ返らないが、GC が回収する。
	// 最上位の呼び出しだけは、システム値の書き戻しがあるので defer で行う。
	if prev != nil {
		for i, p := range fn.Params {
			if i >= len(args) {
				break
			}
			if p.Slot >= 0 && p.Slot < len(f.locals) {
				f.locals[p.Slot].Value = args[i]
				f.locals[p.Slot].Initialized = true
			}
		}
		var ret value.Value
		if isNative {
			ret = native(m, f.locals, f.captures, &f.specials)
		} else {
			ret = m.run(f, index >= len(m.hasTry) || m.hasTry[index])
		}
		if isLeaf {
			m.freeLeafFrame(f)
		}
		m.depth--
		m.current = prev
		return ret
	}
	defer func() {
		// 最上位の呼び出しが終わったら、フレーム系システム値の最終値を
		// VM 側へ書き戻す。Vars が実行後の『それ』などを読めるようにする。
		// フレーム系以外（『抽出文字列』など）は実行中に m.specials へ
		// 直接書かれているので、フレーム作製時の古い複写で上書きしない。
		// freeLeafFrame が specials を消すので、その前に取り出す。
		if prev == nil {
			for id := ir.Special(0); id < ir.SpecialCount; id++ {
				if id.IsFrameSpecial() {
					m.specials[id] = f.specials[id]
				}
			}
		}
		if isLeaf {
			m.freeLeafFrame(f)
		}
		m.depth--
		m.current = prev
	}()

	// 引数はスタックではなくスロットへ直接入れる。関数本体は空のスタックで
	// 始まるので、検証器が入口の深さを0と決められる。
	for i, p := range fn.Params {
		if i >= len(args) {
			break
		}
		if p.Slot >= 0 && p.Slot < len(f.locals) {
			f.locals[p.Slot].Value = args[i]
			f.locals[p.Slot].Initialized = true
		}
	}

	var ret value.Value
	if isNative {
		ret = native(m, f.locals, f.captures, &f.specials)
	} else {
		ret = m.run(f, index >= len(m.hasTry) || m.hasTry[index])
	}
	return ret
}

func computeBokanPath(sources []ir.SourceFile) string {
	if len(sources) > 0 && sources[0].Name != "" && sources[0].Name != "main.nako3" && sources[0].Name != "gui.nako3" && sources[0].Name != "-" {
		dir := filepath.Dir(sources[0].Name)
		if abs, err := filepath.Abs(dir); err == nil {
			return abs
		}
		return dir
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return ""
}
