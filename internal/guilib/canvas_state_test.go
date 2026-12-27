package guilib

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

// canvasStateEnv はキャンバス状態の命令を呼ぶテスト用の補助。
type canvasStateEnv struct {
	t *testing.T
	p *Plugin
}

func newCanvasStateEnv(t *testing.T) *canvasStateEnv {
	return &canvasStateEnv{t: t, p: New()}
}

func (e *canvasStateEnv) canvas() value.Value {
	return value.Number(float64(e.p.screen.create("canvas", "", "", "", 0)))
}

func csNums(nums ...float64) value.Value {
	vals := make([]value.Value, len(nums))
	for i, n := range nums {
		vals[i] = value.Number(n)
	}
	return value.ArrayValue(value.NewArray(vals...))
}

func (e *canvasStateEnv) call(name string, h value.Value, args ...value.Value) error {
	e.t.Helper()
	_, err := e.p.Impls()[name](nil, append([]value.Value{h}, args...))
	return err
}

func (e *canvasStateEnv) must(name string, h value.Value, args ...value.Value) {
	e.t.Helper()
	if err := e.call(name, h, args...); err != nil {
		e.t.Fatalf("%s: %v", name, err)
	}
}

// setStyle は変換・線色・線太・塗色・フォントを一括で設定する。
func (e *canvasStateEnv) setStyle(h value.Value, tx float64, stroke string, width float64, fill, font string) {
	e.t.Helper()
	e.must("キャンバス描画変換マトリクス設定", h, csNums(1, 0, 0, 1, tx, 0))
	e.must("キャンバス線色設定", h, value.String(stroke))
	e.must("キャンバス線太設定", h, value.Number(width))
	e.must("キャンバス塗色設定", h, value.String(fill))
	e.must("キャンバスフォント設定", h, value.String(font))
}

// draw は線を描画し、その時点の CanvasDrawing を返す。
func (e *canvasStateEnv) draw(h value.Value) *CanvasDrawing {
	e.t.Helper()
	e.must("キャンバス線描画", h, csNums(0, 0, 1, 2))
	ops := e.p.screen.operations
	return ops[len(ops)-1].Canvas
}

func (e *canvasStateEnv) expect(h value.Value, tx float64, stroke string, width float64, fill, font string) {
	e.t.Helper()
	d := e.draw(h)
	if d.Transform == nil || d.Transform[4] != tx {
		e.t.Fatalf("Transform: %v (期待 tx=%v)", d.Transform, tx)
	}
	if d.StrokeColor != stroke || d.LineWidth != width || d.FillColor != fill || d.Font != font {
		e.t.Fatalf("状態: %q %v %q %q (期待 %q %v %q %q)",
			d.StrokeColor, d.LineWidth, d.FillColor, d.Font, stroke, width, fill, font)
	}
}

func TestCanvasStateSaveRestore(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	e.setStyle(h, 10, "#ff0000", 3, "#00ff00", "12px serif")
	e.must("キャンバス状態保存", h)
	e.setStyle(h, 99, "#0000ff", 7, "#ffff00", "30px mono")
	e.expect(h, 99, "#0000ff", 7, "#ffff00", "30px mono")
	e.must("キャンバス状態復元", h)
	e.expect(h, 10, "#ff0000", 3, "#00ff00", "12px serif")
}

func TestCanvasStateSnapshotNotShared(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	e.must("キャンバス描画変換マトリクス設定", h, csNums(1, 0, 0, 1, 10, 0))
	e.must("キャンバス状態保存", h)
	node := e.p.screen.nodes[int(mustHandle(t, h))]
	saved := node.canvasStateStack[0].transform
	if saved == node.canvasTransform {
		t.Fatal("保存した行列がnodeのポインタと共有されています")
	}
	// 保存後に現在の行列を変更しても、スナップショットは変わらない。
	node.canvasTransform[4] = 555
	e.must("キャンバス描画回転", h, value.Number(90))
	if saved[4] != 10 || node.canvasStateStack[0].transform[4] != 10 {
		t.Fatalf("スナップショットが書き換わりました: %v", node.canvasStateStack[0].transform)
	}
	// 復元後に変更しても、スタックから外れた値と共有していないこと。
	e.must("キャンバス状態復元", h)
	restored := node.canvasTransform
	if restored[4] != 10 {
		t.Fatalf("復元値: %v", restored)
	}
	*restored = canvasMatrix{1, 0, 0, 1, 0, 0}
	if saved[4] != 10 {
		t.Fatal("復元した行列がスナップショットと共有されています")
	}
}

func TestCanvasStateNested(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	e.setStyle(h, 1, "#111111", 1, "#aaaaaa", "10px a")
	e.must("キャンバス状態保存", h)
	e.setStyle(h, 2, "#222222", 2, "#bbbbbb", "20px b")
	e.must("キャンバス状態保存", h)
	e.setStyle(h, 3, "#333333", 3, "#cccccc", "30px c")
	e.must("キャンバス状態復元", h)
	e.expect(h, 2, "#222222", 2, "#bbbbbb", "20px b")
	e.must("キャンバス状態復元", h)
	e.expect(h, 1, "#111111", 1, "#aaaaaa", "10px a")
	// 使い切った後に状態を変えて復元しても、変えた状態のまま。
	e.setStyle(h, 4, "#444444", 4, "#dddddd", "40px d")
	e.must("キャンバス状態復元", h)
	e.expect(h, 4, "#444444", 4, "#dddddd", "40px d")
}

func TestCanvasStateRestoresAllMatrixElements(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	e.must("キャンバス描画変換マトリクス設定", h, csNums(2, 3, 4, 5, 6, 7))
	e.must("キャンバス状態保存", h)
	e.must("キャンバス描画変換マトリクス設定", h, csNums(9, 8, 7, 6, 5, 4))
	e.must("キャンバス状態復元", h)
	d := e.draw(h)
	want := canvasMatrix{2, 3, 4, 5, 6, 7}
	if d.Transform == nil || *d.Transform != want {
		t.Fatalf("Transform: %v (期待 %v)", d.Transform, want)
	}
}

func TestCanvasStateRestoreToInitialState(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	node := e.p.screen.nodes[int(mustHandle(t, h))]
	// 描画結果ではデフォルト変換と区別できないので、ノード内部を直接見る。
	e.must("キャンバス状態保存", h)
	e.setStyle(h, 7, "#123456", 6, "#654321", "9px z")
	e.must("キャンバス状態復元", h)
	if node.canvasTransform != nil {
		t.Fatalf("canvasTransform: %v (期待 nil)", node.canvasTransform)
	}
	if node.strokeWidth != 0 || node.strokeColor != "" || node.fillColor != "" || node.canvasFont != "" {
		t.Fatalf("初期状態へ戻りませんでした: %v %q %q %q",
			node.strokeWidth, node.strokeColor, node.fillColor, node.canvasFont)
	}
	if len(node.canvasStateStack) != 0 {
		t.Fatalf("スタックが空になっていません: %d", len(node.canvasStateStack))
	}
}

func TestCanvasStateSurvivesClear(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	e.setStyle(h, 10, "#ff0000", 3, "#00ff00", "12px serif")
	e.must("キャンバス状態保存", h)
	e.setStyle(h, 99, "#0000ff", 7, "#ffff00", "30px mono")
	e.must("キャンバス消去", h)
	e.must("キャンバス状態復元", h)
	e.expect(h, 10, "#ff0000", 3, "#00ff00", "12px serif")
}

func TestCanvasStateAddsNoOperations(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	before := len(e.p.screen.operations)
	e.must("キャンバス状態保存", h)
	e.must("キャンバス状態復元", h)
	e.must("キャンバス状態復元", h)
	if after := len(e.p.screen.operations); after != before {
		t.Fatalf("保存・復元が描画操作を追加しました: %d -> %d", before, after)
	}
}

func TestCanvasStateReflectedInImageRequest(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	e.setStyle(h, 10, "#ff0000", 3, "#00ff00", "12px serif")
	e.must("キャンバス状態保存", h)
	e.setStyle(h, 99, "#0000ff", 7, "#ffff00", "30px mono")
	e.must("キャンバス状態復元", h)
	// prepareCanvasRequest はGUIコンテキストなしで呼べる。
	req, err := e.p.prepareCanvasRequest("テスト", h, canvasImageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if req.Transform == nil || req.Transform[4] != 10 || req.LineWidth != 3 || req.StrokeColor != "#ff0000" {
		t.Fatalf("画像リクエスト: %v %v %q (期待 tx=10 3 #ff0000)", req.Transform, req.LineWidth, req.StrokeColor)
	}
}

func TestCanvasStateRestoreEmptyStack(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	e.setStyle(h, 5, "#123456", 4, "#654321", "15px x")
	if err := e.call("キャンバス状態復元", h); err != nil {
		t.Fatalf("空スタックの復元でエラー: %v", err)
	}
	e.expect(h, 5, "#123456", 4, "#654321", "15px x")
	// 空スタックの復元の後に状態を変えても、再度の復元で変わらない。
	e.setStyle(h, 6, "#abcdef", 2, "#fedcba", "20px y")
	e.must("キャンバス状態復元", h)
	e.expect(h, 6, "#abcdef", 2, "#fedcba", "20px y")
}

func TestCanvasStateRestoreWithoutTransform(t *testing.T) {
	e := newCanvasStateEnv(t)
	h := e.canvas()
	e.must("キャンバス状態保存", h)
	e.must("キャンバス描画変換マトリクス設定", h, csNums(1, 0, 0, 1, 8, 0))
	e.must("キャンバス状態復元", h)
	if d := e.draw(h); d.Transform != nil {
		t.Fatalf("変換なしの状態へ戻りませんでした: %v", d.Transform)
	}
}

func TestCanvasStateIndependentPerCanvas(t *testing.T) {
	e := newCanvasStateEnv(t)
	a, b := e.canvas(), e.canvas()
	e.setStyle(a, 1, "#aa0000", 1, "#aa1111", "10px a")
	e.setStyle(b, 2, "#bb0000", 2, "#bb1111", "20px b")
	e.must("キャンバス状態保存", a)
	e.must("キャンバス状態保存", b)
	e.setStyle(a, 11, "#ff0000", 9, "#ff1111", "90px a")
	e.setStyle(b, 22, "#00ff00", 8, "#11ff11", "80px b")
	// aの復元はbに影響せず、bのスタックも減らない。
	e.must("キャンバス状態復元", a)
	e.expect(a, 1, "#aa0000", 1, "#aa1111", "10px a")
	e.expect(b, 22, "#00ff00", 8, "#11ff11", "80px b")
	e.must("キャンバス状態復元", b)
	e.expect(b, 2, "#bb0000", 2, "#bb1111", "20px b")
	// aのスタックは空なので、もう一度復元しても状態は変わらない。
	e.must("キャンバス状態復元", a)
	e.expect(a, 1, "#aa0000", 1, "#aa1111", "10px a")
	// スタックを使い切った後に状態を変えても、復元は現在の状態を変えない。
	e.setStyle(a, 33, "#0000ff", 5, "#ffff00", "50px a")
	e.must("キャンバス状態復元", a)
	e.expect(a, 33, "#0000ff", 5, "#ffff00", "50px a")
}

func TestCanvasStateRequiresCanvas(t *testing.T) {
	e := newCanvasStateEnv(t)
	div := value.Number(float64(e.p.screen.create("div", "", "", "", 0)))
	for _, name := range []string{"キャンバス状態保存", "キャンバス状態復元"} {
		if err := e.call(name, div); err == nil {
			t.Fatalf("canvas以外のハンドルを受理しました: %s", name)
		}
	}
}

func mustHandle(t *testing.T, v value.Value) float64 {
	t.Helper()
	n, ok := v.Number()
	if !ok {
		t.Fatal("ハンドルが数値ではありません")
	}
	return n
}
