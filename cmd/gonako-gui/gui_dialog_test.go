package main

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// タイムアウトと応答／外部打ち切りの競合で、先に決まった結果を優先する。
// 実際のタイマーの分岐に依存せず、abandonDialog を直接呼び出して決着を比較する。
func TestGUIAbandonDialogKeepsSettlement(t *testing.T) {
	for _, tc := range []struct {
		name   string
		settle func(*guiAsyncRun) bool
		want   dialogAnswer
		ok     bool
	}{
		{"応答", func(r *guiAsyncRun) bool { return r.resolve(1, "答え", true) }, dialogAnswer{text: "答え", accepted: true}, true},
		{"利用者キャンセル", func(r *guiAsyncRun) bool { return r.resolve(1, "", false) }, dialogAnswer{}, true},
		{"外部打ち切り", (*guiAsyncRun).cancelDialog, dialogAnswer{err: errDialogCanceled}, true},
		{"タイムアウト", nil, dialogAnswer{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := &guiAsyncRun{}
			answer := make(chan dialogAnswer, 1)
			if err := state.registerDialog(&DialogRequest{ID: 1}, answer); err != nil {
				t.Fatal(err)
			}
			if tc.settle != nil && !tc.settle(state) {
				t.Fatal("待機を決着できなかった")
			}
			result, ok := state.abandonDialog(1, answer)
			if ok != tc.ok || result != tc.want {
				t.Fatalf("決着 = (%+v, %v), want (%+v, %v)", result, ok, tc.want, tc.ok)
			}
			if state.status().Dialog != nil || state.resolve(1, "遅い応答", true) || state.cancelDialog() {
				t.Fatal("決着後も古い登録が残っている")
			}
			if len(answer) != 0 {
				t.Fatal("決着が二重送信された")
			}
		})
	}
}

// セッション側でも、応答・打ち切り・タイムアウトの3者が競合したら
// 決着できるのは1つだけ。繰り返して -race でも調べる。
func TestGUIResolveCancelTimeoutRace(t *testing.T) {
	for i := 0; i < 200; i++ {
		state := &guiAsyncRun{}
		answer := make(chan dialogAnswer, 1)
		if err := state.registerDialog(&DialogRequest{ID: 1}, answer); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var resolved, canceled, settled bool
		var result dialogAnswer
		wg.Add(3)
		go func() {
			defer wg.Done()
			<-start
			resolved = state.resolve(1, "ok", true)
		}()
		go func() {
			defer wg.Done()
			<-start
			canceled = state.cancelDialog()
		}()
		go func() {
			defer wg.Done()
			<-start
			result, settled = state.abandonDialog(1, answer)
		}()
		close(start)
		wg.Wait()
		switch {
		case resolved && !canceled && settled:
			if result != (dialogAnswer{text: "ok", accepted: true}) {
				t.Fatalf("応答が失われた: %+v", result)
			}
		case canceled && !resolved && settled:
			if result != (dialogAnswer{err: errDialogCanceled}) {
				t.Fatalf("打ち切りが失われた: %+v", result)
			}
		case !resolved && !canceled && !settled:
			if result != (dialogAnswer{}) {
				t.Fatalf("タイムアウトの結果が異なる: %+v", result)
			}
		default:
			t.Fatalf("決着が一意でない: resolve=%v cancel=%v settled=%v", resolved, canceled, settled)
		}
		if state.status().Dialog != nil || len(answer) != 0 {
			t.Fatal("競合後に待機または未読の応答が残っている")
		}
	}
}

// 応答の遅延で、次のダイアログに前の ID の応答を渡してはいけない。
// 利用者のキャンセルは外部打ち切りと異なり、非エラーで戻る。
func TestGUICanceledDialogRejectsStaleAnswer(t *testing.T) {
	state := &guiAsyncRun{}
	show := func() <-chan dialogAnswer {
		done := make(chan dialogAnswer, 1)
		go func() {
			text, accepted, err := state.showDialog("prompt", "入力")
			done <- dialogAnswer{text: text, accepted: accepted, err: err}
		}()
		return done
	}
	firstDone := show()
	first := waitForStateDialog(t, state)
	if !state.cancelDialog() {
		t.Fatal("最初の待機を打ち切れなかった")
	}
	select {
	case got := <-firstDone:
		if !errors.Is(got.err, errDialogCanceled) || got.accepted || got.text != "" {
			t.Fatalf("打ち切りの結果 = %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("打ち切り後も showDialog が戻らない")
	}
	nextDone := show()
	next := waitForStateDialog(t, state)
	if first.ID == next.ID || state.resolve(first.ID, "古い回答", true) {
		t.Fatal("古い ID の応答が有効になった")
	}
	if !state.resolve(next.ID, "", false) {
		t.Fatal("利用者のキャンセルを届けられなかった")
	}
	select {
	case got := <-nextDone:
		if got != (dialogAnswer{}) {
			t.Fatalf("利用者のキャンセルの結果 = %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("利用者のキャンセル後も showDialog が戻らない")
	}
}
