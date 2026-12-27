package guilib

import (
	"fmt"
	"math"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// CanvasDrawing はWebView上のcanvasへ送る描画操作。画像ライブラリの画像とは独立する。
type CanvasDrawing struct {
	Text             string        `json:"text,omitempty"`
	Font             string        `json:"font,omitempty"`
	Transform        *canvasMatrix `json:"transform,omitempty"`
	Counterclockwise bool          `json:"counterclockwise,omitempty"`
	StrokeColor      string        `json:"strokeColor,omitempty"`
	LineWidth        float64       `json:"lineWidth,omitempty"`
	Action           string        `json:"action"`
	Coordinates      []float64     `json:"coordinates,omitempty"`
	FillColor        string        `json:"fillColor,omitempty"`
}

func (p *Plugin) canvasDraw(name, action string, count int) stdlib.Impl {
	return func(_ stdlib.Context, args []value.Value) (value.Value, error) {
		h, err := handleValue(stdlib.Arg(args, 0))
		if err != nil {
			return value.Undefined(), err
		}
		drawing := &CanvasDrawing{Action: action}
		switch action {
		case "ellipse":
			a, ok := stdlib.Arg(args, 1).Array()
			if !ok || a == nil || (a.Len() != 4 && a.Len() != 7 && a.Len() != 8) {
				return value.Undefined(), fmt.Errorf("『%s』の座標は4、7、または8要素の配列にしてください。", name)
			}
			n := min(a.Len(), 7)
			drawing.Coordinates, err = canvasNumbers(name, a, n)
			if err != nil {
				return value.Undefined(), err
			}
			if drawing.Coordinates[2] < 0 || drawing.Coordinates[3] < 0 {
				return value.Undefined(), fmt.Errorf("『%s』の半径は0以上にしてください。", name)
			}
			if n == 4 {
				drawing.Coordinates = append(drawing.Coordinates, 0, 0, 2*math.Pi)
			}
			if a.Len() == 8 {
				drawing.Counterclockwise = value.ToBool(a.Get(7))
			}
		case "polygon":
			points, ok := stdlib.Arg(args, 1).Array()
			if !ok || points == nil || points.Len() < 3 {
				return value.Undefined(), fmt.Errorf("『%s』には3点以上の座標配列を指定してください。", name)
			}
			for i := 0; i < points.Len(); i++ {
				pair, _ := points.Get(i).Array()
				xy, err := canvasExactNumbers(name, pair, 2)
				if err != nil {
					return value.Undefined(), err
				}
				drawing.Coordinates = append(drawing.Coordinates, xy...)
			}
		default:
			if count > 0 {
				coords, _ := stdlib.Arg(args, 1).Array()
				drawing.Coordinates, err = canvasExactNumbers(name, coords, count)
				if err != nil {
					return value.Undefined(), err
				}
				for i, n := range drawing.Coordinates {
					if (action == "rect" && i >= 2 || action == "circle" && i == 2) && n < 0 {
						return value.Undefined(), fmt.Errorf("『%s』の幅・高さ・半径には0以上を指定してください。", name)
					}
				}
			}
			if action == "text" {
				drawing.Text = value.ToString(stdlib.Arg(args, 2))
			}
		}

		p.screen.mu.Lock()
		defer p.screen.mu.Unlock()
		node, err := p.screen.node(h, name)
		if err != nil {
			return value.Undefined(), err
		}
		if node.tag != "canvas" {
			return value.Undefined(), fmt.Errorf("『%s』には『キャンバス作成』などで作ったcanvasのハンドルを指定してください。", name)
		}
		drawing.LineWidth, drawing.StrokeColor = node.canvasStroke()
		drawing.Font = node.canvasFont
		if action != "clear" {
			drawing.Transform = node.canvasTransform
		}
		drawing.FillColor = node.fillColor
		if drawing.FillColor == "" {
			drawing.FillColor = "#000000"
		}

		p.screen.operations = append(p.screen.operations, Operation{Type: "canvas", Handle: h, Canvas: drawing})
		return value.Undefined(), nil
	}
}

// canvasSetStyle はキャンバスごとに描画の線設定と塗色を保持する。描画時の操作へ値を載せる。
func (p *Plugin) canvasSetStyle(name, style string) stdlib.Impl {
	return func(_ stdlib.Context, args []value.Value) (value.Value, error) {
		h, err := handleValue(stdlib.Arg(args, 0))
		if err != nil {
			return value.Undefined(), err
		}
		var size float64
		var font string
		if style == "width" {
			var ok bool
			size, ok = stdlib.Arg(args, 1).Number()
			if !ok || math.IsNaN(size) || math.IsInf(size, 0) || size <= 0 {
				return value.Undefined(), fmt.Errorf("『%s』の線の太さには0より大きい有限の数値を指定してください。", name)
			}
		}
		if style == "font" {
			if n, ok := stdlib.Arg(args, 1).Number(); ok {
				if n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
					return value.Undefined(), fmt.Errorf("『%s』の文字サイズは0より大きい有限の数値にしてください。", name)
				}
				font = fmt.Sprintf("%gpx sans-serif", n)
			} else {
				font, _ = stdlib.Arg(args, 1).String()
				font = strings.TrimSpace(font)
				if font == "" {
					return value.Undefined(), fmt.Errorf("『%s』には文字サイズかCSSフォントを指定してください。", name)
				}
			}
		}

		p.screen.mu.Lock()
		defer p.screen.mu.Unlock()
		node, err := p.screen.node(h, name)
		if err != nil {
			return value.Undefined(), err
		}
		if node.tag != "canvas" {
			return value.Undefined(), fmt.Errorf("『%s』にはcanvasのハンドルを指定してください。", name)
		}
		if style == "width" {
			node.strokeWidth = size
		} else if style == "font" {
			node.canvasFont = font
		} else if style == "fill" {
			node.fillColor = value.ToString(stdlib.Arg(args, 1))
		} else {
			node.strokeColor = value.ToString(stdlib.Arg(args, 1))
		}
		return value.Undefined(), nil
	}
}

// canvasStroke は全ての描画命令へ渡す線設定を返す。
func (node *screenNode) canvasStroke() (float64, string) {
	width, color := node.strokeWidth, node.strokeColor
	if width == 0 {
		width = 1
	}
	if color == "" {
		color = "#000000"
	}
	return width, color
}

func canvasExactNumbers(name string, a *value.Array, count int) ([]float64, error) {
	if a == nil || a.Len() != count {
		return nil, fmt.Errorf("『%s』の座標には%d個の数値の配列を指定してください。", name, count)
	}
	return canvasNumbers(name, a, count)
}

func canvasNumbers(name string, a *value.Array, count int) ([]float64, error) {
	out := make([]float64, count)
	for i := range out {
		n, ok := a.Get(i).Number()
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, fmt.Errorf("『%s』には有限の数値を指定してください。", name)
		}
		out[i] = n
	}
	return out, nil
}

// canvasMatrix はCanvas 2Dと同じ順序で係数を保持する。
type canvasMatrix [6]float64

var identityCanvasMatrix = canvasMatrix{1, 0, 0, 1, 0, 0}

func (a canvasMatrix) multiply(b canvasMatrix) canvasMatrix {
	return canvasMatrix{
		a[0]*b[0] + a[2]*b[1], a[1]*b[0] + a[3]*b[1],
		a[0]*b[2] + a[2]*b[3], a[1]*b[2] + a[3]*b[3],
		a[0]*b[4] + a[2]*b[5] + a[4], a[1]*b[4] + a[3]*b[5] + a[5],
	}
}

// canvasState は「キャンバス状態保存」が積む描画状態のスナップショット。
// transform はポインタを共有せず、値コピーを別に持つ。
type canvasState struct {
	transform   *canvasMatrix
	strokeWidth float64
	strokeColor string
	fillColor   string
	font        string
}

// copyCanvasMatrix は行列を値コピーする（nil はそのまま nil）。
func copyCanvasMatrix(m *canvasMatrix) *canvasMatrix {
	if m == nil {
		return nil
	}
	c := *m
	return &c
}

// canvasStateOp はキャンバス状態の保存（save）と復元（restore）を行う。
func (p *Plugin) canvasStateOp(name string, restore bool) stdlib.Impl {
	return func(_ stdlib.Context, args []value.Value) (value.Value, error) {
		h, err := handleValue(stdlib.Arg(args, 0))
		if err != nil {
			return value.Undefined(), err
		}
		p.screen.mu.Lock()
		defer p.screen.mu.Unlock()
		node, err := p.screen.node(h, name)
		if err != nil {
			return value.Undefined(), err
		}
		if node.tag != "canvas" {
			return value.Undefined(), fmt.Errorf("『%s』にはcanvasのハンドルを指定してください。", name)
		}
		if !restore {
			node.canvasStateStack = append(node.canvasStateStack, canvasState{
				transform:   copyCanvasMatrix(node.canvasTransform),
				strokeWidth: node.strokeWidth,
				strokeColor: node.strokeColor,
				fillColor:   node.fillColor,
				font:        node.canvasFont,
			})
			return value.Undefined(), nil
		}
		// 空のときは何もしない（Canvas 2D の restore() と同じ）。
		n := len(node.canvasStateStack)
		if n == 0 {
			return value.Undefined(), nil
		}
		s := node.canvasStateStack[n-1]
		// 切り詰める前にゼロクリアし、背後配列に行列を残さない。
		node.canvasStateStack[n-1] = canvasState{}
		node.canvasStateStack = node.canvasStateStack[:n-1]
		node.canvasTransform = copyCanvasMatrix(s.transform)
		node.strokeWidth = s.strokeWidth
		node.strokeColor = s.strokeColor
		node.fillColor = s.fillColor
		node.canvasFont = s.font
		return value.Undefined(), nil
	}
}

func (p *Plugin) canvasSetTransform(name, action string) stdlib.Impl {
	return func(_ stdlib.Context, args []value.Value) (value.Value, error) {
		h, err := handleValue(stdlib.Arg(args, 0))
		if err != nil {
			return value.Undefined(), err
		}
		next := identityCanvasMatrix
		v := stdlib.Arg(args, 1)
		if action == "rotate" {
			degrees, ok := v.Number()
			if !ok || math.IsNaN(degrees) || math.IsInf(degrees, 0) {
				return value.Undefined(), fmt.Errorf("『%s』の角度は有限の数値にしてください。", name)
			}
			sin, cos := math.Sincos(math.Mod(degrees, 360) * math.Pi / 180)
			next = canvasMatrix{cos, sin, -sin, cos, 0, 0}
		} else {
			n := 6
			if action == "translate" || action == "scale" {
				n = 2
			}
			a, _ := v.Array()
			x, err := canvasExactNumbers(name, a, n)
			if err != nil {
				return value.Undefined(), err
			}
			switch action {
			case "translate":
				next[4], next[5] = x[0], x[1]
			case "scale":
				next[0], next[3] = x[0], x[1]
			default:
				next = canvasMatrix(x)
			}
		}
		p.screen.mu.Lock()
		defer p.screen.mu.Unlock()
		node, err := p.screen.node(h, name)
		if err != nil {
			return value.Undefined(), err
		}
		if node.tag != "canvas" {
			return value.Undefined(), fmt.Errorf("『%s』にはcanvasのハンドルを指定してください。", name)
		}
		if action != "set" && node.canvasTransform != nil {
			next = node.canvasTransform.multiply(next)
		}
		for _, n := range next {
			if math.IsNaN(n) || math.IsInf(n, 0) {
				return value.Undefined(), fmt.Errorf("『%s』の変換結果が数値の範囲を超えています。", name)
			}
		}
		node.canvasTransform = &next
		return value.Undefined(), nil
	}
}
