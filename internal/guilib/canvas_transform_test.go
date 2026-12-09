package guilib

import (
	"math"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

func TestCanvasTransformOrderAndValidation(t *testing.T) {
	p := New()
	screen := p.screen
	h := value.Number(float64(screen.create("canvas", "", "", "", 0)))
	a := func(nums ...float64) value.Value {
		vals := make([]value.Value, len(nums))
		for i, n := range nums {
			vals[i] = value.Number(n)
		}
		return value.ArrayValue(value.NewArray(vals...))
	}
	invoke := func(name string, arg value.Value) error {
		_, err := p.Impls()[name](nil, []value.Value{h, arg})
		return err
	}
	for _, step := range []struct {
		name string
		arg  value.Value
	}{
		{"キャンバス描画変換マトリクス設定", a(1, 0, 0, 1, 10, 20)},
		{"キャンバス描画回転", value.Number(90)},
		{"キャンバス描画変換マトリクス追加", a(1, 0, 0, 1, 3, 4)},
		{"キャンバス線描画", a(0, 0, 1, 2)},
		{"キャンバス描画変換マトリクス設定", a(1, 0, 0, 1, 0, 0)},
		{"キャンバス線描画", a(0, 0, 1, 2)},
	} {
		if err := invoke(step.name, step.arg); err != nil {
			t.Fatal(err)
		}
	}
	var drawings []*CanvasDrawing
	for _, op := range screen.operations {
		if op.Canvas != nil {
			drawings = append(drawings, op.Canvas)
		}
	}
	if len(drawings) != 2 {
		t.Fatalf("描画数: %d", len(drawings))
	}
	// 回転後に右から平行移動を掛けるため、(3,4) は (-4,3) に回転する。
	for i, n := range (canvasMatrix{0, 1, -1, 0, 6, 23}) {
		if math.Abs((*drawings[0].Transform)[i]-n) > 1e-12 {
			t.Fatalf("行列: %v", drawings[0].Transform)
		}
	}
	if *drawings[1].Transform != identityCanvasMatrix {
		t.Fatal("変換をリセットできませんでした")
	}

	for _, bad := range []struct {
		name string
		arg  value.Value
	}{
		{"キャンバス描画起点設定", a(1)},
		{"キャンバス描画回転", value.Number(math.Inf(1))},
		{"キャンバス描画変換マトリクス追加", a(1, 0, 0, 1, 0, math.NaN())},
		{"キャンバス楕円描画", a(1, 2, -3, 4)},
		{"キャンバス多角形描画", value.ArrayValue(value.NewArray(a(1, 2), a(3, 4), a(5)))},
		{"キャンバスフォント設定", value.Number(0)},
	} {
		if err := invoke(bad.name, bad.arg); err == nil {
			t.Fatalf("不正な引数を受理しました: %s", bad.name)
		}
	}
}
