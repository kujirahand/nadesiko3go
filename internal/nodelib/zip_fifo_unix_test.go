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
// 読み手 goroutine 内で通常の open をすると、createZip の O_RDWR が先に完了して
// 書き終える競合があるため、読み端を先に開いてから createZip を呼ぶ。
// 読み端は O_NONBLOCK で開く（書き手がなくても即座に成功する）。ただし
// 書き手が1つもない状態で読み始めると即 EOF になってしまうため、ダミーの
// 書き端も先に開いて保持し、createZip の書き込みが終わってから閉じる。
// これで読み手は「データ→書き手がすべて閉じる→EOF」の順序を必ず観測できる。
func TestCreateZipFIFOWritesDirectly(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "out.fifo")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatalf("FIFOを作成できません: %v", err)
	}
	src := makeZipInput(t)

	f, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("FIFO の読み端を開けません: %v", err)
	}
	// 読み端が開いているので、書き端の O_NONBLOCK オープンも即座に成功する。
	dummy, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		f.Close()
		t.Fatalf("FIFO のダミー書き端を開けません: %v", err)
	}
	// O_NONBLOCK は開くときを待たせないためだけに使う。macOS の Go は FIFO を
	// ポーラー (kqueue) に載せないので、非ブロッキングのまま読むと、データが
	// まだ無いときに EAGAIN (resource temporarily unavailable) がそのまま返る。
	// 読む前にブロッキングへ戻し、データか EOF が来るまで待つようにする。
	if err := syscall.SetNonblock(int(f.Fd()), false); err != nil {
		dummy.Close()
		f.Close()
		t.Fatalf("FIFO の読み端をブロッキングにできません: %v", err)
	}

	type readResult struct {
		data []byte
		err  error
	}
	done := make(chan readResult, 1)
	go func() {
		defer f.Close()
		data, err := io.ReadAll(f)
		done <- readResult{data: data, err: err}
	}()

	createErr := createZip(src, fifo)
	// createZip 自身の書き端は閉じられている。ダミーを閉じると読み手が EOF を観測できる。
	if err := dummy.Close(); err != nil && createErr == nil {
		createErr = err
	}
	if createErr != nil {
		t.Fatalf("FIFO への圧縮が失敗しました: %v", createErr)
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
