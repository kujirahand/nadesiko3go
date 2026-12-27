package officelib

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

const testDocumentXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
<w:p><w:r><w:t>宛名: {{氏</w:t></w:r><w:r><w:t>名}} 様</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>{{金額}}</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
<w:p><w:r><w:t>{{未定義}}</w:t></w:r></w:p>
</w:body></w:document>`

func writeTestDocx(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"[Content_Types].xml": `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
		"word/document.xml":   testDocumentXML,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWordMerge(t *testing.T) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.docx"), filepath.Join(dir, "out.docx")
	writeTestDocx(t, in)
	d := value.NewDict()
	d.Set("氏名", value.String("山田 & 太郎"))
	d.Set("金額", value.Number(1200))

	fn := New().commands()["ワード差込保存"].Fn
	got, err := fn(nil, []value.Value{value.String(in), value.DictValue(d), value.String(out)})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := got.Number(); n != 2 {
		t.Fatalf("置換件数 = %v, want 2", n)
	}

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var doc string
	for _, f := range zr.File {
		if f.Name != "word/document.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		doc = string(b)
	}
	if !strings.Contains(doc, "山田 &amp; 太郎") || !strings.Contains(doc, "1200") {
		t.Errorf("置換後の値がありません: %s", doc)
	}
	if strings.Contains(doc, "{{氏名}}") || strings.Contains(doc, "{{金額}}") {
		t.Errorf("プレースホルダが残っています: %s", doc)
	}
	if !strings.Contains(doc, "{{未定義}}") {
		t.Errorf("辞書に無いキーは残す必要があります: %s", doc)
	}
}

func writeTestZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mergeDocXML は本文XMLを持つdocxを作って差し込み、結果のdocument.xmlを返す。
func mergeDocXML(t *testing.T, bodyXML string, d *value.Dict) string {
	t.Helper()
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.docx"), filepath.Join(dir, "out.docx")
	writeTestZip(t, in, map[string]string{
		"word/document.xml": `<w:document xmlns:w="x"><w:body>` + bodyXML + `</w:body></w:document>`,
	})
	fn := New().commands()["ワード差込保存"].Fn
	if _, err := fn(nil, []value.Value{value.String(in), value.DictValue(d), value.String(out)}); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			b, _ := io.ReadAll(rc)
			return string(b)
		}
	}
	t.Fatal("document.xml がありません")
	return ""
}

func TestWordMergeKeepsOutsideText(t *testing.T) {
	d := value.NewDict()
	d.Set("氏名", value.String("山田"))
	doc := mergeDocXML(t, `<w:p><w:r><w:t>氏名：</w:t></w:r><w:r><w:t>{{氏名}}</w:t></w:r><w:r><w:t> 様</w:t></w:r></w:p>`, d)
	for _, want := range []string{"氏名：", "山田", " 様"} {
		if !strings.Contains(doc, want) {
			t.Errorf("%q がありません: %s", want, doc)
		}
	}
	if strings.Contains(doc, "{{") {
		t.Errorf("プレースホルダが残っています: %s", doc)
	}
	// プレースホルダを含まない run は書き換えない
	if !strings.Contains(doc, "<w:t>氏名：</w:t>") || !strings.Contains(doc, "<w:t> 様</w:t>") {
		t.Errorf("範囲外のrunが変更されています: %s", doc)
	}
}

func TestWordMergeSplitPlaceholderKeepsNeighbors(t *testing.T) {
	d := value.NewDict()
	d.Set("氏名", value.String("山田"))
	doc := mergeDocXML(t, `<w:p><w:r><w:t>宛名: {{氏</w:t></w:r><w:r><w:t>名}} 様</w:t></w:r></w:p>`, d)
	if !strings.Contains(doc, "宛名: 山田") || !strings.Contains(doc, "> 様</w:t>") {
		t.Errorf("またがる置換の前後の文字が保持されていません: %s", doc)
	}
}

func TestWordMergeNumericCharRef(t *testing.T) {
	d := value.NewDict()
	d.Set("氏名", value.String("山田"))
	// &#x6C0F; = 氏、&#21517; = 名
	doc := mergeDocXML(t, `<w:p><w:r><w:t>{{&#x6C0F;&#21517;}}</w:t></w:r></w:p>`, d)
	if !strings.Contains(doc, "山田") || strings.Contains(doc, "{{") {
		t.Errorf("数値文字参照を含むプレースホルダを置換できません: %s", doc)
	}
}

func TestWordMergeStripsControlChars(t *testing.T) {
	d := value.NewDict()
	d.Set("値", value.String("a\x01b\x0bc\td"))
	doc := mergeDocXML(t, `<w:p><w:r><w:t>{{値}}</w:t></w:r></w:p>`, d)
	if !strings.Contains(doc, "abc\td") {
		t.Errorf("制御文字が除去されていません: %q", doc)
	}
}

func TestWordMergeInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	fn := New().commands()["ワード差込保存"].Fn
	call := func(in, out string) error {
		_, err := fn(nil, []value.Value{value.String(in), value.DictValue(value.NewDict()), value.String(out)})
		return err
	}
	good := filepath.Join(dir, "good.docx")
	writeTestDocx(t, good)
	before, _ := os.ReadFile(good)
	if err := call(good, good); err == nil {
		t.Error("保存先がテンプレートと同じでもエラーになりません")
	}
	if err := call(good, ""); err == nil {
		t.Error("保存先が空でもエラーになりません")
	}
	if after, _ := os.ReadFile(good); !bytes.Equal(before, after) {
		t.Error("テンプレートが変更されました")
	}

	noDoc := filepath.Join(dir, "nodoc.docx")
	writeTestZip(t, noDoc, map[string]string{"hello.txt": "x"})
	out := filepath.Join(dir, "out.docx")
	if err := call(noDoc, out); err == nil {
		t.Error("word/document.xml の無いZIPでエラーになりません")
	}
	evil := filepath.Join(dir, "evil.docx")
	writeTestZip(t, evil, map[string]string{"word/document.xml": testDocumentXML, "../evil.txt": "x"})
	if err := call(evil, out); err == nil {
		t.Error("危険なエントリ名でエラーになりません")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("エラー時に出力ファイルが作られました")
	}
}

func TestWordMergeMissingTemplate(t *testing.T) {
	fn := New().commands()["ワード差込保存"].Fn
	dir := t.TempDir()
	_, err := fn(nil, []value.Value{
		value.String(filepath.Join(dir, "none.docx")), value.DictValue(value.NewDict()),
		value.String(filepath.Join(dir, "out.docx")),
	})
	if err == nil {
		t.Fatal("存在しないテンプレートでエラーになりませんでした")
	}
}
