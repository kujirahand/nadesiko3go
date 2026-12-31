package pdflib

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestParseToUnicode(t *testing.T) {
	m := parseToUnicode([]byte(`/CMapName /Test def
1 begincodespacerange <0000> <FFFF> endcodespacerange
4 beginbfchar
<0001> <65E5>
<0002> <672C8A9E> % 1コードに2文字
<0003> <D842DFB7>
<0004> /space
endbfchar
4 beginbfrange
<0010> <0012> <3042>
<0020> <0022> [<6F22> <5B57> <00660069>]
<0030> <0031> <D83DDE00>
<0040> <0041> <00410030>
endbfrange`))
	if m == nil {
		t.Fatal("解析できません")
	}
	f := &pdfFont{cmap: m, codeLen: 2}
	for _, c := range []struct{ in, want string }{
		{"00010002", "日本語"},
		{"0003", "𠮷"},
		{"001000110012", "あぃい"},
		{"002000210022", "漢字fi"},
		{"00300031", "😀😁"},
		{"00400041", "A0A1"},
		{"00019999", "日\uFFFD"}, // 割り当ての無いコード
		{"000100", "日\uFFFD"},   // 末尾の半端なバイト
	} {
		if got := f.decode(decodeHexString([]byte(c.in))); got != c.want {
			t.Errorf("%s: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestToUnicodeMixedCodeLength(t *testing.T) {
	m := parseToUnicode([]byte(`2 begincodespacerange <00> <80> <8140> <9FFC> endcodespacerange
2 beginbfchar <41> <0041> <82A0> <3042> endbfchar`))
	f := &pdfFont{cmap: m}
	if got := f.decode([]byte{0x41, 0x82, 0xA0, 0x41}); got != "AあA" {
		t.Errorf("got %q", got)
	}
}

// 値が同じでもバイト長の違うコードは、別の文字として扱う。
func TestToUnicodeSameValueDifferentLength(t *testing.T) {
	const spaces = "2 begincodespacerange <80> <FF> <0080> <00FF> endcodespacerange "
	for name, body := range map[string]string{
		"bfchar":       "2 beginbfchar <80> <0041> <0080> <3042> endbfchar",
		"bfchar逆順":     "2 beginbfchar <0080> <3042> <80> <0041> endbfchar",
		"bfrange":      "2 beginbfrange <80> <81> <0041> <0080> <0081> <3042> endbfrange",
		"bfrange配列":    "2 beginbfrange <80> <80> [<0041>] <0080> <0080> [<3042>] endbfrange",
		"bfcharと範囲の混在": "1 beginbfchar <80> <0041> endbfchar 1 beginbfrange <0080> <0081> <3042> endbfrange",
	} {
		f := &pdfFont{cmap: parseToUnicode([]byte(spaces + body))}
		// 2回目は検索済みの範囲のキャッシュを通る
		for range 2 {
			if got := f.decode([]byte{0x80, 0x00, 0x80}); got != "Aあ" {
				t.Errorf("%s: got %q, want %q", name, got, "Aあ")
			}
		}
	}
	// 片方の長さにしか割り当てが無ければ、もう片方には流用しない
	f := &pdfFont{cmap: parseToUnicode([]byte(spaces + "1 beginbfchar <80> <0041> endbfchar"))}
	if got := f.decode([]byte{0x80, 0x00, 0x80}); got != "A\uFFFD" {
		t.Errorf("got %q", got)
	}
}

// コード長が固定のフォントでは、CMap側の長さの書き方が違っていても読む。
func TestToUnicodeFixedLengthMismatch(t *testing.T) {
	m := parseToUnicode([]byte("1 beginbfchar <0041> <3042> endbfchar"))
	if got := (&pdfFont{cmap: m, codeLen: 1}).decode([]byte{0x41}); got != "あ" {
		t.Errorf("got %q", got)
	}
}

// 上位・下位サロゲートが別々の文字コードでも1文字に復元する。
func TestToUnicodeSplitSurrogate(t *testing.T) {
	m := parseToUnicode([]byte(`1 beginbfrange <0000> <FFFF> <0000> endbfrange`))
	f := &pdfFont{cmap: m, codeLen: 2}
	if got := f.decode([]byte{0xD8, 0x3D, 0xDE, 0x00, 0x30, 0x42}); got != "😀あ" {
		t.Errorf("got %q", got)
	}
}

func TestParseToUnicodeBroken(t *testing.T) {
	for _, s := range []string{
		"", "garbage", "beginbfchar", "beginbfchar <00", "beginbfchar <0001>",
		"beginbfrange <0001> <0002> [", "beginbfrange <0002> <0001> <0041> endbfrange",
		"beginbfchar <> <> <0102030405> <0041> endbfchar", "beginbfrange ] ] ( [ endbfrange",
	} {
		if m := parseToUnicode([]byte(s)); m != nil {
			t.Errorf("%q: 割り当てが無いのにnilになりません", s)
		}
	}
	// 途中が壊れていても、残りの有効な割り当ては使う
	m := parseToUnicode([]byte("beginbfchar <0001> endbfchar beginbfchar <0002> <3042> endbfchar"))
	if got := (&pdfFont{cmap: m, codeLen: 2}).decode([]byte{0, 2}); got != "あ" {
		t.Errorf("got %q", got)
	}
}

// writeRawPDF はオブジェクト本体(1番から順。1番がCatalog)からPDFを組み立てる。
func writeRawPDF(t *testing.T, objs []string) string {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	path := filepath.Join(t.TempDir(), "raw.pdf")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func rawStream(dict, body string) string {
	return fmt.Sprintf("<<%s/Length %d>>\nstream\n%s\nendstream", dict, len(body), body)
}

// makeCMapPDF は、同じ文字コードを別の文字に割り当てた2つの日本語フォントと
// Helveticaを使うPDFを作る。
func makeCMapPDF(t *testing.T, content, form, cmap1 string) string {
	t.Helper()
	const cid = "<</Type/Font/Subtype/CIDFontType2/BaseFont/Test/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>/FontDescriptor 11 0 R/DW 1000>>"
	type0 := func(toUnicode int) string {
		return fmt.Sprintf("<</Type/Font/Subtype/Type0/BaseFont/Test/Encoding/Identity-H/DescendantFonts[10 0 R]/ToUnicode %d 0 R>>", toUnicode)
	}
	return writeRawPDF(t, []string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 300]/Contents 4 0 R/Resources<</Font<</F1 5 0 R/F2 6 0 R/F3 12 0 R>>/XObject<</X1 9 0 R>>>>>>",
		rawStream("", content),
		type0(7),
		type0(8),
		rawStream("", cmap1),
		rawStream("", "1 begincodespacerange <0000> <FFFF> endcodespacerange 1 beginbfchar <0001> <8A9E> endbfchar"),
		// フォーム側では F1 がページの F2 を指す
		rawStream("/Type/XObject/Subtype/Form/BBox[0 0 300 300]/Resources<</Font<</F1 6 0 R>>>>", form),
		cid,
		"<</Type/FontDescriptor/FontName/Test/Flags 4/FontBBox[0 0 1000 1000]/ItalicAngle 0/Ascent 800/Descent -200/CapHeight 700/StemV 80>>",
		"<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>",
	})
}

const testCMap = "1 begincodespacerange <0000> <FFFF> endcodespacerange 1 beginbfrange <0001> <0002> [<65E5> <672C>] endbfrange"

func TestPDFExtractToUnicode(t *testing.T) {
	content := "BT /F1 12 Tf <00010002> Tj /F2 12 Tf [<0001>] TJ /F3 12 Tf (ABC) Tj ET\n" +
		"/F1 12 Tf q /F2 12 Tf BT 61 0 Td <0001> Tj ET Q BT 73 0 Td <0001> Tj ET /X1 Do BT <0002> Tj ET"
	// フォームは呼び出し元のフォント(F1)を引き継ぎ、自身のF1に切り替えても外へ影響しない
	form := "BT <0001> Tj /F1 12 Tf <0001> Tj ET"
	got := extractText(t, makeCMapPDF(t, content, form, testCMap))
	if want := "日本語ABC語日\n日語\n本"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPDFExtractBrokenToUnicode(t *testing.T) {
	path := makeCMapPDF(t, "BT /F1 12 Tf (AB) Tj /F9 12 Tf (CD) Tj ET", "", "beginbfchar <00")
	if got := extractText(t, path); got != "ABCD" {
		t.Errorf("got %q", got)
	}
}
