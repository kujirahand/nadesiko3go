package vm

import (
	"fmt"
	"strings"
	"testing"
)

// 命令数上限が「入口ごとの予算」であること (#588) を確かめるテスト群。
// 命令数の見積もりは実装に依存するので、まず上限なしで実測してから
// 上限値を決める。

// runLimited は上限 limit でソースを実行し、VM とエラーを返す。
func runLimited(t *testing.T, src string, limit uint64) (*VM, error) {
	t.Helper()
	prog, err := CompileProgram(src, "limit_dispatch.nako3")
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.MaxInstructions = limit
	m := New(prog, runtimeRegistry(), &Collector{}, opts)
	return m, m.Run()
}

func isLimitErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), instructionLimitMessage)
}

// loopSource は N を n 回加算する処理。
func loopSource(n int) string {
	return fmt.Sprintf("%d回\n  N=N+1\nここまで\n", n)
}

// 小さな処理のタイマーを多数回発火させても、累積で上限エラーにならない。
func TestInstructionLimitDoesNotAccumulateOverTimers(t *testing.T) {
	// F は1回で100回ループする（数百命令）。これを500回発火させると
	// 累計は上限2000を大きく超えるが、1回ごとの予算では収まる。
	src := "N=0\nF=関数()\n100回\nN=N+1\nここまで\nここまで\nFを0.01秒毎\n5秒待つ\nNを表示\n"
	const limit = 2000
	h := &Collector{}
	prog, err := CompileProgram(src, "timers.nako3")
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.MaxInstructions = limit
	m := New(prog, runtimeRegistry(), h, opts)
	if err := m.Run(); err != nil {
		t.Fatalf("累積で上限エラーになった: %v", err)
	}
	if got := strings.TrimSpace(h.Log()); got != "50000" {
		t.Errorf("N = %q, want 50000（500回発火×100）", got)
	}
}

// 1回のコールバック内の無限ループは止まる。
func TestInstructionLimitStopsInfiniteLoopInCallback(t *testing.T) {
	src := "N=0\nF=関数()\nずっと 1 == 1 の間\nN=N+1\nここまで\nここまで\nFを0.01秒後\n1秒待つ\n"
	prog, err := CompileProgram(src, "callback_loop.nako3")
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.MaxInstructions = 2000
	m := New(prog, runtimeRegistry(), &Collector{}, opts)
	if err := m.Run(); !isLimitErr(err) {
		t.Fatalf("err = %v, want 命令数上限エラー", err)
	}
}

// メインの累積はコールバックをまたいで保持される。
func TestInstructionLimitMainKeepsCountAcrossCallback(t *testing.T) {
	const n = 300
	single := "N=0\nF=関数()\nM=1\nここまで\nFを0.01秒後\n" + loopSource(n)
	m, err := runLimited(t, single, 0)
	if err != nil {
		t.Fatal(err)
	}
	one := m.executed // メインの消費のみ（コールバックの消費は pop で戻る）
	limit := one + one/2

	// 1ブロックだけなら上限内
	if _, err := runLimited(t, single+"0.02秒待つ\n", limit); err != nil {
		t.Fatalf("1ブロックで上限エラー: %v", err)
	}
	// 同じ処理を待つ前後に置くと、メインの累積が上限を超える
	double := "N=0\nF=関数()\nM=1\nここまで\nFを0.01秒後\n" + loopSource(n) + "0.02秒待つ\n" + loopSource(n)
	if _, err := runLimited(t, double, limit); !isLimitErr(err) {
		t.Fatalf("err = %v, want 命令数上限エラー（コールバックでメインの消費が消えている）", err)
	}
}

// コールバックが『0秒待つ』を挟んで自分を即時に再登録し続ける
// ループは、命令数でも MaxCallbacks でも数え直しに邪魔されず、
// MaxCallbacks で止まる (#588 レビュー指摘)。
func TestInstructionLimitSelfRepostingCallbackStops(t *testing.T) {
	src := "F=関数()\n0秒待つ\nFを0秒後\nここまで\nFを0秒後\n1秒待つ\n"
	prog, err := CompileProgram(src, "self_repost.nako3")
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.MaxCallbacks = 50
	m := New(prog, runtimeRegistry(), &Collector{}, opts)
	err = m.Run()
	if err == nil || !strings.Contains(err.Error(), "コールバックが多すぎます") {
		t.Fatalf("err = %v, want タイマーのコールバックが多すぎます", err)
	}
}

// 外部からの CallFunc ごとに予算が与えられる。
func TestInstructionLimitPerExternalCallFunc(t *testing.T) {
	const n = 300
	src := "N=0\n●Fとは\n" + loopSource(n) + "ここまで\n"
	call := src + "F\n"
	m, err := runLimited(t, call, 0)
	if err != nil {
		t.Fatal(err)
	}
	limit := m.executed + m.executed/2 // 1回は収まり、2回分の累積は超える

	m, err = runLimited(t, src, limit)
	if err != nil {
		t.Fatal(err)
	}
	fn := m.FindFunc("F")
	if fn == nil {
		t.Fatal("F が見つかりません")
	}
	for i := 1; i <= 3; i++ {
		if _, err := m.CallFunc(fn, nil); err != nil {
			t.Fatalf("CallFunc #%d: %v", i, err)
		}
	}
}
