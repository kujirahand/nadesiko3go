//go:build unix

package nodelib

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Issue #424: FIFO は特殊ファイルとして直接書き込む。
// 一時ファイルも rename も使わないので、読み手に有効な ZIP が流れ、FIFO のまま残る。
// (FIFO は読み手が現れるまで open がブロックするため、実行時は
// go test -timeout で外側から守る前提)
func TestCreateZipFIFOWritesDirectly(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "out.fifo")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatalf("FIFOを作成できません: %v", err)
	}
	src := makeZipInput(t)

	type readResult struct {
		data []byte
		err  error
	}
	done := make(chan readResult, 1)
	go func() {
		f, err := os.Open(fifo)
		if err != nil {
			done <- readResult{err: err}
			return
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		done <- readResult{data: data, err: err}
	}()

	if err := createZip(src, fifo); err != nil {
		t.Fatalf("FIFO への圧縮が失敗しました: %v", err)
	}
	var res readResult
	select {
	case res = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("FIFO の読み手が終了しません")
	}
	if res.err != nil {
		t.Fatal(res.err)
	}
	r, err := zip.NewReader(bytes.NewReader(res.data), int64(len(res.data)))
	if err != nil {
		t.Fatalf("FIFO に流れたデータが ZIP ではありません: %v", err)
	}
	if len(r.File) != 1 || r.File[0].Name != "input.txt" {
		t.Fatalf("エントリが想定と違います: %v", r.File)
	}
	info, err := os.Lstat(fifo)
	if err != nil {
		t.Fatalf("FIFO が残っていません: %v", err)
	}
	if info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("FIFO ではなくなりました: %v", info.Mode())
	}
	assertDirNames(t, dir, []string{"out.fifo"})
}
