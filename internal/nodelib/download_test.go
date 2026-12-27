package nodelib_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// downloadPattern は決定的なテスト用データを返す。
func downloadPattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

// downloadDest は保存先パス（nako3のコードへ埋め込める形）を返す。
func downloadDest(dir, name string) string {
	return filepath.ToSlash(filepath.Join(dir, name))
}

// noTempFiles は dir に保存用の一時ファイルが残っていないことを確かめる。
func noTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".gonako-save-") {
			t.Errorf("一時ファイルが残っています: %s", e.Name())
		}
	}
}

func TestFileDownloadBasic(t *testing.T) {
	want := downloadPattern(10 << 20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(want)
	}))
	defer server.Close()

	dir := t.TempDir()
	dest := downloadDest(dir, "data.bin")
	out := runIn(t, dir, fmt.Sprintf("N = 「%s/」を「%s」へファイルダウンロード\n「サイズ={N}」と表示", server.URL, dest))
	if !strings.Contains(out, fmt.Sprintf("サイズ=%d", len(want))) {
		t.Errorf("出力にバイト数がありません: %q", out)
	}
	got, err := os.ReadFile(filepath.Join(dir, "data.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("保存内容が一致しません (len=%d)", len(got))
	}
	noTempFiles(t, dir)
}

func TestFileDownloadRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/data", http.StatusFound)
	})
	mux.HandleFunc("/data", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("redirected"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	dir := t.TempDir()
	runIn(t, dir, fmt.Sprintf("「%s/start」を「%s」へファイルダウンロード", server.URL, downloadDest(dir, "r.txt")))
	got, err := os.ReadFile(filepath.Join(dir, "r.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "redirected" {
		t.Errorf("保存内容 = %q", got)
	}
}

func TestFileDownloadHTTPError(t *testing.T) {
	for _, code := range []int{404, 500} {
		code := code
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte("error body"))
			}))
			defer server.Close()

			dir := t.TempDir()
			dest := downloadDest(dir, "out.txt")
			_, err := runInResult(t, dir, fmt.Sprintf("「%s/」を「%s」へファイルダウンロード", server.URL, dest))
			if err == nil {
				t.Fatal("エラーになりませんでした")
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", code)) {
				t.Errorf("エラー文面にステータスコードがありません: %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "out.txt")); !os.IsNotExist(statErr) {
				t.Errorf("保存先ファイルが存在します: %v", statErr)
			}

			// 既存ファイルは無傷
			if err := os.WriteFile(filepath.Join(dir, "out.txt"), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := runInResult(t, dir, fmt.Sprintf("「%s/」を「%s」へファイルダウンロード", server.URL, dest)); err == nil {
				t.Fatal("既存ファイルありでエラーになりませんでした")
			}
			got, _ := os.ReadFile(filepath.Join(dir, "out.txt"))
			if string(got) != "old" {
				t.Errorf("既存ファイルが変更されました: %q", got)
			}
			noTempFiles(t, dir)
		})
	}
}

func TestFileDownloadTruncated(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("Hijackerが使えません")
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		// 実際より大きなContent-Lengthを宣言して途中で切断する
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 1000000\r\nConnection: close\r\n\r\n")
		_, _ = buf.Write(downloadPattern(100000))
		_ = buf.Flush()
		_ = conn.Close()
	}))
	defer server.Close()

	dir := t.TempDir()
	dest := downloadDest(dir, "cut.bin")
	code := fmt.Sprintf("「%s/」を「%s」へファイルダウンロード", server.URL, dest)

	if _, err := runInResult(t, dir, code); err == nil {
		t.Fatal("エラーになりませんでした")
	}
	if _, err := os.Stat(filepath.Join(dir, "cut.bin")); !os.IsNotExist(err) {
		t.Errorf("保存先にファイルが残っています: %v", err)
	}
	noTempFiles(t, dir)

	// 既存ファイルは無傷
	if err := os.WriteFile(filepath.Join(dir, "cut.bin"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runInResult(t, dir, code); err == nil {
		t.Fatal("既存ファイルありでエラーになりませんでした")
	}
	got, _ := os.ReadFile(filepath.Join(dir, "cut.bin"))
	if string(got) != "old" {
		t.Errorf("既存ファイルが変更されました: %q", got)
	}
	noTempFiles(t, dir)
}

func TestFileDownloadHeaders(t *testing.T) {
	var mu sync.Mutex
	var gotHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotHeader = r.Header.Get("X-Test")
		mu.Unlock()
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	dir := t.TempDir()
	runIn(t, dir, fmt.Sprintf(`{"headers":{"X-Test":"abc"}}にAJAXオプション設定
「%s/」を「%s」へファイルダウンロード`, server.URL, downloadDest(dir, "h.txt")))
	mu.Lock()
	defer mu.Unlock()
	if gotHeader != "abc" {
		t.Errorf("X-Test = %q, want abc", gotHeader)
	}
}

func TestFileDownloadProgress(t *testing.T) {
	for _, size := range []int{1024, 1 << 20} {
		size := size
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", strconv.Itoa(size))
				_, _ = w.Write(downloadPattern(size))
			}))
			defer server.Close()

			dir := t.TempDir()
			out := runIn(t, dir, fmt.Sprintf(`LAST = -1
TOTAL = -1
CNT = 0
●進捗CB
　LAST = 対象["現在"]
　TOTAL = 対象["件数"]
　CNT = CNT + 1
ここまで
「進捗CB」をファイル処理時
「%s/」を「%s」へファイルダウンロード
「最後={LAST} 件数={TOTAL}」と表示
「回数>0={CNT > 0}」と表示`, server.URL, downloadDest(dir, "p.bin")))
			want := fmt.Sprintf("最後=%d 件数=%d", size, size)
			if !strings.Contains(out, want) {
				t.Errorf("出力 %q に %q がありません", out, want)
			}
			if !strings.Contains(out, "回数>0=true") {
				t.Errorf("コールバックが呼ばれていません: %q", out)
			}
		})
	}
}

func TestFileDownloadForceStop(t *testing.T) {
	size := 1 << 20
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(size))
		_, _ = w.Write(downloadPattern(size))
	}))
	defer server.Close()

	dir := t.TempDir()
	dest := downloadDest(dir, "stop.bin")
	_, err := runInResult(t, dir, fmt.Sprintf(`●停止CB
　ファイル処理強制停止
ここまで
「停止CB」をファイル処理時
「%s/」を「%s」へファイルダウンロード`, server.URL, dest))
	if err == nil {
		t.Fatal("エラーになりませんでした")
	}
	if !strings.Contains(err.Error(), "強制停止") {
		t.Errorf("エラー文面に「強制停止」がありません: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "stop.bin")); !os.IsNotExist(statErr) {
		t.Errorf("保存先ファイルが存在します: %v", statErr)
	}
	noTempFiles(t, dir)
}

func TestFileDownloadForceStopOnComplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1024")
		_, _ = w.Write(downloadPattern(1024))
	}))
	defer server.Close()

	dir := t.TempDir()
	dest := downloadDest(dir, "done.bin")
	code := fmt.Sprintf(`●停止CB
　ファイル処理強制停止
ここまで
「停止CB」をファイル処理時
「%s/」を「%s」へファイルダウンロード`, server.URL, dest)

	// 完了通知で強制停止された場合は保存を確定しない
	_, err := runInResult(t, dir, code)
	if err == nil {
		t.Fatal("エラーになりませんでした")
	}
	if !strings.Contains(err.Error(), "強制停止") {
		t.Errorf("エラー文面に「強制停止」がありません: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "done.bin")); !os.IsNotExist(statErr) {
		t.Errorf("保存先ファイルが存在します: %v", statErr)
	}
	noTempFiles(t, dir)

	// 既存ファイルは無傷
	if err := os.WriteFile(filepath.Join(dir, "done.bin"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runInResult(t, dir, code); err == nil {
		t.Fatal("既存ファイルありでエラーになりませんでした")
	}
	got, _ := os.ReadFile(filepath.Join(dir, "done.bin"))
	if string(got) != "old" {
		t.Errorf("既存ファイルが変更されました: %q", got)
	}
	noTempFiles(t, dir)
}

func TestFileDownloadRedirectStripsHeaders(t *testing.T) {
	var mu sync.Mutex
	var otherHeader, sameHeader string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		otherHeader = r.Header.Get("X-Test")
		mu.Unlock()
		_, _ = w.Write([]byte("other"))
	}))
	defer other.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/cross", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/", http.StatusFound)
	})
	mux.HandleFunc("/same", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/data", http.StatusFound)
	})
	mux.HandleFunc("/data", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sameHeader = r.Header.Get("X-Test")
		mu.Unlock()
		_, _ = w.Write([]byte("same"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	dir := t.TempDir()
	for _, path := range []string{"/cross", "/same"} {
		runIn(t, dir, fmt.Sprintf(`{"headers":{"X-Test":"abc"}}にAJAXオプション設定
「%s%s」を「%s」へファイルダウンロード`, server.URL, path, downloadDest(dir, "r.txt")))
	}
	mu.Lock()
	defer mu.Unlock()
	if otherHeader != "" {
		t.Errorf("別ホストへX-Testが転送されました: %q", otherHeader)
	}
	if sameHeader != "abc" {
		t.Errorf("同一ホストでX-Test = %q, want abc", sameHeader)
	}
}

func TestFileDownloadDuplicateHeadersKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	dir := t.TempDir()
	_, err := runInResult(t, dir, fmt.Sprintf(`{"headers":{"X-A":"1"},"Headers":{"X-B":"2"}}にAJAXオプション設定
「%s/」を「%s」へファイルダウンロード`, server.URL, downloadDest(dir, "d.txt")))
	if err == nil {
		t.Fatal("エラーになりませんでした")
	}
	if !strings.Contains(err.Error(), "重複") {
		t.Errorf("エラー文面に「重複」がありません: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "d.txt")); !os.IsNotExist(statErr) {
		t.Errorf("保存先ファイルが存在します: %v", statErr)
	}
}

func TestFileDownloadInvalidScheme(t *testing.T) {
	dir := t.TempDir()
	_, err := runInResult(t, dir, fmt.Sprintf("「ftp://example.invalid/a.txt」を「%s」へファイルダウンロード", downloadDest(dir, "f.txt")))
	if err == nil {
		t.Fatal("エラーになりませんでした")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "f.txt")); !os.IsNotExist(statErr) {
		t.Errorf("ファイルが作られています: %v", statErr)
	}
}
