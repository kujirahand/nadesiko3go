package main

import (
	"errors"
	"os"
	"sync"
	"time"

	"github.com/kujirahand/nadesiko3go/cmd/gonako-gui/internal/runcwd"
	"github.com/kujirahand/nadesiko3go/internal/bundle"
	"github.com/kujirahand/nadesiko3go/internal/guilib"
	"github.com/kujirahand/nadesiko3go/internal/ir"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

type guiExecution struct {
	id      uint64
	screen  *guilib.Screen
	host    *guiHost
	machine *vm.VM
	workDir string
}

type guiSession struct {
	mu     sync.Mutex
	execMu sync.Mutex
	nextID uint64
	active *guiExecution
	async  map[uint64]*guiAsyncRun
	window guilib.WindowController

	// noInstructionLimit はエディタ実行だけ true にする。停止ボタンで人が
	// 止める代わりに、命令数の上限を外す (#590)。同梱アプリ・単独ウィンドウの
	// セッションは従来どおり上限あり。
	noInstructionLimit bool

	// pendingStops は、まだVMが作られていない実行への停止要求 (#590)。
	// stopRun が予約だけ済んだ実行に対して記録し、runCompiledNow が
	// VMを作った直後に反映する。
	pendingStops map[uint64]bool

	// userStops は、停止ボタンで止められた実行の記録 (#590)。新しい実行に
	// 置き換わって止まった実行 (stopActiveMachine) と区別し、結果を
	// エラーではなく Stopped として返すために使う。
	userStops map[uint64]bool

	// dialogEpoch は「新しい実行の開始」「ウィンドウ終了・リロード」で
	// 待機中のダイアログを打ち切るたびに進む世代番号。
	//
	// 実行は予約時の世代を覚えておき、ダイアログを出す直前に現在の世代と
	// 比べる。打ち切りの走査が終わった直後に登録されたダイアログでも、
	// 世代が変わっていれば応答は来ないと分かるので、待ちに入らずに
	// エラーで終了して execMu を解放できる（→ registerDialog）。
	dialogEpoch uint64
}

func (s *guiSession) pluginForScreen(screen *guilib.Screen) *guilib.Plugin {
	return guilib.NewWithScreenAndWindow(screen, s.window)
}

func (s *guiSession) reserveRun(async bool) (uint64, *guiAsyncRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	var state *guiAsyncRun
	if async {
		state = &guiAsyncRun{session: s, dialogEpoch: s.dialogEpoch}
		if s.async == nil {
			s.async = map[uint64]*guiAsyncRun{}
		}
		s.async[s.nextID] = state
	}
	return s.nextID, state
}

// cancelPendingDialogs は、応答を待っているダイアログをすべて打ち切る。
//
// ウィンドウが閉じられた・ページがリロードされた（→ beforeunload /
// pagehide）、あるいは新しい実行が始まったときに呼ぶ。打ち切られた実行は
// エラーで終了して execMu を解放するので、後続の実行がデッドロックしない。
//
// 新しい実行の開始（start / startCompiled / run / runCompiled）は、予約より前にこの関数を呼ぶ。効果は2段ある。
// 1つ目は、いま応答待ちのダイアログを即時に打ち切る。
// 2つ目は、dialogEpoch を進めるので、実行中の run がこの後に出そうとする
// ダイアログも registerDialog が世代不一致で打ち切る（置き換え）。
// 古い実行はエラー終了し、新しい実行が後を継ぐ。
//
// dialogEpoch を進めるのは、この走査の直後に登録されたダイアログも確実に
// 打ち切るため。登録側（registerDialog）は同じ s.mu を取って世代を確かめる
// ので、打ち切りと登録が競合しても取りこぼさない。待機が無いときの呼び出しも
// 世代は進む（戻り値は 0）。2回目が既に打ち切ったダイアログを二重に
// エラーにはしない。beforeunload と pagehide の二重発火は、JS側の
// unloadDialogsCanceled で離脱1回につき1回にまとめる。
//
// 戻り値は打ち切ったダイアログの数。テストとログのために返している。
func (s *guiSession) cancelPendingDialogs() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dialogEpoch++
	canceled := 0
	for _, state := range s.async {
		if state.cancelDialog() {
			canceled++
		}
	}
	return canceled
}

// runRequest はプログラム実行の入力一式。run/start のラッパー連鎖で
// 引き回されていた引数を1つにまとめたもの（#606 のリファクタリング #11）。
type runRequest struct {
	code       string
	filename   string
	sourcePath string // 取り込み解決の起点。空なら filename を起点にする（#542）
	windowMode bool
	args       []string
	packed     *bundle.Bundle
	windows    guilib.WindowController // nil ならセッションの window を使う
	workDir    string                  // 空なら実行開始時点の CWD で動かす
}

// run はプログラムを同期的に実行する。
//
// req.windows が nil なら、セッションの window を使う。
// req.sourcePath は取り込み解決の起点で、空なら filename を起点にする。
// 保存前のエディタ内容には parser.UnsavedSourcePath を渡す（#542）。
//
// req.workDirが空なら、execMuを取った時点のCWDで動かす。workDirを渡した場合は
// そのディレクトリへ移動してから実行し、終了後に必ず元のCWDへ戻す。
// startと同じく、CWDの移動と復元はexecMuで直列化した内側で行う。
// ロックの外で移動すると、実行中の非同期実行の作業ディレクトリを壊し、
// 最後には呼び出し元のディレクトリへ「復元」してCWDが残留する。
//
// execMuを待つのは短い猶予（syncRunLockGrace）までで、取れなければ
// errExecBusyを返す。呼び出し元はUIスレッドであり、実行中の処理を
// 待ってでも実行する仕様にすると、メインキューとの相互待ちで固まる
// （runCompiledと揃えた仕様）。
func (s *guiSession) run(req runRequest) RunResult {
	windows := req.windows
	if windows == nil {
		windows = s.window
	}
	// 前の実行がダイアログ待ちのままなら先に打ち切る。execMu を取る前に
	// 打ち切らないと、その実行がロックを握ったまま解放できず、ここで
	// 永久に待たされる（→ ⑫ ダイアログ待機中のデッドロック）。
	s.cancelPendingDialogs()
	// WebViewのバインド呼び出し（runNakoFile / runNakoCode）はUIスレッド上で
	// 処理される。ここで execMu を無制限に待つと、バックグラウンド実行が
	// ネイティブのファイルダイアログを main queue へディスパッチしている間、
	// UIスレッドが main queue を回せないまま互いに待ち合って固まる。
	// 少しだけ待って取れなければエラーを返し、UIスレッドを解放する。
	if !s.lockExecWithin(syncRunLockGrace) {
		id, _ := s.reserveRun(false)
		return RunResult{OK: false, RunID: id, Error: errExecBusy}
	}
	defer s.execMu.Unlock()
	// 復元はexecMuを解放する前に行う（deferはLIFOなので、この順で
	// ロック解放より先にCWDが戻る）。
	id, _ := s.reserveRun(false)
	restoreDir, err := runcwd.EnterWorkDir(req.workDir)
	if err != nil {
		return RunResult{OK: false, RunID: id, Error: err.Error()}
	}
	defer restoreDir()
	screen := guilib.NewScreen()
	plugin := guilib.NewWithScreenAndWindow(screen, windows)
	registry := stdlib.NewRegistry(guiPluginsWith(plugin)...)
	host := newGUIHost(screen, req.windowMode, req.args, req.packed)

	result := RunResult{OK: false, RunID: id}
	prog, err := vm.CompileWithRegistryFile(req.code, req.filename, req.sourcePath, registry)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	return s.runCompiledNow(prog, registry, host, screen, result)
}

func (s *guiSession) runCompiled(prog *ir.Program, args []string, packed *bundle.Bundle) RunResult {
	// 同期実行も、ダイアログ待ちで execMu を握ったままの実行があれば
	// 先に打ち切る。さもないとここで永久に待たされる。
	s.cancelPendingDialogs()
	// run と同じ理由で、待ちを区切る。
	if !s.lockExecWithin(syncRunLockGrace) {
		id, _ := s.reserveRun(false)
		return RunResult{OK: false, RunID: id, Error: errExecBusy}
	}
	defer s.execMu.Unlock()
	id, _ := s.reserveRun(false)
	screen := guilib.NewScreen()
	plugin := s.pluginForScreen(screen)
	registry := stdlib.NewRegistry(guiPluginsWith(plugin)...)
	host := newGUIHost(screen, true, args, packed)
	result := RunResult{OK: false, RunID: id}
	return s.runCompiledNow(prog, registry, host, screen, result)
}

func (s *guiSession) runCompiledNow(prog *ir.Program, registry *stdlib.Registry, host *guiHost, screen *guilib.Screen, result RunResult) RunResult {
	opts := vm.DefaultOptions()
	opts.RealSleep = true
	if s.noInstructionLimit {
		opts.MaxInstructions = 0
	}
	machine := vm.New(prog, registry, host, opts)
	// VMができる前に来ていた停止要求を反映する (#590)
	s.mu.Lock()
	if s.pendingStops[result.RunID] {
		delete(s.pendingStops, result.RunID)
		machine.RequestStop()
	}
	s.mu.Unlock()
	workDir, _ := os.Getwd()
	exec := &guiExecution{id: result.RunID, screen: screen, host: host, machine: machine, workDir: workDir}
	s.mu.Lock()
	previous := s.active
	s.active = exec
	s.mu.Unlock()

	// 再実行では、以前の実行をここで退役させ、その実行が開いたままの
	// 接続（SQLiteなど）を解放する（#363）。差し替え後の画面イベントは
	// 古い実行IDを既に拒否するので、以前の実行のコールバックが使われる
	// ことはない。実行とイベント処理は execMu で直列化されており、
	// 有効なコールバックの実行中に退役が割り込むこともない。
	if previous != nil && previous.machine != nil {
		_ = previous.machine.Close()
	}

	err := machine.Run()
	result.OK = err == nil
	result.Output = host.drainOutput()
	result.Operations = screen.DrainOperations()
	if errors.Is(err, vm.ErrStopped) || s.takeUserStop(result.RunID) {
		// 停止ボタンで止めたのはエラーではない (#590)。ダイアログ待ちを
		// 打ち切って止めた場合は ErrStopped ではなくダイアログ側のエラーで
		// 戻るので、停止ボタンで止めた記録でも判定する。新しい実行への
		// 置き換えで止まった場合は記録がないので、従来どおりエラーになる。
		result.Stopped = true
	} else if err != nil {
		result.Error = err.Error()
	}
	return result
}

// markUserStop は停止ボタンによる停止を記録する。
func (s *guiSession) markUserStop(runID uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.userStops == nil {
		s.userStops = map[uint64]bool{}
	}
	s.userStops[runID] = true
}

// takeUserStop は記録を取り出して消す。
func (s *guiSession) takeUserStop(runID uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.userStops[runID] {
		delete(s.userStops, runID)
		return true
	}
	return false
}

// stopActiveMachine は、いま保持している実行へ停止を要求する。
// 新しい実行が古い実行を置き換えるときに呼ぶ。命令数の上限を外した
// エディタ実行では、ポンプやイベントで暴走しているコールバックが
// execMu を握ったまま戻らず、新しい実行が永久に始まらなくなるため、
// ダイアログの打ち切り (cancelPendingDialogs) と対で止める (#590)。
func (s *guiSession) stopActiveMachine() {
	s.mu.Lock()
	exec := s.active
	s.mu.Unlock()
	if exec != nil && exec.machine != nil {
		exec.machine.RequestStop()
	}
}

// stopRun は実行中のプログラムへ停止を要求する（#590）。
// 対象の実行がまだVMを持っていない（コンパイル中・execMu 待ち）場合は、
// 要求を pendingStops に記録して VM が作られた直後に反映し、あわせて
// 待ちの原因になっている現在の実行も止める。
func (s *guiSession) stopRun(runID uint64) bool {
	s.mu.Lock()
	exec := s.active
	_, pending := s.async[runID]
	s.mu.Unlock()
	if exec != nil && exec.id == runID && exec.machine != nil {
		s.markUserStop(runID)
		exec.machine.RequestStop()
		// ダイアログの応答待ちで止まっている実行は、ダイアログを打ち切らないと
		// VM のブロック入口へ戻れない。打ち切れば実行がほどけて、入口で
		// 停止要求を受け取る。
		s.cancelPendingDialogs()
		return true
	}
	if pending {
		s.markUserStop(runID)
		s.mu.Lock()
		if s.pendingStops == nil {
			s.pendingStops = map[uint64]bool{}
		}
		s.pendingStops[runID] = true
		s.mu.Unlock()
		if exec != nil && exec.machine != nil {
			exec.machine.RequestStop()
		}
		s.cancelPendingDialogs()
		return true
	}
	return false
}

// close はセッションの終了（ウィンドウを閉じるなど）時に、保持している
// 実行を退役させ、その接続を解放する（#363）。
func (s *guiSession) close() {
	// 実行中・イベント処理中の退役にならないよう、実行と同じロックを取る。
	// ただし終了経路で長く待つわけにはいかない（終わらないプログラムを
	// 抱えたままウィンドウを閉じた場合に、アプリ終了まで固まってしまう）。
	// ロックを取れなければ退役を諦める。その場合はプロセスの終了時に
	// OSが接続ごと回収する。
	if !s.lockExecWithin(dispatchLockGrace) {
		return
	}
	defer s.execMu.Unlock()
	s.mu.Lock()
	active := s.active
	s.active = nil
	s.mu.Unlock()
	if active != nil && active.machine != nil {
		_ = active.machine.Close()
	}
}

// start はプログラムを非同期で実行する。
//
// req.windows が nil なら、セッションの window を使う。
// req.sourcePath は取り込み解決の起点で、空なら filename を起点にする（#542）。
//
// req.workDirが空なら、execMuを取った時点のCWDで動かす。workDirを渡した場合は
// そのディレクトリへ移動してから実行し、終了後に必ず元のCWDへ戻す。
// CWDはプロセス全体で1つしかないため、os.Getwd/os.ChdirはexecMuで直列化
// した内側で行う。そうしないと、後から始まった実行が先の実行の作業
// ディレクトリを拾ったり、復元が追い越したりして、実行後もCWDが
// 書き換わったまま残る（runCompiledNowが記録するexec.workDirもずれる）。
func (s *guiSession) start(req runRequest) uint64 {
	windows := req.windows
	if windows == nil {
		windows = s.window
	}
	// 新しい実行の予約より前に、待機中のダイアログを打ち切る。この時点で
	// 打ち切らないと、古い実行が execMu を握ったまま応答を待ち続け、
	// この実行の goroutine がロックを取れずにデッドロックする。
	s.cancelPendingDialogs()
	s.stopActiveMachine()
	id, state := s.reserveRun(true)
	go func() {
		s.execMu.Lock()
		defer s.execMu.Unlock()
		// CWDの移動と復元はexecMuを保持したまま行う（解放前に戻す）。
		restoreDir, err := runcwd.EnterWorkDir(req.workDir)
		if err != nil {
			state.finish(RunResult{OK: false, RunID: id, Error: err.Error()})
			return
		}
		defer restoreDir()

		screen := guilib.NewScreen()
		plugin := guilib.NewWithScreenAndWindow(screen, windows)
		registry := stdlib.NewRegistry(guiPluginsWith(plugin)...)
		host := newGUIHost(screen, req.windowMode, req.args, req.packed)
		host.dialog = state.dialogHandler(host)
		result := RunResult{OK: false, RunID: id}
		prog, err := vm.CompileWithRegistryFile(req.code, req.filename, req.sourcePath, registry)
		if err != nil {
			result.Error = err.Error()
			state.finish(result)
			return
		}
		state.finish(s.runCompiledStreaming(state, prog, registry, host, screen, result))
	}()
	return id
}

func (s *guiSession) startCompiled(prog *ir.Program, args []string, packed *bundle.Bundle) uint64 {
	// start と同じ理由で、ロックを取る前に待機中のダイアログを打ち切る。
	s.cancelPendingDialogs()
	s.stopActiveMachine()
	id, state := s.reserveRun(true)
	go func() {
		s.execMu.Lock()
		defer s.execMu.Unlock()
		screen := guilib.NewScreen()
		plugin := s.pluginForScreen(screen)
		registry := stdlib.NewRegistry(guiPluginsWith(plugin)...)
		host := newGUIHost(screen, true, args, packed)
		host.dialog = state.dialogHandler(host)
		result := RunResult{OK: false, RunID: id}
		state.finish(s.runCompiledStreaming(state, prog, registry, host, screen, result))
	}()
	return id
}

// runCompiledStreaming runs runCompiledNow while a background goroutine
// streams intermediate output to state, so an async run (start/startCompiled)
// reports 『表示』 output as it happens rather than all at once at the end.
//
// 出力と画面操作は最後に必ず全部ストリーム側へ寄せ、RunResult には残さない。
// 途中で drain された分だけがストリームに乗り、残りが Result に入る、という
// 中途半端な分かれ方をすると、ストリームを読まない画面が出力を取りこぼす。
// 実際それでバンドル版が画面を描けなくなっていた。
func (s *guiSession) runCompiledStreaming(state *guiAsyncRun, prog *ir.Program, registry *stdlib.Registry, host *guiHost, screen *guilib.Screen, result RunResult) RunResult {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		streamPendingOutput(state, host, screen, done)
	}()
	result = s.runCompiledNow(prog, registry, host, screen, result)
	close(done)
	wg.Wait()

	// runCompiledNow が最後に drain した分をストリームの末尾へ回す。
	// 先に流れた分より必ず新しいので、順序は保たれる。呼び出し元が
	// state.finish() するのはこの後なので、done がポーリングから見えた
	// 時点で全部が pending に載っていることも保証される。
	state.appendPending(result.Output, result.Operations)
	result.Output = ""
	result.Operations = nil
	return result
}

func (s *guiSession) poll(runID uint64) AsyncRunStatus {
	s.mu.Lock()
	state := s.async[runID]
	s.mu.Unlock()
	if state == nil {
		return AsyncRunStatus{Done: true, Result: &RunResult{OK: false, RunID: runID, Error: "実行結果が見つかりません。"}}
	}
	status := state.status()
	// 実行状態は、画面が done を読んだ時点で用済み。イベントはクリックのたびに、
	// 通常実行は window.gonako.run などで繰り返し作られるので、増え続けないよう
	// ここで捨てる（#63）。done を読んだ後はどの画面ももうポーリングしない。
	// 実行後のイベントが使うVMは s.active が持っているので、捨てても影響しない。
	if status.Done {
		s.mu.Lock()
		delete(s.async, runID)
		s.mu.Unlock()
	}
	return status
}

func (s *guiSession) resolveDialog(runID, dialogID uint64, text string, accepted bool) bool {
	s.mu.Lock()
	state := s.async[runID]
	s.mu.Unlock()
	return state != nil && state.resolve(dialogID, text, accepted)
}

// dispatchLockGrace is how long an event may wait for a run to let go of
// execMu. Short enough that the window never visibly freezes.
const dispatchLockGrace = 50 * time.Millisecond

// syncRunLockGrace は同期実行（WebViewのバインド呼び出し＝UIスレッド上）が
// execMu を待つ上限。UIスレッドを長く止めると、バックグラウンド実行が
// ネイティブのファイルダイアログ（macOSは main queue へのディスパッチ）を
// 出したときに、UIスレッドが main queue を回せずデッドロックするため短くする。
const syncRunLockGrace = 50 * time.Millisecond

// errExecBusy は同期実行が execMu を取れなかったときのエラー。
// 実行中のプログラムが終われば、もう一度実行できる。
const errExecBusy = "プログラムの実行中です。終了してからもう一度実行してください。"

// lockExecWithin takes execMu, giving up if it cannot within timeout.
func (s *guiSession) lockExecWithin(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if s.execMu.TryLock() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Millisecond)
	}
}

// EventStart is what startEvent hands back to the screen: the async run id to
// poll, or the reason the event could not be started.
type EventStart struct {
	RunID uint64 `json:"runId"`
	Error string `json:"error,omitempty"`
}

// startEvent runs a screen event handler in the background and returns the
// async run id the screen polls for output・画面操作・ダイアログ.
//
// イベントを同期実行してはいけない (#59)。ハンドラの中で『言う』などが
// 呼ばれるとダイアログの応答を待つが、その応答を返すはずの画面側は
// イベント呼び出しの戻り値をまだ待っている。互いに待ち合う行き詰まりで、
// ウィンドウごと固まってしまう。通常実行と同じポーリング経路に載せれば、
// 画面はダイアログを見つけて resolveDialog を返せる。
func (s *guiSession) startEvent(runID uint64, handle int, event string, payload guilib.EventPayload) EventStart {
	return s.startScreenWork(runID, "プログラムの実行中はイベントを処理できません。", func(exec *guiExecution) error {
		return exec.screen.DispatchEvent(handle, event, withDroppedFiles(event, payload))
	})
}

// startPump は保持している実行のタイマーを現在時刻まで進める (#528)。
//
// 本体が終わった後のVMは、誰もイベントループを回さないとタイマーが
// 発火しない。画面側が一定間隔でこれを呼び、イベントと同じポーリング
// 経路で結果 (画面操作・ダイアログ) を受け取る。実行ロックの扱いは
// startEvent と同じで、取れなければエラーとして返し、画面側は次の
// 間隔でまた呼ぶ。
func (s *guiSession) startPump(runID uint64) EventStart {
	return s.startScreenWork(runID, "プログラムの実行中はタイマーを進められません。", func(exec *guiExecution) error {
		return exec.machine.RunDueTimers()
	})
}

// startScreenWork は保持している実行 (runID) に対する画面側の仕事 work を
// バックグラウンドで走らせ、画面がポーリングする非同期実行のidを返す。
// startEvent と startPump の共通部分で、違うのは work の中身と、実行ロックが
// 取れなかったときに返す文言 busyMsg だけ。
func (s *guiSession) startScreenWork(runID uint64, busyMsg string, work func(exec *guiExecution) error) EventStart {
	// 実行中の仕事は、少しだけ待って取れなければ断る。無制限に待つと、
	// WebViewのバインド呼び出しはUIスレッド上で処理されるため、長く走る
	// プログラムの間ウィンドウごと固まってしまう。画面部品は実行中にも
	// 描かれるので、この経路は普通に踏まれる。
	// 猶予を置くのは、実行終了(finish)からexecMu解放までの僅かな隙間で
	// 押されたクリックを、実行中だと誤って断らないため。
	if !s.lockExecWithin(dispatchLockGrace) {
		return EventStart{Error: busyMsg}
	}
	// 実行対象を見るのはロックを取った後。待っている間に別の実行が始まると
	// 差し替わるので、先に見ておくと古いVMへイベントを送ってしまう。
	s.mu.Lock()
	exec := s.active
	s.mu.Unlock()
	if exec == nil || exec.id != runID {
		s.execMu.Unlock()
		return EventStart{Error: "この画面は古い実行結果です。もう一度実行してください。"}
	}
	eventID, state := s.reserveRun(true)
	state.isEvent = true

	// execMu は仕事が終わるまで握ったままにする。Goのミューテックスは
	// 所有者を見ないので、ロックした場所と解放する場所が違ってよい。
	go func() {
		defer s.execMu.Unlock()
		originalDir, _ := os.Getwd()
		if exec.workDir != "" {
			_ = os.Chdir(exec.workDir)
		}
		defer func() {
			if originalDir != "" {
				_ = os.Chdir(originalDir)
			}
		}()
		// ダイアログの宛先を今回の仕事 (イベントやタイマーのポンプ) に向ける。
		// プログラム本体の実行はすでに終わっており、そのままではもう誰も
		// 応答しない状態を待ってしまう。
		exec.host.dialog = state.dialogHandler(exec.host)

		done := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			streamPendingOutput(state, exec.host, exec.screen, done)
		}()
		err := work(exec)
		close(done)
		wg.Wait()

		result := RunResult{OK: err == nil, RunID: runID}
		if errors.Is(err, vm.ErrStopped) || s.takeUserStop(runID) {
			result.Stopped = true
		} else if err != nil {
			result.Error = err.Error()
		}
		state.finish(result)
	}()
	return EventStart{RunID: eventID}
}
