package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// 同期APIの戻り値と非同期ジョブの結果が同一であることを確認する。
func awaitBuildResult(t *testing.T, id uint64) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var st buildJobStatus
		if err := json.Unmarshal([]byte(pollBuildJob(id)), &st); err != nil {
			t.Fatal(err)
		}
		if st.Done {
			return st.Result
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("ジョブが完了しない")
	return ""
}

func TestBuildBindingsShareFolderResult(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "missing")
	entry := filepath.Join(folder, "main.nako3")
	out := filepath.Join(t.TempDir(), "out")
	want := marshalJSON(BuildResult{Error: "フォルダ『" + folder + "』が見つかりません"})
	if got := buildAppFromFolderJSON(folder, entry, out, "App"); got != want {
		t.Fatalf("同期 = %s, want %s", got, want)
	}
	if got := awaitBuildResult(t, startBuildAppFromFolder(folder, entry, out, "App")); got != want {
		t.Fatalf("非同期 = %s, want %s", got, want)
	}
}

func TestBuildBindingsShareGoResult(t *testing.T) {
	defer swapLookPath(t, nil)()
	source := filepath.Join(t.TempDir(), "main.nako3")
	out := filepath.Join(t.TempDir(), "out")
	for _, gui := range []bool{false, true} {
		missing := []string{"Go言語（goコマンド）"}
		if gui {
			missing = append(missing, "Cコンパイラ（gcc / clang など）")
		}
		want := marshalJSON(buildWithGo(source, out, gui))
		var result GoBuildResult
		if err := json.Unmarshal([]byte(want), &result); err != nil {
			t.Fatal(err)
		}
		if result.OK || result.GUI != gui || len(result.Missing) != len(missing) {
			t.Fatalf("予期しない結果: %+v", result)
		}
		for i, tool := range missing {
			if result.Missing[i] != tool {
				t.Fatalf("missing = %v, want %v", result.Missing, missing)
			}
		}
		if got := buildWithGoJSON(source, out, gui); got != want {
			t.Fatalf("同期 (GUI=%v) = %s, want %s", gui, got, want)
		}
		if got := awaitBuildResult(t, startBuildWithGo(source, out, gui)); got != want {
			t.Fatalf("非同期 (GUI=%v) = %s, want %s", gui, got, want)
		}
	}
}
