// このファイルには、VM の stdlib.Context 実装（命令やホストから呼ばれる API）を置く。

package vm

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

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

// WriteLine は『表示ログ』に残さずに1行を出力する。ホストが WriteLine を
// 持たなければ、従来どおり改行を付けて Write へ渡す (#224, #666)。
func (m *VM) WriteLine(s string) {
	if h, ok := m.host.(interface{ WriteLine(s string) }); ok {
		h.WriteLine(s)
		return
	}
	m.host.Write(s + "\n")
}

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
	// 停止要求は入口でも消さない。実行中に立てられた要求を失わないため。
	defer m.recoverCall(m.CallState(), !top, nil, &result, &err)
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
	defer m.recoverCall(m.CallState(), false, &name, &result, &err)
	return m.CallCommand(name, args)
}

// recoverCall は呼び出しの途中で抜けたフレームを復元し、各入口の規則に従って
// panic を戻り値に変換する。recover を直接呼ぶため、この関数自身を defer する。
// propagateControl は名前付き命令から呼ばれた CallFunc のように実行中のときだけ
// true にし、終了・停止を上位の入口へ素通りさせる (#337/#590)。
// commandName が nil の CallFunc では未知の panic も再送出し、InvokeCommand
// では従来どおり命令名付きの error として返す。
func (m *VM) recoverCall(state CallState, propagateControl bool, commandName *string, result *value.Value, err *error) {
	r := recover()
	if r == nil {
		return
	}
	// 途中の入れ子の呼び出しは後始末をせずに抜けているので戻す (→ callClosure)。
	m.RestoreCallState(state)
	var callErr error
	switch p := r.(type) {
	case exitPanic:
		if propagateControl {
			panic(r)
		}
		// 終了は Host に記録済み。
	case stopPanic:
		if propagateControl {
			panic(r)
		}
		callErr = ErrStopped
	case nakoPanic:
		callErr = p.err
	default:
		if commandName == nil {
			panic(r)
		}
		callErr = fmt.Errorf("命令『%s』の実行中にエラーが発生しました: %v", *commandName, r)
	}
	*result, *err = value.Undefined(), callErr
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
