package main

import (
	"testing"
	"time"
)

// #590 停止ボタン (stopRun) のセッション側テスト。
// エディタ実行を模して noInstructionLimit を有効にしたセッションで確かめる。

func waitForRunDone(t *testing.T, session *guiSession, runID uint64) AsyncRunStatus {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		status := session.poll(runID)
		if status.Done {
			return status
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("run %d が終わりません", runID)
	return AsyncRunStatus{}
}

const stopTestInfiniteLoop = "N=0\nずっと 1 == 1 の間\n  N=N+1\nここまで\n"

func TestGUIStopRunInterruptsInfiniteLoop(t *testing.T) {
	session := &guiSession{noInstructionLimit: true}
	runID := session.start(runRequest{code: stopTestInfiniteLoop, filename: "stop.nako3"})
	time.Sleep(100 * time.Millisecond) // 実行が始まるまで待つ
	if status := session.poll(runID); status.Done {
		t.Fatalf("無限ループが勝手に終わりました: %#v", status)
	}
	if !session.stopRun(runID) {
		t.Fatal("stopRun が false を返しました")
	}
	status := waitForRunDone(t, session, runID)
	if status.Result == nil || !status.Result.Stopped {
		t.Fatalf("result = %#v, want Stopped", status.Result)
	}
	if status.Result.Error != "" {
		t.Fatalf("停止はエラー扱いにしない: %q", status.Result.Error)
	}
}

func TestGUIStopRunDuringDialog(t *testing.T) {
	session := &guiSession{noInstructionLimit: true}
	runID := session.start(runRequest{code: "A=「数値を入力」と尋ねる\n", filename: "stop-dialog.nako3"})
	// ダイアログが出るまで待つ
	deadline := time.Now().Add(10 * time.Second)
	for {
		status := session.poll(runID)
		if status.Dialog != nil {
			break
		}
		if status.Done {
			t.Fatalf("ダイアログ前に終わりました: %#v", status)
		}
		if time.Now().After(deadline) {
			t.Fatal("ダイアログが出ません")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !session.stopRun(runID) {
		t.Fatal("stopRun が false を返しました")
	}
	status := waitForRunDone(t, session, runID)
	if status.Result == nil || !status.Result.Stopped {
		t.Fatalf("result = %#v, want Stopped", status.Result)
	}
}

// 暴走した実行があっても、新しい実行がそれを止めて始められる (#590 レビュー高)。
func TestGUINewRunSupersedesRunawayRun(t *testing.T) {
	session := &guiSession{noInstructionLimit: true}
	first := session.start(runRequest{code: stopTestInfiniteLoop, filename: "stop-first.nako3"})
	time.Sleep(100 * time.Millisecond)
	second := session.start(runRequest{code: "「ok」を表示\n", filename: "stop-second.nako3"})
	status := waitForRunDone(t, session, second)
	if status.Result == nil || !status.Result.OK || status.Result.Stopped {
		t.Fatalf("second result = %#v, want OK", status.Result)
	}
	firstStatus := waitForRunDone(t, session, first)
	if firstStatus.Result == nil || !firstStatus.Result.Stopped {
		t.Fatalf("first result = %#v, want Stopped", firstStatus.Result)
	}
}

// まだVMが作られていない実行への停止要求は、作られた直後に反映される。
func TestGUIStopRunBeforeVMCreated(t *testing.T) {
	session := &guiSession{noInstructionLimit: true}
	first := session.start(runRequest{code: stopTestInfiniteLoop, filename: "stop-first.nako3"})
	time.Sleep(100 * time.Millisecond)
	// first が execMu を握っているので、second はVM未作成のまま待つ
	second := session.start(runRequest{code: stopTestInfiniteLoop, filename: "stop-second.nako3"})
	if !session.stopRun(second) {
		t.Fatal("stopRun (pending) が false を返しました")
	}
	status := waitForRunDone(t, session, second)
	if status.Result == nil || !status.Result.Stopped {
		t.Fatalf("second result = %#v, want Stopped", status.Result)
	}
	_ = waitForRunDone(t, session, first)
}
