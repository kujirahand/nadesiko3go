package vm

import (
	"errors"
	"testing"
	"time"
)

// 停止要求 (RequestStop) で実行が ErrStopped になること (#590) を確かめるテスト群。
// 実行がいつ始まるかは分からない（Run は開始時に前回の要求を消す）ので、
// Run が戻るまで一定間隔で要求を出し続ける。

// newStopTestVM はソースからVMを作る。命令数上限は外す（停止要求だけで止めるため）。
func newStopTestVM(t *testing.T, src string) *VM {
	t.Helper()
	prog, err := CompileProgram(src, "stop_test.nako3")
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.MaxInstructions = 0
	return New(prog, runtimeRegistry(), &Collector{}, opts)
}

// runUntilStopped は Run を別goroutineで動かし、戻るまで停止を要求し続けて
// 戻りのエラーを返す。ハングしたらテストを失敗させる。
func runUntilStopped(t *testing.T, m *VM) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- m.Run() }()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case err := <-done:
			return err
		case <-ticker.C:
			m.RequestStop()
		case <-timeout:
			t.Fatal("停止要求を出しても Run が戻りません")
		}
	}
}

func TestRequestStopInterruptsInfiniteLoop(t *testing.T) {
	m := newStopTestVM(t, "N=0\nずっと 1 == 1 の間\n  N=N+1\nここまで\n")
	if err := runUntilStopped(t, m); !errors.Is(err, ErrStopped) {
		t.Fatalf("err = %v, want ErrStopped", err)
	}
}

func TestRequestStopNotCatchableByErrorMonitor(t *testing.T) {
	src := "N=0\nエラー監視\n  ずっと 1 == 1 の間\n    N=N+1\n  ここまで\nエラーならば\n  「捕捉した」を表示\nここまで\n"
	m := newStopTestVM(t, src)
	if err := runUntilStopped(t, m); !errors.Is(err, ErrStopped) {
		t.Fatalf("err = %v, want ErrStopped", err)
	}
	if got := m.host.(*Collector).Log(); got != "" {
		t.Errorf("エラー監視が停止を捕まえた: %q", got)
	}
}

// 停止要求はVMの寿命の間有効。実行していないVMへ要求しておくと、
// Run は即座に ErrStopped で終わる（新しい実行には新しいVMを使う前提）。
func TestRequestStopPersistsForVMLifetime(t *testing.T) {
	m := newStopTestVM(t, "「ok」を表示\n")
	m.RequestStop()
	if !m.StopRequested() {
		t.Fatal("StopRequested が false")
	}
	if err := m.Run(); !errors.Is(err, ErrStopped) {
		t.Fatalf("err = %v, want ErrStopped", err)
	}
}

// RealSleep の『秒待つ』の間も停止できる（GUI のエディタ実行は RealSleep）。
func TestStopDuringRealSleep(t *testing.T) {
	prog, err := CompileProgram("60秒待つ\n", "stop_realsleep_test.nako3")
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.MaxInstructions = 0
	opts.RealSleep = true
	m := New(prog, runtimeRegistry(), &Collector{}, opts)
	if err := runUntilStopped(t, m); !errors.Is(err, ErrStopped) {
		t.Fatalf("err = %v, want ErrStopped", err)
	}
}

// 外部からの CallFunc（GUI のポンプやイベント相当）も、panic ではなく
// ErrStopped のエラーで戻る。
func TestStopViaExternalCallFunc(t *testing.T) {
	m := newStopTestVM(t, "N=0\n●Fとは\n  ずっと 1 == 1 の間\n    N=N+1\n  ここまで\nここまで\n")
	if err := m.Run(); err != nil {
		t.Fatal(err)
	}
	fn := m.FindFunc("F")
	if fn == nil {
		t.Fatal("F が見つかりません")
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.CallFunc(fn, nil)
		done <- err
	}()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case err := <-done:
			if !errors.Is(err, ErrStopped) {
				t.Fatalf("err = %v, want ErrStopped", err)
			}
			return
		case <-ticker.C:
			m.RequestStop()
		case <-timeout:
			t.Fatal("停止要求を出しても CallFunc が戻りません")
		}
	}
}

// 『秒待つ』の中で発火したコールバックが暴走しても、停止できる。
func TestStopDuringWait(t *testing.T) {
	src := "N=0\nF=関数()\n  ずっと 1 == 1 の間\n    N=N+1\n  ここまで\nここまで\nFを0.01秒毎\n10秒待つ\n"
	m := newStopTestVM(t, src)
	if err := runUntilStopped(t, m); !errors.Is(err, ErrStopped) {
		t.Fatalf("err = %v, want ErrStopped", err)
	}
}

// 待機をまたいで繰り返すメインも、エラー監視に捕まらず停止できる。
func TestStopLoopWithWaitInErrorMonitor(t *testing.T) {
	src := "エラー監視\n  ずっと 1 == 1 の間\n    0.01秒待つ\n  ここまで\nエラーならば\n  「捕捉した」を表示\nここまで\n"
	m := newStopTestVM(t, src)
	if err := runUntilStopped(t, m); !errors.Is(err, ErrStopped) {
		t.Fatalf("err = %v, want ErrStopped", err)
	}
	if got := m.host.(*Collector).Log(); got != "" {
		t.Errorf("エラー監視が停止を捕まえた: %q", got)
	}
}
