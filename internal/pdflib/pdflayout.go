package pdflib

// コンテンツストリームの描画位置を追跡し、文字列の間に改行や空白が必要かを判断する処理。

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// matrix はPDFの変換行列 [a b c d e f]。
type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

// mul は m を適用してから n を適用する行列を返す。
func (m matrix) mul(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

// textState は q / Q で退避・復帰する状態のうち、テキストの配置に関わるもの。
type textState struct {
	ctm       matrix
	font      *pdfFont
	size      float64 // Tf
	charSpace float64 // Tc
	wordSpace float64 // Tw
	scale     float64 // Tz (1で等倍)
	leading   float64 // TL
}

func newTextState() textState { return textState{ctm: identity, scale: 1} }

// span は幅の範囲。文字幅が分からないフォントでは min と max が異なる。
type span struct{ min, max float64 }

func (s span) add(n float64) span { return span{s.min + n, s.max + n} }

// 間隔を判断するしきい値。文字の大きさ(em)に対する比率。
const (
	wordGap    = 0.2 // これより空いていれば空白を入れる
	backGap    = 0.5 // これより戻っていれば、別の場所の文字とみなして空白を入れる
	lineChange = 0.5 // これより行と垂直な方向にずれていれば改行する
)

// textLayout は文字列を描画順につなぎ、位置に応じて改行と空白を補う。
type textLayout struct {
	sb       strings.Builder
	gs       textState
	saved    []textState
	line, tm matrix // Tlm と Tm。tm は最後に位置を指定した時点のもの
	advance  span   // tm からの文字送りの累計

	// 直前に描いた文字列の情報
	drawn   bool
	moved   bool // 描いた後で位置が指定し直されたか
	last    matrix
	lastEnd span
	lastEm  float64

	// マーク付きコンテンツ(BDC / BMC ～ EMC)のうち、ActualText を持つもの
	marks      int     // 入れ子の深さ
	actual     *string // 描いた文字の代わりに使う文字列
	actualMark int     // actual を指定した深さ
	actualUsed bool
}

func newTextLayout(gs textState) *textLayout {
	return &textLayout{gs: gs, line: identity, tm: identity}
}

func (l *textLayout) setMatrix(m matrix) {
	l.line, l.tm, l.advance, l.moved = m, m, span{}, true
}

func (l *textLayout) moveLine(tx, ty float64) {
	l.setMatrix(matrix{1, 0, 0, 1, tx, ty}.mul(l.line))
}

func (l *textLayout) concat(m matrix) {
	l.gs.ctm, l.moved = m.mul(l.gs.ctm), true
}

// beginMark はマーク付きコンテンツを始める。actual は ActualText の値(無ければnil)。
func (l *textLayout) beginMark(actual *string) {
	l.marks++
	if l.actual == nil && actual != nil {
		l.actual, l.actualMark, l.actualUsed = actual, l.marks, false
	}
}

func (l *textLayout) endMark() {
	if l.actual != nil && l.marks == l.actualMark {
		l.actual = nil
	}
	l.marks = max(l.marks-1, 0)
}

func (l *textLayout) save() { l.saved = append(l.saved, l.gs) }

func (l *textLayout) restore() {
	if k := len(l.saved); k > 0 {
		l.gs, l.saved, l.moved = l.saved[k-1], l.saved[:k-1], true
	}
}

// kern は TJ 配列内の数値による位置の調整。
func (l *textLayout) kern(n float64) {
	d := -n / 1000 * l.gs.size
	if l.gs.font.isVertical() {
		d = -d
	} else {
		d *= l.gs.scale
	}
	l.advance = l.advance.add(d)
}

// show は文字列 b を現在の位置に描く。
func (l *textLayout) show(b []byte) {
	gs := &l.gs
	text, replaced := "", false
	switch {
	case l.actual == nil:
		text = gs.font.decode(b)
	case !l.actualUsed: // 最初の文字の位置に、置き換える文字列をまとめて書く
		text, l.actualUsed = *l.actual, true
	default:
		replaced = *l.actual != ""
	}
	width, count, spaces := gs.font.width(b)
	spacing := float64(count)*gs.charSpace + float64(spaces)*gs.wordSpace
	scale := gs.scale
	if gs.font.isVertical() {
		spacing, scale = -spacing, 1
	}
	end := span{
		l.advance.min + (width.min*gs.size+spacing)*scale,
		l.advance.max + (width.max*gs.size+spacing)*scale,
	}
	if text != "" || replaced {
		m := l.baseline()
		em := math.Abs(gs.size) * math.Hypot(m[2], m[3]) * gs.font.emSize()
		if !replaced {
			l.separate(text, m, em)
			l.sb.WriteString(text)
		}
		l.drawn, l.moved = true, false
		l.last, l.lastEnd, l.lastEm = m, end, em
	}
	l.advance = end
}

// baseline は、x軸が文字の進む方向になる座標系の行列を返す。
func (l *textLayout) baseline() matrix {
	m := l.tm.mul(l.gs.ctm)
	if l.gs.font.isVertical() { // 縦書きは下へ進む
		m = matrix{-m[2], -m[3], m[0], m[1], m[4], m[5]}
	}
	return m
}

// separate は、直前の文字列と次の文字列 text の間に必要な改行か空白を書く。
func (l *textLayout) separate(text string, m matrix, em float64) {
	if !l.drawn {
		return
	}
	em = max(em, l.lastEm)
	length := math.Hypot(l.last[0], l.last[1])
	if length == 0 {
		return // 行列がつぶれていて、進む方向が分からない
	}
	var forward, backward float64
	if l.moved {
		// 進む方向の単位ベクトルに、文字列の始点と直前の終点を射影する
		ux, uy := l.last[0]/length, l.last[1]/length
		if l.gs.size < 0 {
			ux, uy = -ux, -uy
		}
		project := func(m matrix, adv float64) (along, across float64) {
			x, y := m[4]+m[0]*adv, m[5]+m[1]*adv
			return x*ux + y*uy, y*ux - x*uy
		}
		startMin, y1 := project(m, l.advance.min)
		startMax, _ := project(m, l.advance.max)
		endMin, y0 := project(l.last, l.lastEnd.min)
		endMax, _ := project(l.last, l.lastEnd.max)
		if math.Abs(y1-y0) > em*lineChange {
			l.newline()
			return
		}
		forward, backward = startMin-endMax, endMin-startMax
	} else {
		// 続けて描いた場合は、文字幅が不明でも間隔は正確に分かる
		forward = (l.advance.min - l.lastEnd.min) * length
		if l.gs.size < 0 {
			forward = -forward
		}
		backward = -forward
	}
	const eps = 1e-6
	if forward > em*(wordGap+eps) || backward > em*(backGap+eps) {
		before, _ := utf8.DecodeLastRuneInString(l.sb.String())
		after, _ := utf8.DecodeRuneInString(text)
		if !unicode.IsSpace(before) && !unicode.IsSpace(after) {
			l.sb.WriteByte(' ')
		}
	}
}

func (l *textLayout) newline() {
	if s := l.sb.String(); s != "" && !strings.HasSuffix(s, "\n") {
		l.sb.WriteByte('\n')
	}
}

// block は text を独立した行として書く。
func (l *textLayout) block(text string) {
	l.newline()
	l.sb.WriteString(text)
	l.sb.WriteByte('\n')
	l.drawn = false
}

// textItem は TJ 配列の要素。str が nil なら位置を調整する数値。
type textItem struct {
	str  []byte
	kern float64
}

// operandCount は演算子に必要な数値の数。
var operandCount = map[string]int{"cm": 6, "Tm": 6, "Td": 2, "TD": 2, "Tc": 1, "Tw": 1, "Tz": 1, "TL": 1}

// operator は座標とテキストの演算子を処理する。オペランドが足りないものは無視する。
func (l *textLayout) operator(op string, nums []float64, items []textItem) {
	need := operandCount[op]
	if len(nums) < need {
		return
	}
	a := nums[len(nums)-need:]
	switch op {
	case "q":
		l.save()
	case "Q":
		l.restore()
	case "cm":
		l.concat(matrix(a))
	case "BT":
		l.setMatrix(identity)
	case "Tm":
		l.setMatrix(matrix(a))
	case "Td":
		l.moveLine(a[0], a[1])
	case "TD":
		l.gs.leading = -a[1]
		l.moveLine(a[0], a[1])
	case "T*":
		l.moveLine(0, -l.gs.leading)
	case "TL":
		l.gs.leading = a[0]
	case "Tc":
		l.gs.charSpace = a[0]
	case "Tw":
		l.gs.wordSpace = a[0]
	case "Tz":
		l.gs.scale = a[0] / 100
	case "\"", "'":
		if op == "\"" && len(nums) >= 2 {
			l.gs.wordSpace, l.gs.charSpace = nums[len(nums)-2], nums[len(nums)-1]
		}
		l.moveLine(0, -l.gs.leading)
		l.showItems(items)
	case "Tj", "TJ":
		l.showItems(items)
	}
}

func (l *textLayout) showItems(items []textItem) {
	for _, it := range items {
		if it.str != nil {
			l.show(it.str)
		} else {
			l.kern(it.kern)
		}
	}
}
