package main

import (
	"encoding/json"
	"sync"
)

// buildJob はバックグラウンドで実行する重い処理 (Go言語でビルド、
// フォルダの実行ファイル変換) の状態。同期バインディングで呼ぶと
// WebView の UI が完了まで固まってしまうため、開始とポーリングに
// 分ける (プログラム実行の startNakoFile / pollNakoRun と同じ方式)。
type buildJob struct {
	done   bool
	result string
}

var buildJobs = struct {
	sync.Mutex
	seq  uint64
	jobs map[uint64]*buildJob
}{jobs: make(map[uint64]*buildJob)}

// startBuildJob は fn を goroutine で実行し、ジョブIDを返す。
func startBuildJob(fn func() string) uint64 {
	buildJobs.Lock()
	buildJobs.seq++
	id := buildJobs.seq
	job := &buildJob{}
	buildJobs.jobs[id] = job
	buildJobs.Unlock()
	go func() {
		result := fn()
		buildJobs.Lock()
		job.done = true
		job.result = result
		buildJobs.Unlock()
	}()
	return id
}

// buildJobStatus は pollBuildJob の応答。
type buildJobStatus struct {
	Done   bool   `json:"done"`
	Result string `json:"result,omitempty"`
}

// pollBuildJob はジョブの状態を JSON で返す。完了済みなら結果を
// 返し、ジョブを置き場から消す。未知のIDは完了扱いで空結果。
func pollBuildJob(id uint64) string {
	// job.done / job.result は実行 goroutine が Mutex の内側で書くので、
	// 読み取りも必ず Mutex の内側で行う。
	buildJobs.Lock()
	job, ok := buildJobs.jobs[id]
	st := buildJobStatus{}
	switch {
	case !ok:
		// 未知のIDは完了扱い (ポーリングが終わらない事態を防ぐ)。
		st.Done = true
	case job.done:
		st.Done = true
		st.Result = job.result
		delete(buildJobs.jobs, id)
	}
	buildJobs.Unlock()
	b, _ := json.Marshal(st)
	return string(b)
}
