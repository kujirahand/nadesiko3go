package vm

import (
	"io"
	"strconv"
	"strings"
	"testing"
	"time"
)

// dialogClockHost は、手で進められる時計を持つホスト。
// ShowDialog は「利用者がダイアログを眺めている間」を再現するため、
// 応答を返す前に時計を dialogWait だけ進める。実機の GUI ホストでは
// time.Now() が待ちの間に実時間分だけ進むことに対応する (#592)。
type dialogClockHost struct {
	out        strings.Builder
	now        time.Time
	dialogWait time.Duration
}

func (h *dialogClockHost) Print(s string) {
	h.out.WriteString(s)
	h.out.WriteByte('\n')
}
func (h *dialogClockHost) Write(s string)                     { h.out.WriteString(s) }
func (h *dialogClockHost) ReadLine() (string, error)          { return "", io.EOF }
func (h *dialogClockHost) Exit(int)                           {}
func (h *dialogClockHost) Args() []string                     { return nil }
func (h *dialogClockHost) ReadResource(string) ([]byte, bool) { return nil, false }
func (h *dialogClockHost) Now() time.Time                     { return h.now }
func (h *dialogClockHost) ShowDialog(kind, message string) (string, bool, bool, error) {
	h.now = h.now.Add(h.dialogWait)
	return "", true, true, nil
}

var _ Host = (*dialogClockHost)(nil)

// countByFunc は関数を呼んで表示された数値を読む (timer_pump_internal_test と同じ流儀)。
func countByFunc(t *testing.T, m *VM, h *dialogClockHost, name string) int {
	t.Helper()
	h.out.Reset()
	fn := m.FindFunc(name)
	if fn == nil {
		t.Fatalf("%s が見つかりません", name)
	}
	if _, err := m.CallFunc(fn, nil); err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(h.out.String()))
	if err != nil {
		t.Fatalf("%s の表示が数値ではありません: %q", name, h.out.String())
	}
	return n
}

// #592: 『言う』のダイアログを3秒眺めてから閉じても、その後に登録した
// 1秒毎タイマーが一斉に発火しないこと。ダイアログの待ち時間はタイマーの
// 時間に数えない (ダイアログを閉じてから1秒後に初めて発火する)。
func TestDialogBeforeTimerRegistrationDoesNotBurst(t *testing.T) {
	code := `回数=0
「タイマー開始します」と言う
挨拶=関数()
　回数=回数+1
ここまで
挨拶を1秒毎
●回数表示とは
　回数を表示
ここまで`
	prog, err := CompileProgram(code, "dialog_timer.nako3")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	host := &dialogClockHost{now: start, dialogWait: 3 * time.Second}
	m := New(prog, runtimeRegistry(), host, DefaultOptions())
	if err := m.Run(); err != nil {
		t.Fatal(err)
	}
	// ダイアログで3秒経ったことがイベントループの時計にも反映される。
	if got, want := m.Now(), start.Add(3*time.Second); !got.Equal(want) {
		t.Fatalf("ダイアログ後の時刻 = %v, want %v", got, want)
	}
	// ダイアログを閉じた直後のポンプでは、まだ1秒経っていないので発火しない。
	if err := m.RunDueTimers(); err != nil {
		t.Fatal(err)
	}
	if got := countByFunc(t, m, host, "回数表示"); got != 0 {
		t.Fatalf("ダイアログ直後の回数 = %d, want 0 (タイマーが一斉発火している)", got)
	}
	// 閉じてから1秒強で1回だけ発火する。
	host.now = host.now.Add(1100 * time.Millisecond)
	if err := m.RunDueTimers(); err != nil {
		t.Fatal(err)
	}
	if got := countByFunc(t, m, host, "回数表示"); got != 1 {
		t.Fatalf("1秒後の回数 = %d, want 1", got)
	}
	// さらに2秒進めると、合計3回 (1秒おき) になる。
	host.now = host.now.Add(2 * time.Second)
	if err := m.RunDueTimers(); err != nil {
		t.Fatal(err)
	}
	if got := countByFunc(t, m, host, "回数表示"); got != 3 {
		t.Fatalf("3秒後の回数 = %d, want 3", got)
	}
}

// #592: ダイアログより前に登録したタイマーも、ダイアログの待ち時間の分だけ
// 発火が後ろへずれること (残り時間はダイアログを挟んでも保たれる)。
func TestDialogShiftsPendingTimer(t *testing.T) {
	code := `回数=0
数える=関数()
　回数=回数+1
ここまで
●登録とは
　数えるを0.5秒後
ここまで
●合図とは
　「待って」と言う
ここまで
●回数表示とは
　回数を表示
ここまで`
	prog, err := CompileProgram(code, "dialog_pending.nako3")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	host := &dialogClockHost{now: start, dialogWait: 3 * time.Second}
	m := New(prog, runtimeRegistry(), host, DefaultOptions())
	if err := m.Run(); err != nil {
		t.Fatal(err)
	}
	call := func(name string) {
		t.Helper()
		fn := m.FindFunc(name)
		if fn == nil {
			t.Fatalf("%s が見つかりません", name)
		}
		if _, err := m.CallFunc(fn, nil); err != nil {
			t.Fatal(err)
		}
	}
	call("登録") // 単発タイマーは開始+0.5秒の予定
	call("合図") // ダイアログで3秒経過する
	// ダイアログを閉じた直後 (開始+3秒) では、残り0.5秒がまだ残っている。
	if err := m.RunDueTimers(); err != nil {
		t.Fatal(err)
	}
	if got := countByFunc(t, m, host, "回数表示"); got != 0 {
		t.Fatalf("ダイアログ直後の回数 = %d, want 0", got)
	}
	// 残り0.5秒が過ぎれば1回だけ発火する。
	host.now = host.now.Add(600 * time.Millisecond)
	if err := m.RunDueTimers(); err != nil {
		t.Fatal(err)
	}
	if got := countByFunc(t, m, host, "回数表示"); got != 1 {
		t.Fatalf("残り時間が過ぎた後の回数 = %d, want 1", got)
	}
}

// #592: 『秒待つ』の途中で発火したタイマーのコールバックがダイアログを
// 出しても、待機の残り区間は短くならない。ダイアログの後に期限が来る
// タイマーも、待機が終わる前に発火する。
func TestDialogInsideCallbackDuringWait(t *testing.T) {
	code := `カウント=0
通知=関数()
　「確認」と言う
ここまで
記録=関数()
　カウント=カウント+1
ここまで
通知を1秒後
記録を2秒後
3秒待つ
カウントを表示`
	host := &dialogClockHost{
		now:        time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
		dialogWait: 3 * time.Second,
	}
	prog, err := CompileProgram(code, "dialog_wait.nako3")
	if err != nil {
		t.Fatal(err)
	}
	m := New(prog, runtimeRegistry(), host, DefaultOptions())
	if err := m.Run(); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(host.out.String()); got != "1" {
		t.Fatalf("待機後の表示 = %q, want %q (2秒後のタイマーが待機中に発火していない)", got, "1")
	}
}
