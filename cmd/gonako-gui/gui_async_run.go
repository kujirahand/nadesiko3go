package main

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/guilib"
)

// errDialogCanceled は、待機中のダイアログが外から打ち切られたことを表す。
//
// 利用者がダイアログの「キャンセル」を押した場合は accepted=false, err=nil
// なので、それと混同してはいけない。打ち切りは実行そのものを止めるべき
// 出来事（ウィンドウ終了・リロード・新しい実行の開始）なので、必ず
// 非nilのエラーを返してVMを停止させる。
var errDialogCanceled = errors.New("ダイアログの待機が中断されました")

// guiDialogTimeout はshowDialogが応答を待つ上限。bridge.go の
// bridgeDialogTimeout と同じ考え方で、画面が応答を返せなくなった場合に
// execMu を握ったまま永久に固まらないようにする。
// 放置されたダイアログは、この時間でエラー終了する。利用者のキャンセル
// （accepted=false, err=nil）とは区別し、必ず非nilのエラーを返す。
// 猶予は応答待ちの利用者を急かさない程度に長く取り、テストが短縮できる
// よう変数にしてある。
var guiDialogTimeout = 30 * time.Minute

type DialogRequest struct {
	ID      uint64 `json:"id"`
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// AsyncRunStatus is one poll of a running program.
//
// Output と Operations は「前回のポーリング以降に出た分」で、読み取った時点で
// 消える。非同期実行では出力も画面操作もすべてこの2つで届き、Result 側には
// 入らない（→ runCompiledStreaming）。したがってポーリングする画面は、
// done を見る前に必ず Output と Operations を処理しなければならない。
// 途中経過を捨てると、その分は二度と取り出せない。
type AsyncRunStatus struct {
	Done       bool               `json:"done"`
	Dialog     *DialogRequest     `json:"dialog,omitempty"`
	Output     string             `json:"output,omitempty"`
	Operations []guilib.Operation `json:"operations,omitempty"`
	Result     *RunResult         `json:"result,omitempty"`
}

// dialogAnswer は1つのダイアログの決着。
//
// err は「待機が外から打ち切られた」ことを表す。利用者がダイアログの
// 「キャンセル」を押した場合は accepted=false, err=nil なので区別できる。
// err を使うのはwnako3の命令ブリッジ（bridge.go）だけで、guiSession 側は
// cancel チャネルで打ち切りを運ぶ（→ guiAsyncRun.showDialog）。
type dialogAnswer struct {
	text     string
	accepted bool
	err      error
}

type guiAsyncRun struct {
	mu           sync.Mutex
	nextDialogID uint64
	dialog       *DialogRequest
	answer       chan dialogAnswer
	dialogCancel chan struct{}
	done         bool
	result       RunResult

	// session と dialogEpoch は、この実行を予約したセッションと、その時点の
	// 打ち切り世代。ダイアログを登録する前に世代を確かめ、既に新しい実行が
	// 始まっている（＝応答が来ない）なら待たずに打ち切る。
	session     *guiSession
	dialogEpoch uint64

	// isEvent はこの実行がクリックなどのイベント処理であることを示す。
	// イベントはクリックのたびに起きるので、画面が結果を読み終えたら
	// セッションから捨てる（→ poll）。
	isEvent bool

	// pendingOutput/pendingOps hold 『表示』の出力とGUI操作のうち、実行中に
	// 発生したがまだポーリングで取り出されていない分。実行が終わるまで
	// まとめて返してしまうと、ループの途中経過が画面に出ないまま終了時に
	// 一気に表示される（#48）。status() を呼ぶたびに drain して返す。
	pendingOutput string
	pendingOps    []guilib.Operation
}

// appendPending queues output/operations produced while the VM is still
// running, so the next status() poll can hand them to the frontend.
func (r *guiAsyncRun) appendPending(output string, ops []guilib.Operation) {
	if output == "" && len(ops) == 0 {
		return
	}
	r.mu.Lock()
	r.pendingOutput += output
	r.pendingOps = append(r.pendingOps, ops...)
	r.mu.Unlock()
}

// collectPending は画面操作の取り出しと追加を同じロックで行い、操作順を保つ。
func (r *guiAsyncRun) collectPending(host *guiHost, screen *guilib.Screen) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pendingOutput += host.drainOutput()
	r.pendingOps = append(r.pendingOps, screen.DrainOperations()...)
}

func (r *guiAsyncRun) dialogHandler(host *guiHost) func(string, string) (string, bool, error) {
	return func(kind, message string) (string, bool, error) {
		// キャンバス作成・描画を先に届けてから、読み込みや保存を要求する。
		r.collectPending(host, host.screen)
		return r.showDialog(kind, message)
	}
}

// registerDialog は待機中のダイアログを実行状態へ登録する。
//
// 登録はセッションの dialogEpoch と排他して行う。新しい実行の開始や
// ウィンドウ終了（→ cancelPendingDialogs）が先に起きていれば、この
// ダイアログにはもう誰も応答できないので、待ちに入る前にエラーで打ち切る。
// ここを排他しないと「打ち切りの走査が終わった直後に登録されたダイアログ」が
// 取り残され、その実行が execMu を握ったままデッドロックする。
//
// ロック順は s.mu → r.mu。cancelPendingDialogs も同じ順で取る。
//
// session が nil なのは、テストが guiAsyncRun を単体で作った場合だけ。
// 本番の実行は reserveRun が必ず session と予約時の dialogEpoch を
// セットする。nil のときは世代を見ずに登録する（テストが打ち切りと応答の
// 競合をセッション無しで見るため）。本番経路はこの分岐に頼らない。
func (r *guiAsyncRun) registerDialog(request *DialogRequest, answer chan dialogAnswer, cancel chan struct{}) error {
	s := r.session
	if s == nil {
		r.mu.Lock()
		r.dialog, r.answer, r.dialogCancel = request, answer, cancel
		r.mu.Unlock()
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dialogEpoch != r.dialogEpoch {
		return errDialogCanceled
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dialog, r.answer, r.dialogCancel = request, answer, cancel
	return nil
}

// showDialog は画面にダイアログを出し、応答を待つ。
//
// 応答は resolve が、打ち切りは cancelDialog が運ぶ。どちらも r.mu を
// 握って登録の有無を確かめてから決着させるので、両者が同時に来ても
// 「応答が届く」「打ち切られる」のどちらか一方に必ず定まり、チャネル送信で
// ブロックしたり閉じたチャネルへ送ったりしない。
//
// 打ち切り・タイムアウトは accepted=false, err=nil ではなく、必ず非nilの
// エラーを返す。利用者のキャンセル操作と区別するため。
func (r *guiAsyncRun) showDialog(kind, message string) (string, bool, error) {
	r.mu.Lock()
	r.nextDialogID++
	request := &DialogRequest{ID: r.nextDialogID, Kind: kind, Message: message}
	r.mu.Unlock()

	answer := make(chan dialogAnswer, 1)
	cancel := make(chan struct{})
	if err := r.registerDialog(request, answer, cancel); err != nil {
		return "", false, err
	}

	timer := time.NewTimer(guiDialogTimeout)
	defer timer.Stop()
	select {
	case response := <-answer:
		return response.text, response.accepted, nil
	case <-cancel:
		return "", false, errDialogCanceled
	case <-timer.C:
		if r.abandonDialog(request.ID, answer) {
			return "", false, fmt.Errorf("ダイアログの応答がありません（%v以内に応答がなく、ページの移動などで打ち切られた可能性があります）", guiDialogTimeout)
		}
		// タイムアウトと同時に応答・打ち切りが決まっていた。決まった側を優先する。
		select {
		case response := <-answer:
			return response.text, response.accepted, nil
		case <-cancel:
			return "", false, errDialogCanceled
		}
	}
}

// resolve は画面からの応答を待機中のダイアログへ渡す。
// 該当する待機がなければ（打ち切り後・二重応答など）false を返す。
func (r *guiAsyncRun) resolve(dialogID uint64, text string, accepted bool) bool {
	r.mu.Lock()
	if r.dialog == nil || r.dialog.ID != dialogID || r.answer == nil {
		r.mu.Unlock()
		return false
	}
	answer := r.answer
	r.dialog = nil
	r.answer = nil
	r.dialogCancel = nil
	r.mu.Unlock()
	// チャネルは容量1で、登録を外した者だけが送るので、送信がブロックすることはない。
	select {
	case answer <- dialogAnswer{text: text, accepted: accepted}:
		return true
	default:
		return false
	}
}

// cancelDialog は待機中のダイアログを打ち切る。待機がなければ false。
//
// 登録の解除と cancel チャネルの close を r.mu を握ったまま行うので、
// resolve と競合しても二重に close したり、close 済みチャネルへ送ったりしない。
func (r *guiAsyncRun) cancelDialog() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dialog == nil || r.dialogCancel == nil {
		return false
	}
	close(r.dialogCancel)
	r.dialog = nil
	r.answer = nil
	r.dialogCancel = nil
	return true
}

// abandonDialog はタイムアウトした showDialog が、まだ自分が待っていることを
// 確かめて登録を外す。外せたら true（＝タイムアウトで打ち切る）。既に
// resolve か cancelDialog が決着させていれば false を返し、呼び出し側が
// その結果を受け取る。
func (r *guiAsyncRun) abandonDialog(dialogID uint64, answer chan dialogAnswer) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dialog == nil || r.dialog.ID != dialogID || r.answer != answer {
		return false
	}
	r.dialog = nil
	r.answer = nil
	r.dialogCancel = nil
	return true
}

func (r *guiAsyncRun) finish(result RunResult) {
	r.mu.Lock()
	r.result = result
	r.done = true
	r.mu.Unlock()
}

func (r *guiAsyncRun) status() AsyncRunStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	status := AsyncRunStatus{Done: r.done}
	if r.dialog != nil {
		request := *r.dialog
		status.Dialog = &request
	}
	if r.pendingOutput != "" || len(r.pendingOps) > 0 {
		status.Output = r.pendingOutput
		status.Operations = r.pendingOps
		r.pendingOutput = ""
		r.pendingOps = nil
	}
	if r.done {
		result := r.result
		status.Result = &result
	}
	return status
}

// streamPendingOutputInterval is how often streamPendingOutput drains output
// while the VM runs. Short enough that 『表示』 feels immediate, long enough
// not to matter for CPU usage.
const streamPendingOutputInterval = 20 * time.Millisecond

// streamPendingOutput drains host/screen periodically while the VM is still
// running and queues what it finds on state, so a poll() call in progress
// sees output as it happens instead of only once the whole program ends
// (#48). It stops once done is closed, after one last drain to catch
// anything produced between the last tick and the program's end.
func streamPendingOutput(state *guiAsyncRun, host *guiHost, screen *guilib.Screen, done <-chan struct{}) {
	ticker := time.NewTicker(streamPendingOutputInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			state.collectPending(host, screen)
		case <-done:
			state.collectPending(host, screen)
			return
		}
	}
}
