package pdflib

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/value"
	"golang.org/x/image/font/gofont/goregular"
)

// japaneseTestFont は chars の文字を表示できるテスト用のTrueTypeフォントを作る。
// Goフォント(BSDライセンス)の文字対応表だけを差し替え、字形は英字のものを使う。
func japaneseTestFont(t *testing.T, chars string) []byte {
	t.Helper()
	be := binary.BigEndian
	rs := []rune(chars)
	slices.Sort(rs)
	rs = slices.Compact(rs)
	var ends, starts, deltas, offsets []byte
	for i, r := range rs {
		ends = be.AppendUint16(ends, uint16(r))
		starts = be.AppendUint16(starts, uint16(r))
		deltas = be.AppendUint16(deltas, uint16(36+i-int(r)))
		offsets = be.AppendUint16(offsets, 0)
	}
	ends = be.AppendUint16(ends, 0xFFFF)
	starts = be.AppendUint16(starts, 0xFFFF)
	deltas = be.AppendUint16(deltas, 1)
	offsets = be.AppendUint16(offsets, 0)
	seg := len(rs) + 1
	cmap := []byte{0, 0, 0, 1, 0, 3, 0, 1, 0, 0, 0, 12, 0, 4}
	cmap = be.AppendUint16(cmap, uint16(16+seg*8))
	cmap = append(cmap, 0, 0)
	cmap = be.AppendUint16(cmap, uint16(seg*2))
	cmap = append(cmap, 0, 0, 0, 0, 0, 0)
	cmap = append(cmap, ends...)
	cmap = append(cmap, 0, 0)
	cmap = append(cmap, starts...)
	cmap = append(cmap, deltas...)
	cmap = append(cmap, offsets...)

	font := slices.Clone(goregular.TTF)
	for len(font)%4 != 0 {
		font = append(font, 0)
	}
	for i := 12; i < 12+int(be.Uint16(font[4:]))*16; i += 16 {
		if string(font[i:i+4]) == "cmap" {
			be.PutUint32(font[i+8:], uint32(len(font)))
			be.PutUint32(font[i+12:], uint32(len(cmap)))
			return append(font, cmap...)
		}
	}
	t.Fatal("cmapがありません")
	return nil
}

// toTTC はTrueTypeフォント1つだけを含むTTCを作る。
func toTTC(font []byte) []byte {
	be := binary.BigEndian
	font = slices.Clone(font)
	for i := 12; i < 12+int(be.Uint16(font[4:]))*16; i += 16 {
		be.PutUint32(font[i+8:], be.Uint32(font[i+8:])+16)
	}
	return append([]byte("ttcf\x00\x01\x00\x00\x00\x00\x00\x01\x00\x00\x00\x10"), font...)
}

func stamp(p *Plugin, entries map[string]value.Value) error {
	d := value.NewDict()
	for k, v := range entries {
		d.Set(k, v)
	}
	_, err := p.commands()["PDF差込"].Fn(nil, []value.Value{value.DictValue(d)})
	return err
}

func TestPDFStampJapanese(t *testing.T) {
	const text = "株式会社サンプル\nABC御中"
	dir := t.TempDir()
	p := New()
	in, out := filepath.Join(dir, "in.pdf"), filepath.Join(dir, "out.pdf")
	makeTestPDF(t, p, in, "First Page", "Second Page")
	ttf := japaneseTestFont(t, strings.ReplaceAll(text, "\n", ""))
	for name, font := range map[string][]byte{"font.ttf": ttf, "font.ttc": toTTC(ttf)} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, font, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, pos := range []value.Value{value.Undefined(), value.ArrayValue(value.NewArray(value.Number(100), value.Number(300)))} {
			entries := map[string]value.Value{
				"ファイル": value.String(in), "保存先": value.String(out), "文字列": value.String(text),
				"フォント": value.String(path), "ページ": value.Number(2), "サイズ": value.Number(12),
			}
			if _, ok := pos.Array(); ok {
				entries["位置"] = pos
			}
			if err := stamp(p, entries); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got, want := extractText(t, out), "First Page\nSecond Page\n"+text; got != want {
				t.Errorf("%s: got %q, want %q", name, got, want)
			}
		}
	}
}

func TestPDFStampFontErrors(t *testing.T) {
	dir := t.TempDir()
	p := New()
	in, out := filepath.Join(dir, "in.pdf"), filepath.Join(dir, "out.pdf")
	makeTestPDF(t, p, in, "First", "Second")
	good := japaneseTestFont(t, "日本")
	restricted := slices.Clone(good)
	be := binary.BigEndian
	for i := 12; i < 12+int(be.Uint16(restricted[4:]))*16; i += 16 {
		if string(restricted[i:i+4]) == "OS/2" {
			be.PutUint16(restricted[be.Uint32(restricted[i+8:])+8:], 2)
		}
	}
	for _, c := range []struct {
		name, text string
		font       []byte
		want       string
	}{
		{"未指定", "日本", nil, "『フォント』"},
		{"ファイルなし", "日本", nil, "見つかりません"},
		{"空", "日本", []byte{}, "TrueType形式"},
		{"フォント以外", "日本", []byte("これはフォントではありません"), "TrueType形式"},
		{"OTF", "日本", append([]byte("OTTO"), good[4:]...), "CFF形式"},
		{"途中で切れている", "日本", good[:len(good)/2], "壊れています"},
		{"目録だけ", "日本", good[:20], "壊れています"},
		{"TTCの位置が不正", "日本", []byte("ttcf\x00\x01\x00\x00\x00\x00\x00\x01\xFF\xFF\xFF\xFF"), "壊れています"},
		{"埋め込み禁止", "日本", restricted, "許可されていない"},
		{"字形がない", "日本語", good, "『語』"},
		{"U+FFFF超", "𠮷", good, "『𠮷』"},
	} {
		path := filepath.Join(dir, c.name)
		if c.font != nil {
			if err := os.WriteFile(path, c.font, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if c.name == "未指定" {
			path = ""
		}
		err := stamp(p, map[string]value.Value{
			"ファイル": value.String(in), "保存先": value.String(out),
			"文字列": value.String(c.text), "フォント": value.String(path),
		})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %q を含むエラーになりません: %v", c.name, c.want, err)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("%s: エラー時に出力ファイルが作られました", c.name)
		}
	}
}

func TestPDFStampMissingKeys(t *testing.T) {
	err := stamp(New(), map[string]value.Value{"ファイル": value.String("a.pdf"), "保存先": value.String("b.pdf")})
	if err == nil || !strings.Contains(err.Error(), "『文字列』") {
		t.Errorf("必須キーの不足がエラーになりません: %v", err)
	}
}
