package vm

// 『ナデシコ』『ナデシコ続』の動的実行 (#564)。
// 文字列のコードを別のVM（子VM）でコンパイル・実行する。イベントループや
// コールバック表は親と共有し、大域変数は同名のセルを共有する。

import (
	"errors"

	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

const logVarName = "表示ログ"

// ensureLogCell は『表示ログ』の大域セルを必ず持たせる。Print は
// 大域に『表示ログ』がある時だけログへ追記するので、動的実行の戻り値を
// 集めるために、参照していないプログラムにも用意する。
func (m *VM) ensureLogCell() *value.Cell {
	if i, ok := m.globalIndex[logVarName]; ok {
		m.logCell = m.globals[i]
		return m.globals[i]
	}
	cell := value.NewCell(true)
	cell.Value = value.String("")
	m.globals = append(m.globals, cell)
	m.globalIndex[logVarName] = len(m.globals) - 1
	m.logCell = cell
	return cell
}

// printLogState は表示ログのバッファを返す。無ければその場で作る。
func (m *VM) printLogState() *printLogState {
	if m.logState == nil {
		m.logState = &printLogState{}
	}
	return m.logState
}

// resolveLogCell は『表示ログ』のセルを返す。無ければ nil。
// 見つけたセルは m.logCell にキャッシュする。VM作り直しなどで
// globalIndex のセルと食い違っていたら解決し直す。
func (m *VM) resolveLogCell() *value.Cell {
	i, ok := m.globalIndex[logVarName]
	if !ok {
		return nil
	}
	m.logCell = m.globals[i]
	return m.logCell
}

// flushPrintLog はバッファに貯めた表示ログをセルへ書き戻す。
func (m *VM) flushPrintLog() {
	if m.logCell == nil || m.logState == nil || !m.logState.dirty {
		return
	}
	v := value.String(m.logState.buf.String())
	if !m.logCell.Set(v) {
		// storeGlobalByName と同じ、システム命令による内部更新
		m.logCell.Value = v
	}
	m.logState.buf.Reset()
	m.logState.dirty = false
}

// syncPrintLog はセル側の変更（代入・クリア）にバッファを追随させる。
// セルへ書き込まれた後はセルの内容が正で、バッファは空に戻す。
func (m *VM) syncPrintLog() {
	if m.logState == nil {
		return
	}
	m.logState.buf.Reset()
	m.logState.dirty = false
}

// getGlobal は大域セルを読む。『表示ログ』なら先にバッファを書き戻す。
func (m *VM) getGlobal(cell *value.Cell) value.Value {
	if cell == m.logCell {
		m.flushPrintLog()
	}
	return cell.Get()
}

// RunDynamic はコードを実行し、実行中の表示ログを返す。keepEnv が偽なら
// 外側の変数への代入は実行後に元へ戻す（『ナデシコ』）。真なら環境を共有し、
// 代入も新規変数も保つ（『ナデシコ続』）。
func (m *VM) RunDynamic(code string, keepEnv bool) (string, error) {
	if m.evalDepth >= 100 {
		return "", errors.New("『ナデシコ』の入れ子実行が深すぎます。")
	}
	file, _ := m.CurrentSourcePos()
	if file == "" {
		file = "main.nako3"
	}
	prog, err := CompileWithRegistry(code, file, m.registry)
	if err != nil {
		return "", err
	}
	// 主処理の先頭には『それ』を空文字列へ初期化する命令対が置かれる
	// (compiler.go)。動的実行では呼び出し側の『それ』を引き継ぐため、
	// この初期化だけを取り除く。値の引き継ぎ自体は carrySore が担う。
	if main := &prog.Funcs[prog.Main]; len(main.Code) >= 2 &&
		main.Code[0].Op == ir.OpLoadConst && main.Code[1].Op == ir.OpStoreSpecial &&
		ir.Special(main.Code[1].A) == ir.SpecialSore {
		main.Code[0].Op = ir.OpNop
		main.Code[1].Op = ir.OpNop
	}

	logCell := m.ensureLogCell()
	if m.dynGlobals == nil {
		m.dynGlobals = map[string]*value.Cell{}
	}

	child := New(prog, m.registry, m.host, m.options)
	child.loop = m.loop
	child.callbacks = m.callbacks
	child.timerCallbacks = m.timerCallbacks
	child.nextCallback = m.nextCallback
	child.commandState = m.commandState
	child.evalDepth = m.evalDepth + 1
	child.dynGlobals = m.dynGlobals
	// 表示ログのバッファは親子で共有する
	child.logState = m.printLogState()
	child.logCell = logCell

	// 大域変数の共有
	snapshot := map[*value.Cell]value.Value{}
	for i, name := range prog.Globals {
		if idx, ok := m.globalIndex[name]; ok {
			cell := m.globals[idx]
			child.globals[i] = cell
			if !keepEnv && name != logVarName {
				snapshot[cell] = cell.Get()
			}
			continue
		}
		if cell, ok := m.dynGlobals[name]; ok {
			child.globals[i] = cell
			if !keepEnv && name != logVarName {
				snapshot[cell] = cell.Get()
			}
			continue
		}
		if keepEnv {
			m.dynGlobals[name] = child.globals[i]
		}
	}
	// 子が『表示ログ』を参照していなくても、表示がログへ溜まるようにする
	if _, ok := child.globalIndex[logVarName]; !ok {
		child.globals = append(child.globals, logCell)
		child.globalIndex[logVarName] = len(child.globals) - 1
	}

	// システム値の引き継ぎ
	child.specials = m.specials
	if m.current != nil {
		for id := ir.Special(0); id < ir.SpecialCount; id++ {
			if id.IsFrameSpecial() {
				child.specials[id] = m.current.specials[id]
			}
		}
	}
	sore := child.specials[ir.SpecialSore]
	child.carrySore = &sore

	// 表示ログを退避して空にする
	savedLog := value.ToString(m.SysVar(logVarName))
	m.SetSysVar(logVarName, value.String(""))

	runErr := child.runDynamicMain()

	outLog := value.ToString(m.SysVar(logVarName))
	m.SetSysVar(logVarName, value.String(savedLog+outLog))

	// 同期戻し
	m.nextCallback = child.nextCallback
	for id := ir.Special(0); id < ir.SpecialCount; id++ {
		if !id.IsFrameSpecial() {
			m.specials[id] = child.specials[id]
		}
	}
	if !keepEnv {
		for cell, v := range snapshot {
			cell.Value = v
		}
	}
	if runErr != nil {
		return "", runErr
	}
	return outLog, nil
}

// runDynamicMain は Run と同じ panic 回復で子VMの主処理を実行する。
// Run は共有しているイベントループを閉じてしまうので使わない。
func (m *VM) runDynamicMain() (err error) {
	defer m.enter()()
	defer m.flushPrintLog()
	state := m.CallState()
	defer func() {
		if r := recover(); r != nil {
			// 途中の入れ子の呼び出しは後始末をせずに抜けているので戻す (→ callClosure)
			m.RestoreCallState(state)
			if _, ok := r.(exitPanic); ok {
				err = nil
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
	if !m.options.DrainPendingCallbacks {
		return nil
	}
	return m.runPendingCallbacks()
}
