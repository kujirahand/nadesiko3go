package main

import (
	"encoding/json"
	"testing"
	"time"
)

// TestBuildJobLifecycle は、バックグラウンドジョブの開始→実行中→
// 完了 (結果つき) の流れと、完了後に置き場から消えることを確かめる。
func TestBuildJobLifecycle(t *testing.T) {
	release := make(chan struct{})
	id := startBuildJob(func() string {
		<-release
		return `{"ok":true}`
	})

	var st buildJobStatus
	if err := json.Unmarshal([]byte(pollBuildJob(id)), &st); err != nil {
		t.Fatal(err)
	}
	if st.Done {
		t.Fatal("実行中なのに done になった")
	}

	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := json.Unmarshal([]byte(pollBuildJob(id)), &st); err != nil {
			t.Fatal(err)
		}
		if st.Done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ジョブが完了しない")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.Result != `{"ok":true}` {
		t.Errorf("result = %q, want %q", st.Result, `{"ok":true}`)
	}

	// 完了を1回返したら置き場から消え、次は未知IDと同じ扱いになる。
	buildJobs.Lock()
	_, remains := buildJobs.jobs[id]
	buildJobs.Unlock()
	if remains {
		t.Error("完了済みジョブが置き場に残っている")
	}
	var again buildJobStatus
	if err := json.Unmarshal([]byte(pollBuildJob(id)), &again); err != nil {
		t.Fatal(err)
	}
	if !again.Done || again.Result != "" {
		t.Errorf("完了後の再ポーリング = %+v, want done=true, result=\"\"", again)
	}
}

// TestBuildJobConcurrentPoll は、同じジョブを複数 goroutine から
// ポーリングしても競合せず、結果を受け取れるのが1回だけであることを
// 確かめる (-race で実行してデータ競合も検出する)。
func TestBuildJobConcurrentPoll(t *testing.T) {
	id := startBuildJob(func() string {
		time.Sleep(20 * time.Millisecond)
		return "result-597"
	})
	results := make(chan string, 8)
	for i := 0; i < 8; i++ {
		go func() {
			for {
				var st buildJobStatus
				if err := json.Unmarshal([]byte(pollBuildJob(id)), &st); err != nil {
					results <- "error: " + err.Error()
					return
				}
				if st.Done {
					results <- st.Result
					return
				}
				time.Sleep(2 * time.Millisecond)
			}
		}()
	}
	gotResult := 0
	for i := 0; i < 8; i++ {
		select {
		case r := <-results:
			if r == "result-597" {
				gotResult++
			} else if r != "" {
				t.Errorf("予期しない結果 %q", r)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("ポーリングが終わらない")
		}
	}
	if gotResult != 1 {
		t.Errorf("結果を受け取ったのは %d 回, want 1回だけ", gotResult)
	}
}

// TestPollBuildJobUnknown は、未知のIDが完了扱い (空結果) になることを
// 確かめる。ポーリング側が無限ループにならないための仕様。
func TestPollBuildJobUnknown(t *testing.T) {
	var st buildJobStatus
	if err := json.Unmarshal([]byte(pollBuildJob(999999)), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Done || st.Result != "" {
		t.Errorf("未知ID = %+v, want done=true, result=\"\"", st)
	}
}
