package pdflib

// PDF差込でフォントファイルを使うための処理。
// pdfcpuで利用者のフォントを使うには、設定フォルダへのインストールが必要になる。
// 利用者の環境にファイルを残さないよう、文字だけの1ページのPDFをメモリー上に作り、
// それを既存のPDFへ重ねる。フォントは使った文字だけが埋め込まれる。

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Helveticaの文字枠(1000分の1em単位)。フォントを切り替えても文字の位置が
// ずれないよう、pdfcpuがフォント未指定時に使うものと同じ値で配置する。
const (
	stampLineHeight = 1.156
	stampDescent    = 0.225
)

// textStampPDF は文字だけを描いた1ページのPDFを作る。
// ページの四辺には、枠からはみ出す字形が欠けないように margin の余白を付ける。
func textStampPDF(text, fontFile string, size int, center bool) (data []byte, margin float64, err error) {
	raw, err := os.ReadFile(fontFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, fmt.Errorf("PDF差込で指定されたフォント『%s』が見つかりません", fontFile)
		}
		return nil, 0, fmt.Errorf("PDF差込で指定されたフォント『%s』を読めません: %w", fontFile, err)
	}
	font, err := loadTrueType(raw)
	if err != nil {
		return nil, 0, fmt.Errorf("PDF差込で指定されたフォント『%s』は使えません: %w", fontFile, err)
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, line := range lines {
		for _, r := range line {
			if !font.hasGlyph(r) {
				return nil, 0, fmt.Errorf("PDF差込で指定されたフォント『%s』では文字『%c』(U+%04X)を表示できません", fontFile, r, r)
			}
		}
	}
	// fpdfは壊れたフォントでpanicすることがある
	defer func() {
		if r := recover(); r != nil {
			data, err = nil, fmt.Errorf("PDF差込で指定されたフォント『%s』を解析できません: %v", fontFile, r)
		}
	}()
	const name = "stamp"
	pt := float64(size)
	newDoc := func(w, h float64) *fpdf.Fpdf {
		pdf := fpdf.NewCustom(&fpdf.InitType{OrientationStr: "P", UnitStr: "pt", Size: fpdf.SizeType{Wd: w, Ht: h}})
		pdf.AddUTF8FontFromBytes(name, "", font.data)
		pdf.SetFont(name, "", pt)
		return pdf
	}
	// 文字列の幅を測ってからページの大きさを決める
	measure := newDoc(100, 100)
	widths := make([]float64, len(lines))
	width := 1.0
	for i, line := range lines {
		widths[i] = measure.GetStringWidth(line)
		width = max(width, widths[i])
	}
	margin = pt
	height := pt * stampLineHeight * float64(len(lines))
	pdf := newDoc(width+margin*2, height+margin*2)
	pdf.AddPage()
	pdf.SetTextColor(128, 128, 128) // フォント未指定時と同じ灰色
	for i, line := range lines {
		if line == "" {
			continue
		}
		x := margin
		if center {
			x += (width - widths[i]) / 2
		}
		pdf.Text(x, margin+pt*(stampLineHeight*float64(i+1)-stampDescent), line)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, 0, fmt.Errorf("PDF差込で指定されたフォント『%s』を埋め込めません: %w", fontFile, err)
	}
	return buf.Bytes(), margin, nil
}

// trueType はfpdfへ渡せる形にしたTrueTypeフォント。
type trueType struct {
	data []byte
	cmap []byte // Unicode用のformat 4サブテーブル
}

var errBrokenFont = errors.New("フォントファイルが壊れています")

// loadTrueType はフォントの形式を確認する。TTCは先頭の書体を取り出す。
func loadTrueType(b []byte) (*trueType, error) {
	be := binary.BigEndian
	if len(b) < 12 {
		return nil, errors.New("TrueType形式(.ttf / .ttc)のフォントではありません")
	}
	head := 0
	if string(b[:4]) == "ttcf" {
		if len(b) < 16 {
			return nil, errBrokenFont
		}
		head = int(be.Uint32(b[12:]))
		if head > len(b)-12 {
			return nil, errBrokenFont
		}
	}
	switch string(b[head : head+4]) {
	case "\x00\x01\x00\x00", "true":
	case "OTTO":
		return nil, errors.New("CFF形式のOpenTypeフォントには対応していません。TrueType形式(.ttf / .ttc)を指定してください")
	default:
		return nil, errors.New("TrueType形式(.ttf / .ttc)のフォントではありません")
	}
	dirSize := 12 + int(be.Uint16(b[head+4:]))*16
	if dirSize > len(b)-head {
		return nil, errBrokenFont
	}
	tables := map[string][]byte{}
	dir := bytes.Clone(b[head : head+dirSize])
	for i := 12; i < dirSize; i += 16 {
		off, size := uint64(be.Uint32(dir[i+8:])), uint64(be.Uint32(dir[i+12:]))
		if off+size > uint64(len(b)) {
			return nil, errBrokenFont
		}
		tables[string(dir[i:i+4])] = b[off : off+size]
		// TTCでは、取り出した書体の目録をファイルの先頭に足す分だけ位置がずれる
		be.PutUint32(dir[i+8:], uint32(off)+uint32(dirSize))
	}
	for _, name := range []string{"cmap", "glyf", "head", "hhea", "hmtx", "loca", "maxp", "name", "post"} {
		if len(tables[name]) == 0 {
			return nil, fmt.Errorf("フォントに必要な情報(%s)がありません", name)
		}
	}
	// 埋め込み・サブセット化を禁止しているフォントは使わない
	if os2 := tables["OS/2"]; len(os2) >= 10 {
		if fsType := be.Uint16(os2[8:]); fsType == 0x0002 || fsType&0x0300 != 0 {
			return nil, errors.New("PDFへの埋め込みが許可されていないフォントです")
		}
	}
	f := &trueType{data: b, cmap: unicodeCmap(tables["cmap"])}
	if f.cmap == nil {
		return nil, errors.New("Unicodeの文字対応表(cmap format 4)がありません")
	}
	if string(b[:4]) == "ttcf" {
		f.data = append(dir, b...)
	}
	return f, nil
}

// unicodeCmap はfpdfが使うものと同じ、Unicode用のformat 4サブテーブルを返す。
func unicodeCmap(t []byte) []byte {
	be := binary.BigEndian
	if len(t) < 4 {
		return nil
	}
	for i := range int(be.Uint16(t[2:])) {
		rec := 4 + i*8
		if rec+8 > len(t) {
			return nil
		}
		platform, encoding := be.Uint16(t[rec:]), be.Uint16(t[rec+2:])
		off := uint64(be.Uint32(t[rec+4:]))
		if platform != 0 && (platform != 3 || encoding != 1) || off+14 > uint64(len(t)) {
			continue
		}
		if sub := t[off:]; be.Uint16(sub) == 4 {
			return sub
		}
	}
	return nil
}

// hasGlyph は文字 r の字形があるかを返す。format 4の対象外(U+FFFF超)は無いものとする。
func (f *trueType) hasGlyph(r rune) bool {
	if r >= 0xFFFF {
		return false
	}
	u16 := func(i int) int {
		if i+2 > len(f.cmap) {
			return 0
		}
		return int(binary.BigEndian.Uint16(f.cmap[i:]))
	}
	c, segX2 := int(r), u16(6)&^1
	for i := 0; i < segX2; i += 2 {
		if c > u16(14+i) {
			continue
		}
		start, delta := u16(16+segX2+i), u16(16+segX2*2+i)
		rangePos := 16 + segX2*3 + i
		if c < start {
			return false
		}
		offset := u16(rangePos)
		if offset == 0 {
			return (c+delta)&0xFFFF != 0
		}
		g := u16(rangePos + offset + (c-start)*2)
		return g != 0 && (g+delta)&0xFFFF != 0
	}
	return false
}
