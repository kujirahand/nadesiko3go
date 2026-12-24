package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/guilib"
)

func canvasPNG(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
}

// ファイルへ保存してから同じ画像を読み、描画完了後に別形式で保存する。
func TestCanvasImageSampleAndRequests(t *testing.T) {
	code, err := os.ReadFile("ui/samples/18_キャンバス画像描画と保存.nako3")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	first := filepath.Join(dir, "キャンバス.png")
	second := filepath.Join(dir, "キャンバス縮小.jpg")
	source := strings.ReplaceAll(string(code), "キャンバス.png", first)
	source = strings.ReplaceAll(source, "キャンバス縮小.jpg", second)
	session := &guiSession{}
	runID := session.start(runRequest{code: source, filename: "canvas.nako3", windowMode: true})
	collector := newAsyncCollector(session, runID)
	pngData := canvasPNG(t)
	var requests []json.RawMessage
	for i, action := range []string{"save", "image", "save"} {
		status := waitForDialog(t, collector)
		if status.Dialog.Kind != "canvas" {
			t.Fatalf("要求: %#v", status.Dialog)
		}
		var request struct {
			Handle         int
			Action, Source string
			LineWidth      float64
			StrokeColor    string
			Coordinates    []float64
		}
		if err := json.Unmarshal([]byte(status.Dialog.Message), &request); err != nil {
			t.Fatal(err)
		}
		if request.Action != action || request.Handle != []int{1, 2, 2}[i] {
			t.Fatalf("要求%d: %#v", i, request)
		}
		// 要求が届く時点で、先行する作成・描画が必ず画面へ届いている。
		if i == 0 && (len(collector.ops) < 5 || collector.ops[0].Tag != "canvas") {
			t.Fatalf("先行操作: %#v", collector.ops)
		}
		answer := pngData
		if action == "image" {
			if request.LineWidth != 4 || request.StrokeColor != "navy" {
				t.Fatalf("画像枠の設定=%#v", request)
			}
			if request.Source != pngData {
				t.Fatal("保存したPNGが読み込まれていません")
			}
			if len(request.Coordinates) != 4 || request.Coordinates[2] != 160 {
				t.Fatalf("拡大縮小: %#v", request)
			}
			answer = ""
		}
		requests = append(requests, json.RawMessage(status.Dialog.Message))
		if !session.resolveDialog(runID, status.Dialog.ID, answer, true) {
			t.Fatal("要求を解決できません")
		}
	}
	result := waitForAsyncDone(t, collector)
	if result.Result == nil || !result.Result.OK {
		t.Fatalf("実行結果: %#v", result.Result)
	}
	for filename, want := range map[string]string{first: "png", second: "jpeg"} {
		data, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		img, format, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if format != want || img.Bounds().Dx() != 2 {
			t.Fatalf("保存画像: %s %v", format, img.Bounds())
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("画面側の検証にはNode.jsが必要です")
	}
	payload, _ := json.Marshal(requests)
	cmd := exec.Command(node, "testdata/canvas-image-regression.cjs")
	cmd.Stdin = bytes.NewReader(payload)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("画像の橋渡し: %v\n%s", err, output)
	}
}

func TestCanvasImageSaveFormatsAndErrors(t *testing.T) {
	for _, ext := range []string{".png", ".jpg", ".gif", ""} {
		t.Run(ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "画像"+ext)
			code := `絵=[2,2]のキャンバス作成;絵を「` + path + `」にキャンバス画像保存`
			session := &guiSession{}
			id := session.start(runRequest{code: code, filename: "save.nako3", windowMode: true})
			c := newAsyncCollector(session, id)
			status := waitForDialog(t, c)
			session.resolveDialog(id, status.Dialog.ID, canvasPNG(t), true)
			done := waitForAsyncDone(t, c)
			if !done.Result.OK {
				t.Fatal(done.Result.Error)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			_, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			want := "png"
			if ext == ".jpg" {
				want = "jpeg"
			}
			if ext == ".gif" {
				want = "gif"
			}
			if format != want {
				t.Fatalf("形式=%s", format)
			}
		})
	}
	for _, answer := range []struct {
		text     string
		accepted bool
	}{{"壊れた画像", true}, {"キャンバスの取得エラー", false}, {"data:image/png;base64,aW52YWxpZA==", true}} {
		t.Run(answer.text, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "既存.png")
			if err := os.WriteFile(path, []byte("既存の内容"), 0600); err != nil {
				t.Fatal(err)
			}
			session := &guiSession{}
			id := session.start(runRequest{code: `絵=[2,2]のキャンバス作成;絵を「` + path + `」にキャンバス画像保存`, filename: "save.nako3", windowMode: true})
			c := newAsyncCollector(session, id)
			status := waitForDialog(t, c)
			session.resolveDialog(id, status.Dialog.ID, answer.text, answer.accepted)
			done := waitForAsyncDone(t, c)
			if done.Result.OK {
				t.Fatal("失敗すべき要求が成功しました")
			}
			data, _ := os.ReadFile(path)
			if string(data) != "既存の内容" {
				t.Fatal("失敗時に既存ファイルを書き換えました")
			}
		})
	}
}

// イベント内の保存要求も、クリックの実行IDへ応答を返して最後まで進める。
func TestCanvasImageSaveInEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "クリック.png")
	session := &guiSession{}
	initial := session.run(runRequest{code: `絵=[2,2]のキャンバス作成
保存ボタン=「保存」のボタン作成
保存ボタンをクリックした時には
 絵を「` + path + `」にキャンバス画像保存
ここまで`, filename: "canvas.nako3", windowMode: true})
	if !initial.OK {
		t.Fatal(initial.Error)
	}
	event := session.startEvent(initial.RunID, 2, "click", noEvent)
	if event.Error != "" {
		t.Fatal(event.Error)
	}
	collector := newAsyncCollector(session, event.RunID)
	status := waitForDialog(t, collector)
	if status.Dialog.Kind != "canvas" {
		t.Fatalf("要求: %#v", status.Dialog)
	}
	session.resolveDialog(event.RunID, status.Dialog.ID, canvasPNG(t), true)
	result := waitForAsyncDone(t, collector)
	if !result.Result.OK {
		t.Fatal(result.Result.Error)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

// PNGだけが透明を保持し、現行JPEG・GIF保存では透明部分が黒になる仕様を固定する。
func TestCanvasImageSaveTransparency(t *testing.T) {
	var source bytes.Buffer
	if err := png.Encode(&source, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	answer := "data:image/png;base64," + base64.StdEncoding.EncodeToString(source.Bytes())
	for _, ext := range []string{".png", ".jpg", ".gif"} {
		t.Run(ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "透明"+ext)
			session := &guiSession{}
			id := session.start(runRequest{code: `絵=[8,8]のキャンバス作成;絵を「` + path + `」にキャンバス画像保存`, filename: "transparent.nako3", windowMode: true})
			c := newAsyncCollector(session, id)
			request := waitForDialog(t, c)
			session.resolveDialog(id, request.Dialog.ID, answer, true)
			done := waitForAsyncDone(t, c)
			if !done.Result.OK {
				t.Fatal(done.Result.Error)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			r, g, b, a := img.At(4, 4).RGBA()
			if ext == ".png" {
				if a != 0 {
					t.Fatalf("PNGの透明度=%d", a)
				}
			} else if r != 0 || g != 0 || b != 0 || a != 65535 {
				t.Fatalf("保存色=%d,%d,%d,%d", r, g, b, a)
			}
		})
	}
}

// メモリ画像の描画は同じIDを再利用し、変更があった時だけ新しいPNGを送る。
func TestCanvasMemoryImageAndTransforms(t *testing.T) {
	const program = `絵=[80,80]のキャンバス作成
別絵=[80,80]のキャンバス作成
画像ID=[2,2]の画像新規作成
[0,0]を「#FF0000」に画像点設定
絵の[10,20]へキャンバス描画起点設定
絵に[2,3]をキャンバス描画拡大
絵の[10,10,3,4]へキャンバス楕円描画
絵の[[0,0],[6,0],[0,6]]へキャンバス多角形描画
絵に24をキャンバスフォント設定
絵の[5,6]へ「日本語」をキャンバス文字描画
別絵の[1,2]へ「別の絵」をキャンバス文字描画
回数=0
画像更新=関数()
  回数=回数+1
  もし、回数=1ならば
    絵に画像IDを[0,0]でキャンバス画像描画
  ここまで
  もし、回数=2ならば
    別絵に画像IDを[5,5,6,6]でキャンバス画像描画
  ここまで
  もし、回数=3ならば
    [0,0]を「#0000FF」に画像点設定
    絵に画像IDを[2,2]でキャンバス画像描画
    絵をキャンバス消去
    全タイマー停止
  ここまで
ここまで
画像更新を0.02秒毎`
	session := &guiSession{}
	id := session.start(runRequest{code: program, filename: "memory-canvas.nako3", windowMode: true})
	c := newAsyncCollector(session, id)
	var operations []guilib.Operation
	nextDialog := func() AsyncRunStatus {
		until := time.Now().Add(2 * time.Second)
		for time.Now().Before(until) {
			status := c.poll()
			if status.Dialog != nil {
				return status
			}
			if status.Done {
				if status.Result == nil || !status.Result.OK {
					t.Fatalf("実行結果: %#v", status.Result)
				}
				operations = append(operations, c.ops...)
				time.Sleep(25 * time.Millisecond)
				started := session.startPump(id)
				if started.Error != "" {
					t.Fatal(started.Error)
				}
				c = newAsyncCollector(session, started.RunID)
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("タイマーの描画要求がありません")
		return AsyncRunStatus{}
	}
	type requestType struct {
		ImageKey, Revision, Action, Source string
		Coordinates, Transform             []float64
		Handle                             int
	}
	var key, revision string
	var requests []json.RawMessage
	for step, miss := range []bool{true, false, false, true, false} {
		status := nextDialog()
		var req requestType
		if err := json.Unmarshal([]byte(status.Dialog.Message), &req); err != nil {
			t.Fatal(err)
		}
		if req.Action != "memoryImage" || req.ImageKey == "" || req.Revision == "" {
			t.Fatalf("要求 %d: %#v", step, req)
		}
		if step == 0 {
			key, revision = req.ImageKey, req.Revision
		}
		if req.ImageKey != key || (step < 3) != (req.Revision == revision) {
			t.Fatalf("画像のキャッシュ識別子: %#v", req)
		}
		if step == 2 {
			if req.Handle != 2 || req.Transform != nil || !slices.Equal(req.Coordinates, []float64{5, 5, 6, 6}) {
				t.Fatalf("別絵への描画: %#v", req)
			}
		} else if req.Handle != 1 || !slices.Equal(req.Transform, []float64{2, 0, 0, 3, 10, 20}) {
			t.Fatalf("絵の変換: %#v", req)
		}
		answer := ""
		if miss {
			answer = "cache-miss"
		}
		if step == 1 || step == 4 {
			if !strings.HasPrefix(req.Source, "data:image/png;base64,") {
				t.Fatal("PNGが送られていません")
			}
			bytesPNG, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(req.Source, "data:image/png;base64,"))
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(bytesPNG))
			if err != nil {
				t.Fatal(err)
			}
			r, g, b, a := img.At(0, 0).RGBA()
			if a != 65535 || g != 0 || (step == 1 && (r != 65535 || b != 0)) || (step == 4 && (b != 65535 || r != 0)) {
				t.Fatalf("画素の色が不正です: %d %d %d %d", r, g, b, a)
			}
			_, _, _, alpha := img.At(1, 1).RGBA()
			if alpha != 0 {
				t.Fatal("透過が失われました")
			}
		} else if req.Source != "" {
			t.Fatal("キャッシュ確認時に画像を送りました")
		}
		requests = append(requests, json.RawMessage(status.Dialog.Message))
		if !session.resolveDialog(c.runID, status.Dialog.ID, answer, true) {
			t.Fatal("要求の応答に失敗")
		}
	}
	done := waitForAsyncDone(t, c)
	if done.Result == nil || !done.Result.OK {
		t.Fatalf("実行結果: %#v", done.Result)
	}
	var actions []string
	for _, op := range append(operations, c.ops...) {
		if op.Canvas == nil {
			continue
		}
		actions = append(actions, op.Canvas.Action)
		switch op.Canvas.Action {
		case "text":
			if op.Handle == 1 && (op.Canvas.Font != "24px sans-serif" || op.Canvas.Text != "日本語" || op.Canvas.Transform == nil) {
				t.Fatalf("文字の設定: %#v", op.Canvas)
			}
			if op.Handle == 2 && (op.Canvas.Font != "" || op.Canvas.Transform != nil) {
				t.Fatalf("別絵に設定が漏れました: %#v", op.Canvas)
			}
		case "clear":
			if op.Canvas.Transform != nil {
				t.Fatal("消去に変換が適用されました")
			}
		}
	}
	if !slices.Equal(actions, []string{"ellipse", "polygon", "text", "text", "clear"}) {
		t.Fatalf("描画操作=%v", actions)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("画面側の検証にはNode.jsが必要です")
	}
	payload, _ := json.Marshal(requests)
	cmd := exec.Command(node, "testdata/canvas-memory-regression.cjs")
	cmd.Stdin = bytes.NewReader(payload)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("画面側のキャッシュ: %v\n%s", err, output)
	}
}
