package pdflib

// フォントの ToUnicode CMap を使って、文字コードをUnicodeへ変換する処理。

import (
	"bytes"
	"strconv"
	"unicode/utf16"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// pdfFont はテキスト抽出に必要なフォントの情報。
type pdfFont struct {
	cmap *toUnicodeMap
	// codeLen は1文字のバイト数。0ならCMapのcodespacerangeで決める
	codeLen int
	// 以下は文字列の位置を求めるための情報
	widths   *fontWidths // nil なら不明
	vertical bool
	em       float64 // 1文字分の大きさ。0なら文字の大きさと同じ
}

// codeSize は b の先頭にある文字コードのバイト数を返す。
func (f *pdfFont) codeSize(b []byte) int {
	switch {
	case f == nil:
		return 1
	case f.codeLen != 0:
		return f.codeLen
	case f.cmap != nil:
		return f.cmap.codeLength(b)
	}
	return 1
}

// decode は文字列オペランドのバイト列を文字列にする。
// CMapを持たないフォント(またはnil)では decodePDFString の解釈を使う。
func (f *pdfFont) decode(b []byte) string {
	if f == nil || f.cmap == nil {
		return decodePDFString(b)
	}
	const unknown = 0xFFFD // 復元できない文字があることを示す
	// 上位・下位サロゲートを別々の文字コードで表すPDFもあるため、
	// UTF-16のまま連結して最後にまとめて復号する
	var out []uint16
	for len(b) > 0 {
		n := f.codeSize(b)
		if n > len(b) {
			out = append(out, unknown)
			break
		}
		if u, ok := f.lookup(b[:n]); ok {
			for _, c := range u {
				if c != 0 { // 「対応する文字なし」を0で表すCMapがある
					out = append(out, c)
				}
			}
		} else if n == 1 {
			out = append(out, utf16.Encode([]rune(decodePDFString(b[:1])))...)
		} else {
			out = append(out, unknown)
		}
		b = b[n:]
	}
	return string(utf16.Decode(out))
}

// lookup は文字コード b に対応する文字を返す。
func (f *pdfFont) lookup(b []byte) ([]uint16, bool) {
	code := newCharCode(b)
	if u, ok := f.cmap.lookup(code); ok || f.codeLen == 0 {
		return u, ok
	}
	// コード長が固定のフォントでは長さの違うコードと混同しないため、
	// 1バイトのコードを <0041> と書くような、長さの合わないCMapも受け入れる
	for n := 1; n <= 4; n++ {
		if n != code.size {
			if u, ok := f.cmap.lookup(charCode{n, code.value}); ok {
				return u, true
			}
		}
	}
	return nil, false
}

// charCode は文字コード。<80> と <0080> は別の文字なので、バイト長と値の組で区別する。
type charCode struct {
	size  int
	value uint32
}

// newCharCode は4バイトまでのビッグエンディアンの文字コードを読む。
func newCharCode(b []byte) charCode {
	c := charCode{size: len(b)}
	for _, x := range b {
		c.value = c.value<<8 | uint32(x)
	}
	return c
}

type codeSpace struct{ lo, hi []byte }

type bfRange struct {
	size   int // 文字コードのバイト長
	lo, hi uint32
	dst    []uint16 // lo に対応する文字。以降は末尾の文字を1ずつ増やす
}

// toUnicodeMap は解析済みの ToUnicode CMap。
type toUnicodeMap struct {
	spaces []codeSpace
	chars  map[charCode][]uint16 // bfchar・配列形式のbfrange・検索済みの範囲
	ranges []bfRange
}

// codeLength は b の先頭にある文字コードのバイト数を返す。
func (m *toUnicodeMap) codeLength(b []byte) int {
	shortest := 0
	for n := 1; n <= 4; n++ {
		for _, s := range m.spaces {
			if len(s.lo) != n {
				continue
			}
			if shortest == 0 {
				shortest = n
			}
			if s.contains(b) {
				return n
			}
		}
	}
	if shortest == 0 {
		return 2 // codespacerangeが無い複合フォントは2バイトとみなす
	}
	return shortest
}

// contains は b の先頭がこの範囲の文字コードかを、バイトごとに調べる。
func (s codeSpace) contains(b []byte) bool {
	if len(b) < len(s.lo) {
		return false
	}
	for i := range s.lo {
		if b[i] < s.lo[i] || b[i] > s.hi[i] {
			return false
		}
	}
	return true
}

func (m *toUnicodeMap) lookup(code charCode) ([]uint16, bool) {
	if u, ok := m.chars[code]; ok {
		return u, true
	}
	for _, r := range m.ranges {
		if code.size == r.size && code.value >= r.lo && code.value <= r.hi {
			u := addToLast(r.dst, code.value-r.lo)
			m.chars[code] = u // 同じ文字の再検索を省く
			return u, true
		}
	}
	return nil, false
}

// addToLast は u の末尾の文字に n を加えた写しを返す。
func addToLast(u []uint16, n uint32) []uint16 {
	out := append([]uint16(nil), u...)
	k := len(out)
	if k == 0 {
		return out
	}
	if k >= 2 {
		if r := utf16.DecodeRune(rune(out[k-2]), rune(out[k-1])); r != 0xFFFD {
			return append(out[:k-2], utf16.Encode([]rune{r + rune(n)})...)
		}
	}
	out[k-1] += uint16(n)
	return out
}

// utf16Units はCMapの変換先(UTF-16BE)を読む。1バイトだけの値はそのまま1文字とみなす。
func utf16Units(b []byte) []uint16 {
	if len(b) == 1 {
		return []uint16{uint16(b[0])}
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return u
}

// cmapParser は ToUnicode CMap の解析中の状態。
type cmapParser struct {
	m       *toUnicodeMap
	section string   // 処理中の区間(codespacerange / bfchar / bfrange)
	args    [][]byte // 処理待ちのオペランド。16進文字列以外は nil で位置だけ保つ
	array   [][]byte
	inArray bool
}

func validCode(b []byte) bool { return len(b) >= 1 && len(b) <= 4 }

// operand はオペランドを1つ受け取り、必要な数がそろったら割り当てを登録する。
func (p *cmapParser) operand(b []byte) {
	if p.inArray {
		p.array = append(p.array, b)
		return
	}
	p.args = append(p.args, b)
	a := p.args
	switch {
	case p.section == "codespacerange" && len(a) == 2:
		if validCode(a[0]) && len(a[0]) == len(a[1]) {
			p.m.spaces = append(p.m.spaces, codeSpace{a[0], a[1]})
		}
	case p.section == "bfchar" && len(a) == 2:
		if validCode(a[0]) && len(a[1]) > 0 {
			p.m.chars[newCharCode(a[0])] = utf16Units(a[1])
		}
	case p.section == "bfrange" && len(a) == 3:
		if validCode(a[0]) && validCode(a[1]) && len(a[2]) > 0 {
			if lo, hi := newCharCode(a[0]), newCharCode(a[1]); lo.value <= hi.value {
				p.m.ranges = append(p.m.ranges, bfRange{max(lo.size, hi.size), lo.value, hi.value, utf16Units(a[2])})
			}
		}
	case p.section != "":
		return // まだそろっていない
	}
	p.args = nil
}

// endArray は `<lo> <hi> [<dst> ...]` 形式の bfrange を登録する。
func (p *cmapParser) endArray() {
	a := p.args
	if p.inArray && p.section == "bfrange" && len(a) == 2 && validCode(a[0]) && validCode(a[1]) {
		lo, hi := newCharCode(a[0]), newCharCode(a[1])
		size := max(lo.size, hi.size)
		for k, d := range p.array {
			if code := uint64(lo.value) + uint64(k); code <= uint64(hi.value) && len(d) > 0 {
				p.m.chars[charCode{size, uint32(code)}] = utf16Units(d)
			}
		}
	}
	p.args, p.array, p.inArray = nil, nil, false
}

// operator は演算子を受け取る。未処理のオペランドは捨てる。
func (p *cmapParser) operator(tok string) {
	p.args, p.array, p.inArray = nil, nil, false
	switch tok {
	case "begincodespacerange", "beginbfchar", "beginbfrange":
		p.section = tok[len("begin"):]
	default:
		p.section = ""
	}
}

// parseToUnicode は ToUnicode CMap を解析する。壊れた箇所は読み飛ばし、
// 有効な割り当てが1つも無ければ nil を返す。
func parseToUnicode(data []byte) *toUnicodeMap {
	m := &toUnicodeMap{chars: map[charCode][]uint16{}}
	p := &cmapParser{m: m}
	n := len(data)
	for i := 0; i < n; {
		c := data[i]
		switch {
		case isPDFSpace(c):
			i++
		case c == '%':
			for i < n && data[i] != '\n' && data[i] != '\r' {
				i++
			}
		case c == '(':
			_, i = readLiteralString(data, i)
			p.operand(nil)
		case c == '<':
			if i+1 < n && data[i+1] == '<' {
				i += 2
				continue
			}
			j := bytes.IndexByte(data[i:], '>')
			if j < 0 {
				i = n
				continue
			}
			p.operand(decodeHexString(data[i+1 : i+j]))
			i += j + 1
		case c == '[':
			p.array, p.inArray = nil, true
			i++
		case c == ']':
			p.endArray()
			i++
		case c == '/':
			i++
			for i < n && !isPDFSpace(data[i]) && !isPDFDelim(data[i]) {
				i++
			}
			p.operand(nil)
		case isPDFDelim(c):
			i++
		default:
			start := i
			for i < n && !isPDFSpace(data[i]) && !isPDFDelim(data[i]) {
				i++
			}
			tok := string(data[start:i])
			if _, err := strconv.ParseFloat(tok, 64); err == nil {
				p.operand(nil)
			} else {
				p.operator(tok)
			}
		}
	}
	if len(m.chars) == 0 && len(m.ranges) == 0 {
		return nil
	}
	return m
}

// fontResolver はリソース辞書からフォントを引く。読んだ内容はページをまたいで使い回す。
type fontResolver struct {
	xt    *model.XRefTable
	fonts map[types.IndirectRef]*pdfFont
	cmaps map[types.IndirectRef]*toUnicodeMap
}

// font は名前 name のフォントを返す。見つからなければ nil。
func (r *fontResolver) font(res types.Dict, name string) *pdfFont {
	if res == nil {
		return nil
	}
	o, ok := res.Find("Font")
	if !ok {
		return nil
	}
	fonts, err := r.xt.DereferenceDict(o)
	if err != nil || fonts == nil {
		return nil
	}
	o, ok = fonts.Find(name)
	if !ok {
		// 名前の #xx 表記を復号して引き直す
		decoded, err := types.DecodeName(name)
		if err != nil {
			return nil
		}
		if o, ok = fonts.Find(decoded); !ok {
			return nil
		}
	}
	ref, isRef := o.(types.IndirectRef)
	if isRef {
		if f, ok := r.fonts[ref]; ok {
			return f
		}
	}
	fd, err := r.xt.DereferenceDict(o)
	if err != nil || fd == nil {
		return nil
	}
	f := &pdfFont{codeLen: 1}
	if st := fd.Subtype(); st != nil && *st == "Type0" {
		f.codeLen = 0
		if enc := fd.NameEntry("Encoding"); enc != nil && (*enc == "Identity-H" || *enc == "Identity-V") {
			f.codeLen = 2
		}
	}
	if o, ok := fd.Find("ToUnicode"); ok {
		f.cmap = r.toUnicode(o)
	}
	f.loadWidths(r.xt, fd)
	if isRef {
		r.fonts[ref] = f
	}
	return f
}

func (r *fontResolver) toUnicode(o types.Object) *toUnicodeMap {
	ref, isRef := o.(types.IndirectRef)
	if isRef {
		if m, ok := r.cmaps[ref]; ok {
			return m
		}
	}
	var m *toUnicodeMap
	// Identity-H のような名前だけの指定や壊れたストリームは、CMap無しとして扱う
	if obj, err := r.xt.Dereference(o); err == nil {
		var sd *types.StreamDict
		switch v := obj.(type) {
		case types.StreamDict:
			sd = &v
		case *types.StreamDict:
			sd = v
		}
		if sd != nil && sd.Decode() == nil {
			m = parseToUnicode(sd.Content)
		}
	}
	if isRef {
		r.cmaps[ref] = m
	}
	return m
}
