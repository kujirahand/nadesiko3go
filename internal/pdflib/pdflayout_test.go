package pdflib

import (
	"strings"
	"testing"
)

// makeLayoutPDF は、文字幅の持ち方が違うフォントを使うPDFを作る。
// F1: 標準フォント, F2: Widths(全て500), F3: 幅の情報なし, F4: 複合フォント(W / DW), F5: Type3, F6: 縦書き
func makeLayoutPDF(t *testing.T, content string) string {
	t.Helper()
	widths := "[" + strings.Repeat("500 ", 95) + "]"
	return writeRawPDF(t, []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 600 600]/Contents 4 0 R/Resources<<" +
			"/Font<</F1 5 0 R/F2 6 0 R/F3 7 0 R/F4 8 0 R/F5 12 0 R/F6 14 0 R>>/Properties<</P1 15 0 R>>>>>>",
		rawStream("", content),
		"<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>",
		"<</Type/Font/Subtype/TrueType/BaseFont/Test/FirstChar 32/LastChar 126/Widths" + widths + "/FontDescriptor 11 0 R>>",
		"<</Type/Font/Subtype/TrueType/BaseFont/Unknown>>",
		"<</Type/Font/Subtype/Type0/BaseFont/Test/Encoding/Identity-H/DescendantFonts[9 0 R]/ToUnicode 10 0 R>>",
		"<</Type/Font/Subtype/CIDFontType2/BaseFont/Test/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>/FontDescriptor 11 0 R/DW 1000/W[65[500 600] 67 90 700]>>",
		rawStream("", "1 begincodespacerange <0000> <FFFF> endcodespacerange 1 beginbfrange <0000> <FFFF> <0000> endbfrange"),
		"<</Type/FontDescriptor/FontName/Test/Flags 4/FontBBox[0 0 1000 1000]/ItalicAngle 0/Ascent 800/Descent -200/CapHeight 700/StemV 80>>",
		"<</Type/Font/Subtype/Type3/FontBBox[0 0 10 10]/FontMatrix[0.1 0 0 0.1 0 0]/FirstChar 65/LastChar 66/Widths[5 5]/Encoding<</Differences[65/A/B]>>/CharProcs<</A 13 0 R/B 13 0 R>>/Resources<<>>>>",
		rawStream("", "5 0 d0"),
		"<</Type/Font/Subtype/Type0/BaseFont/Test/Encoding/Identity-V/DescendantFonts[9 0 R]/ToUnicode 10 0 R>>",
		"<</ActualText<EFBBBFE697A5>>>",
	})
}

func TestPDFExtractLayout(t *testing.T) {
	for _, c := range []struct{ name, content, want string }{
		{"横方向だけのTd", "BT /F2 10 Tf 10 500 Td (AB) Tj 10 0 Td (CD) Tj 10 0 Td (EF) Tj ET", "ABCDEF"},
		{"標準フォントの幅", "BT /F1 10 Tf 10 500 Td (iii) Tj 6.66 0 Td (WWW) Tj 28.32 0 Td (i) Tj ET", "iiiWWWi"},
		{"標準フォントのWinAnsi文字幅", "BT /F1 10 Tf 10 500 Td <91> Tj 5.1 0 Td (i) Tj ET", "‘ i"},
		{"表の列", "BT /F2 10 Tf 10 500 Td (AB) Tj 60 0 Td (CD) Tj -60 -14 Td (EF) Tj 60 0 Td (GH) Tj ET", "AB CD\nEF GH"},
		{"右の列が先", "BT /F2 10 Tf 100 500 Td (AB) Tj -90 0 Td (CD) Tj ET", "AB CD"},
		{"空白の重複なし", "BT /F2 10 Tf 10 500 Td (AB ) Tj 60 0 Td (CD) Tj 60 0 Td ( EF) Tj ET", "AB CD EF"},
		{"Tmで改行", "BT /F2 10 Tf 1 0 0 1 10 500 Tm (AB) Tj 1 0 0 1 10 486 Tm (CD) Tj 1 0 0 1 20 486 Tm (EF) Tj ET", "AB\nCDEF"},
		{"Tmの拡大", "BT /F2 1 Tf 10 0 0 10 10 500 Tm (AB) Tj 1 0 Td (CD) Tj 1.5 0 Td (EF) Tj 0 -1.2 TD (GH) Tj T* (IJ) Tj ET", "ABCD EF\nGH\nIJ"},
		{"TLと引用符", "BT /F2 10 Tf 12 TL 10 500 Td (AB) Tj (CD) ' 0 0 (EF) \" ET", "AB\nCD\nEF"},
		{"BTをまたぐ", "BT /F2 10 Tf 10 500 Td (AB) Tj ET BT 20 500 Td (CD) Tj ET BT 10 480 Td (EF) Tj ET", "ABCD\nEF"},
		{"cmとq/Q", "/F2 10 Tf q 1 0 0 1 10 500 cm BT (AB) Tj ET Q q 1 0 0 1 20 500 cm BT (CD) Tj ET Q q 1 0 0 1 10 480 cm BT (EF) Tj ET Q", "ABCD\nEF"},
		{"上下反転", "1 0 0 -1 0 600 cm BT /F2 10 Tf 1 0 0 -1 10 100 Tm (AB) Tj 10 0 Td (CD) Tj 1 0 0 -1 10 114 Tm (EF) Tj ET", "ABCD\nEF"},
		{"90度回転", "BT /F2 10 Tf 0 1 -1 0 100 100 Tm (AB) Tj 10 0 Td (CD) Tj 30 0 Td (EF) Tj 0 -14 Td (GH) Tj ET", "ABCD EF\nGH"},
		{"負の文字サイズ", "BT /F2 -10 Tf -1 0 0 -1 10 500 Tm (AB) Tj -10 0 Td (CD) Tj -30 0 Td (EF) Tj ET", "ABCD EF"},
		{"文字間隔", "BT /F2 10 Tf 5 Tc 10 500 Td (AB) Tj 20 0 Td (CD) Tj ET", "ABCD"},
		{"単語間隔", "BT /F2 10 Tf 20 Tw 10 500 Td (A B) Tj 35 0 Td (CD) Tj ET", "A BCD"},
		{"水平倍率", "BT /F2 10 Tf 50 Tz 10 500 Td (AB) Tj 5 0 Td (CD) Tj 10 0 Td (EF) Tj ET", "ABCD EF"},
		{"TJの調整", "BT /F2 10 Tf 10 500 Td [(A) -100 (B) -200 (C) -250 (D) 80 (E)] TJ ET", "ABC DE"},
		{"上付き文字", "BT /F2 10 Tf 10 500 Td (AB) Tj /F2 6 Tf 10 4 Td (2) Tj /F2 10 Tf 3 -4 Td (CD) Tj ET", "AB2CD"},
		{"幅の情報なし", "BT /F3 10 Tf 10 500 Td (iii) Tj 6 0 Td (WWW) Tj 28 0 Td (AB) Tj 100 0 Td (CD) Tj 0 -14 Td (EF) Tj ET", "iiiWWWAB CD\nEF"},
		{"フォントの指定なし", "BT 10 500 Td (AB) Tj 0 -14 Td (CD) Tj ET", "AB\nCD"},
		{"複合フォント", "BT /F4 10 Tf 10 500 Td <00410042> Tj 11 0 Td <00433042> Tj 17 0 Td <0044> Tj 10 0 Td <0045> Tj ET", "ABCあD E"},
		{"Type3", "BT /F5 10 Tf 10 500 Td (AB) Tj 10 0 Td (A) Tj 8 0 Td (B) Tj ET", "ABA B"},
		{"縦書き", "BT /F6 10 Tf 100 500 Td <30423044> Tj 0 -20 Td <3046> Tj -15 20 Td <3048> Tj ET", "あいう\nえ"},
		{"ActualText", "BT /F2 10 Tf 10 500 Td (AB) Tj /Span<</ActualText ( )>>BDC (x) Tj EMC 15 0 Td (CD) Tj " +
			"/Span<</ActualText<FEFF91D1>/MCID 1>>BDC /P BMC (y) Tj EMC (z) Tj EMC 20 0 Td (EF) Tj ET", "AB CD金EF"},
		{"ActualTextのPDFDocEncoding", "BT /F2 10 Tf /Span<</ActualText<9380>/Active true>>BDC (x) Tj EMC ET", "ﬁ•"},
		{"ActualTextの名前付きプロパティ", "BT /F2 10 Tf /Span /P1 BDC (x) Tj EMC ET", "日"},
	} {
		if got := extractText(t, makeLayoutPDF(t, c.content)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// 壊れたコンテンツでも異常終了せず、読める文字は取り出す。
func TestScanContentTextBroken(t *testing.T) {
	font := func(string) *pdfFont { return nil }
	form := func(string, textState) string { return "" }
	for in, want := range map[string]string{
		"Q EMC BT /F 10 Tf Td 1 Tm cm (AB) Tj [ (C) -900 Tj 1 Td (D) Tj ET": "ABC D",
		"BT /F Tf (A) Tj 0 0 0 0 0 0 Tm (B) Tj 0 0 0 0 0 0 Tm (C) Tj":       "ABC",
		"BDC /ActualText (":  "",
		"BT () Tj [] TJ ET ": "",
	} {
		if got := scanContentText([]byte(in), newTextState(), font, form, nil); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
