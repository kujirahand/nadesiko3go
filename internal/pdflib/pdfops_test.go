package pdflib

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

// makeTestPDF は2ページのPDFを作る(1ページ目=first、2ページ目=second)。
func makeTestPDF(t *testing.T, p *Plugin, path, first, second string) {
	t.Helper()
	cmds := p.commands()
	call := func(name string, args ...value.Value) {
		t.Helper()
		if _, err := cmds[name].Fn(nil, args); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	pos := value.ArrayValue(value.NewArray(value.Number(20), value.Number(30)))
	if _, err := cmds["PDF新規作成"].Fn(nil, nil); err != nil {
		t.Fatal(err)
	}
	call("PDF文字描画", value.String(first), pos)
	call("PDFページ追加")
	call("PDF文字描画", value.String(second), pos)
	call("PDF保存", value.String(path))
}

func extractText(t *testing.T, path string) string {
	t.Helper()
	v, err := New().commands()["PDFテキスト抽出"].Fn(nil, []value.Value{value.String(path)})
	if err != nil {
		t.Fatal(err)
	}
	return value.ToString(v)
}

func TestPDFOps(t *testing.T) {
	dir := t.TempDir()
	p := New()
	a, b := filepath.Join(dir, "a.pdf"), filepath.Join(dir, "b.pdf")
	makeTestPDF(t, p, a, "Hello Merge A", "Page Two A")
	makeTestPDF(t, p, b, "Hello Merge B", "Page Two B")
	cmds := p.commands()

	merged := filepath.Join(dir, "merged.pdf")
	files := value.ArrayValue(value.NewArray(value.String(a), value.String(b)))
	if _, err := cmds["PDF結合"].Fn(nil, []value.Value{files, value.String(merged)}); err != nil {
		t.Fatal(err)
	}
	text := extractText(t, merged)
	for _, want := range []string{"Hello Merge A", "Hello Merge B"} {
		if !strings.Contains(text, want) {
			t.Errorf("結合結果に %q がありません: %q", want, text)
		}
	}

	part := filepath.Join(dir, "part.pdf")
	if _, err := cmds["PDF分割"].Fn(nil, []value.Value{value.String(merged), value.String("1-1"), value.String(part)}); err != nil {
		t.Fatal(err)
	}
	text = extractText(t, part)
	if !strings.Contains(text, "Hello Merge A") || strings.Contains(text, "Hello Merge B") || strings.Contains(text, "Page Two") {
		t.Errorf("分割結果が1ページ目のみになっていません: %q", text)
	}

	stamped := filepath.Join(dir, "stamped.pdf")
	d := value.NewDict()
	d.Set("ファイル", value.String(a))
	d.Set("保存先", value.String(stamped))
	d.Set("文字列", value.String("STAMP649"))
	if _, err := cmds["PDF差込"].Fn(nil, []value.Value{value.DictValue(d)}); err != nil {
		t.Fatal(err)
	}
	if text = extractText(t, stamped); !strings.Contains(text, "STAMP649") {
		t.Errorf("差込文字がありません: %q", text)
	}
}

func readFileBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPDFSplitValidation(t *testing.T) {
	dir := t.TempDir()
	p := New()
	a := filepath.Join(dir, "a.pdf")
	makeTestPDF(t, p, a, "First", "Second")
	before := readFileBytes(t, a)
	out := filepath.Join(dir, "out.pdf")
	fn := p.commands()["PDF分割"].Fn
	cases := []struct{ name, pages, dest string }{
		{"保存先が空", "1", ""},
		{"入力と同じ保存先", "1", a},
		{"範囲0", "0", out},
		{"逆順の範囲", "5-2", out},
		{"空の要素", "1,,3", out},
		{"数字以外", "abc", out},
		{"総ページ数超過", "1-3", out},
		{"単一指定で超過", "3", out},
	}
	for _, c := range cases {
		_, err := fn(nil, []value.Value{value.String(a), value.String(c.pages), value.String(c.dest)})
		if err == nil {
			t.Errorf("%s: エラーになりません", c.name)
		}
		if !bytes.Equal(before, readFileBytes(t, a)) {
			t.Fatalf("%s: 入力ファイルが変更されました", c.name)
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Errorf("エラー時に出力ファイルが作られました")
	}
}

func TestPDFMergeDestSameAsInput(t *testing.T) {
	dir := t.TempDir()
	p := New()
	a, b := filepath.Join(dir, "a.pdf"), filepath.Join(dir, "b.pdf")
	makeTestPDF(t, p, a, "A1", "A2")
	makeTestPDF(t, p, b, "B1", "B2")
	before := readFileBytes(t, b)
	files := value.ArrayValue(value.NewArray(value.String(a), value.String(b)))
	if _, err := p.commands()["PDF結合"].Fn(nil, []value.Value{files, value.String(b)}); err == nil {
		t.Fatal("保存先が入力と同じでもエラーになりません")
	}
	if !bytes.Equal(before, readFileBytes(t, b)) {
		t.Error("入力ファイルが変更されました")
	}
}

func TestPDFStampValidation(t *testing.T) {
	dir := t.TempDir()
	p := New()
	a := filepath.Join(dir, "a.pdf")
	makeTestPDF(t, p, a, "First Page", "Second Page")
	fn := p.commands()["PDF差込"].Fn
	run := func(out string, extra map[string]value.Value) error {
		d := value.NewDict()
		d.Set("ファイル", value.String(a))
		d.Set("保存先", value.String(out))
		d.Set("文字列", value.String("STAMP649"))
		for k, v := range extra {
			d.Set(k, v)
		}
		_, err := fn(nil, []value.Value{value.DictValue(d)})
		return err
	}
	out := filepath.Join(dir, "out.pdf")
	bad := map[string]map[string]value.Value{
		"ページ0":    {"ページ": value.Number(0)},
		"ページ-1":   {"ページ": value.Number(-1)},
		"ページ1.5":  {"ページ": value.Number(1.5)},
		"ページabc":  {"ページ": value.String("abc")},
		"サイズ12.5": {"サイズ": value.Number(12.5)},
		"サイズ0":    {"サイズ": value.Number(0)},
		"日本語":     {"文字列": value.String("こんにちは")},
	}
	for name, extra := range bad {
		if err := run(out, extra); err == nil {
			t.Errorf("%s: エラーになりません", name)
		}
	}
	if err := run(a, nil); err == nil {
		t.Error("保存先が入力と同じでもエラーになりません")
	}

	if err := run(out, map[string]value.Value{"ページ": value.Number(2)}); err != nil {
		t.Fatal(err)
	}
	text := extractText(t, out)
	iStamp, iSecond := strings.Index(text, "STAMP649"), strings.Index(text, "Second Page")
	if iStamp < 0 || iSecond < 0 || iStamp < iSecond {
		t.Errorf("差込文字が2ページ目側だけにありません: %q", text)
	}
	if strings.Count(text, "STAMP649") != 1 {
		t.Errorf("差込文字が1回だけ現れる必要があります: %q", text)
	}
}

func TestPDFOpsMissingFile(t *testing.T) {
	dir := t.TempDir()
	none := filepath.Join(dir, "none.pdf")
	out := filepath.Join(dir, "out.pdf")
	cmds := New().commands()
	d := value.NewDict()
	d.Set("ファイル", value.String(none))
	d.Set("保存先", value.String(out))
	d.Set("文字列", value.String("X"))
	files := value.ArrayValue(value.NewArray(value.String(none), value.String(none)))
	cases := map[string][]value.Value{
		"PDF結合":     {files, value.String(out)},
		"PDF分割":     {value.String(none), value.String("1"), value.String(out)},
		"PDFテキスト抽出": {value.String(none)},
		"PDF差込":     {value.DictValue(d)},
	}
	for name, args := range cases {
		if _, err := cmds[name].Fn(nil, args); err == nil {
			t.Errorf("%s: 存在しないファイルでエラーになりません", name)
		}
	}
}
