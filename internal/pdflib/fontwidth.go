package pdflib

// フォントの文字幅を求める処理。テキスト抽出で文字列の終端の位置を知るために使う。

import (
	"context"
	"math"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// cidRange は同じ文字幅を持つCIDの範囲。
type cidRange struct {
	lo, hi int
	width  float64
}

// fontWidths はフォントの文字幅。単位は文字の大きさ1に対する比率。
type fontWidths struct {
	codes    map[int]float64
	ranges   []cidRange
	fallback float64 // 個別の指定が無い文字の幅。負なら不明
}

func (w *fontWidths) lookup(code int) (float64, bool) {
	if v, ok := w.codes[code]; ok {
		return v, true
	}
	for _, r := range w.ranges {
		if code >= r.lo && code <= r.hi {
			return r.width, true
		}
	}
	return w.fallback, w.fallback >= 0
}

func (f *pdfFont) isVertical() bool { return f != nil && f.vertical }

// emSize は文字の大きさ1に対する、実際の1文字分の大きさを返す。
func (f *pdfFont) emSize() float64 {
	if f == nil || f.em == 0 {
		return 1
	}
	return f.em
}

// width は文字列 b の幅の範囲と、文字数、単語間隔(Tw)の対象になる空白の数を返す。
// 幅の分からない文字は、0から1文字分までの範囲とみなす。
func (f *pdfFont) width(b []byte) (w span, count, spaces int) {
	for len(b) > 0 {
		n := min(f.codeSize(b), len(b))
		code := newCharCode(b[:n])
		v, ok := 0.0, false
		if f != nil && f.widths != nil {
			v, ok = f.widths.lookup(int(code.value))
		}
		if ok {
			w = w.add(v)
		} else {
			w.max += f.emSize()
		}
		if n == 1 && b[0] == ' ' {
			spaces++
		}
		count++
		b = b[n:]
	}
	return w, count, spaces
}

// number は間接参照をたどって数値を読む。
func number(xt *model.XRefTable, o types.Object) (float64, bool) {
	o, err := xt.Dereference(o)
	if err != nil {
		return 0, false
	}
	switch v := o.(type) {
	case types.Integer:
		return float64(v), true
	case types.Float:
		f := float64(v)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

func dictNumber(xt *model.XRefTable, d types.Dict, key string) (float64, bool) {
	o, ok := d.Find(key)
	if !ok {
		return 0, false
	}
	return number(xt, o)
}

func dictArray(xt *model.XRefTable, d types.Dict, key string) types.Array {
	o, ok := d.Find(key)
	if !ok {
		return nil
	}
	a, err := xt.DereferenceArray(o)
	if err != nil {
		return nil
	}
	return a
}

// simpleWidths は1バイトの文字コードを使うフォントの文字幅を読む。
// unit は文字幅の1単位の大きさ(Type3以外は1/1000)。
func simpleWidths(xt *model.XRefTable, fd types.Dict, unit float64) *fontWidths {
	w := &fontWidths{codes: map[int]float64{}, fallback: -1}
	if a := dictArray(xt, fd, "Widths"); a != nil {
		first, _ := dictNumber(xt, fd, "FirstChar")
		for i, o := range a {
			if v, ok := number(xt, o); ok {
				w.codes[int(first)+i] = v * unit
			}
		}
		if o, ok := fd.Find("FontDescriptor"); ok {
			if desc, err := xt.DereferenceDict(o); err == nil && desc != nil {
				if v, ok := dictNumber(xt, desc, "MissingWidth"); ok && v > 0 {
					w.fallback = v * unit
				}
			}
		}
		return w
	}
	// 標準14フォントは Widths を省略できる
	base := fd.NameEntry("BaseFont")
	if base == nil || !font.IsCoreFont(*base) {
		return nil
	}
	for c := range 256 {
		r := []rune(decodePDFString([]byte{byte(c)}))[0]
		if *base == "Symbol" || *base == "ZapfDingbats" {
			r = rune(c) // 独自の文字コードで引く
		}
		if v, err := font.CharWidth(context.Background(), *base, r); err == nil && v > 0 {
			w.codes[c] = float64(v) * unit
		}
	}
	return w
}

// cidWidths は複合フォントの子(CIDFont)から文字幅(W / DW)を読む。
func cidWidths(xt *model.XRefTable, fd types.Dict) *fontWidths {
	a := dictArray(xt, fd, "DescendantFonts")
	if len(a) == 0 {
		return nil
	}
	cid, err := xt.DereferenceDict(a[0])
	if err != nil || cid == nil {
		return nil
	}
	w := &fontWidths{codes: map[int]float64{}, fallback: 1}
	if v, ok := dictNumber(xt, cid, "DW"); ok && v >= 0 {
		w.fallback = v / 1000
	}
	// `開始 [幅 ...]` と `開始 終了 幅` の2つの形式が混在する
	list := dictArray(xt, cid, "W")
	for i := 0; i+1 < len(list); {
		lo, ok := number(xt, list[i])
		if !ok {
			break
		}
		if hi, ok := number(xt, list[i+1]); ok {
			if i+2 >= len(list) {
				break
			}
			if v, ok := number(xt, list[i+2]); ok {
				w.ranges = append(w.ranges, cidRange{int(lo), int(hi), v / 1000})
			}
			i += 3
			continue
		}
		widths, err := xt.DereferenceArray(list[i+1])
		if err != nil {
			break
		}
		for k, o := range widths {
			if v, ok := number(xt, o); ok {
				w.codes[int(lo)+k] = v / 1000
			}
		}
		i += 2
	}
	return w
}

// loadWidths はフォント辞書 fd から、文字幅と文字を進める方向を読み取る。
func (f *pdfFont) loadWidths(xt *model.XRefTable, fd types.Dict) {
	subtype := ""
	if st := fd.Subtype(); st != nil {
		subtype = *st
	}
	switch subtype {
	case "Type0":
		enc := fd.NameEntry("Encoding")
		if enc == nil {
			return
		}
		if *enc == "V" || strings.HasSuffix(*enc, "-V") {
			f.vertical = true // 縦書きの文字送りは既定で1文字分
			f.widths = &fontWidths{fallback: 1}
		} else if *enc == "Identity-H" {
			f.widths = cidWidths(xt, fd)
		}
		// それ以外のCMapでは文字コードからCIDが分からないため、幅は不明とする
	case "Type3":
		m := dictArray(xt, fd, "FontMatrix")
		if len(m) != 6 {
			return
		}
		a, _ := number(xt, m[0])
		d, _ := number(xt, m[3])
		f.widths = simpleWidths(xt, fd, math.Abs(a))
		// 文字の座標系が自由なので、字形の枠の高さを1文字分とみなす
		if box := dictArray(xt, fd, "FontBBox"); len(box) == 4 {
			y0, _ := number(xt, box[1])
			y1, _ := number(xt, box[3])
			f.em = math.Abs((y1 - y0) * d)
		}
	default:
		f.widths = simpleWidths(xt, fd, 0.001)
	}
}
