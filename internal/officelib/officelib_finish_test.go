package officelib_test

import (
	"archive/zip"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/officelib"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
	"github.com/xuri/excelize/v2"
)

// finishEnv は仕上げ命令のテスト用に命令呼び出しを短くする。
type finishEnv struct {
	t     *testing.T
	impls map[string]stdlib.Impl
}

func newFinishEnv(t *testing.T) *finishEnv {
	t.Helper()
	e := &finishEnv{t: t, impls: officelib.New().Impls()}
	e.call("エクセル新規ブック")
	return e
}

func (e *finishEnv) call(name string, args ...value.Value) value.Value {
	e.t.Helper()
	v, err := e.impls[name](nil, args)
	if err != nil {
		e.t.Fatalf("%s failed: %v", name, err)
	}
	return v
}

func (e *finishEnv) callErr(name string, args ...value.Value) error {
	e.t.Helper()
	_, err := e.impls[name](nil, args)
	return err
}

func (e *finishEnv) set(cell string, v value.Value) {
	e.t.Helper()
	e.call("エクセルセル設定", value.String(cell), v)
}

func (e *finishEnv) get(cell string) value.Value {
	e.t.Helper()
	return e.call("エクセルセル取得", value.String(cell))
}

// save は保存して、excelizeで開き直したファイルを返す。
func (e *finishEnv) save() (string, *excelize.File) {
	e.t.Helper()
	path := filepath.Join(e.t.TempDir(), "finish.xlsx")
	e.call("エクセル保存", value.String(path))
	f, err := excelize.OpenFile(path)
	if err != nil {
		e.t.Fatalf("保存したファイルを開けません: %v", err)
	}
	e.t.Cleanup(func() { f.Close() })
	return path, f
}

func s(v string) value.Value  { return value.String(v) }
func n(v float64) value.Value { return value.Number(v) }

func wantString(t *testing.T, label string, got value.Value, want string) {
	t.Helper()
	if value.ToString(got) != want {
		t.Fatalf("%s = %q, want %q", label, value.ToString(got), want)
	}
}

func TestExcelFormula(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", n(1))
	e.set("A2", n(2))
	e.set("A3", n(3))
	e.call("エクセル数式設定", s("A4"), s("=SUM(A1:A3)"))
	e.call("エクセル数式設定", s("B4"), s("SUM(A1:A3)")) // 「=」なしでも設定できる

	for _, cell := range []string{"A4", "B4"} {
		got := e.get(cell)
		if num, ok := got.Number(); !ok || num != 6 {
			t.Fatalf("%s = %v, want 6", cell, got)
		}
	}

	_, f := e.save()
	for _, cell := range []string{"A4", "B4"} {
		formula, err := f.GetCellFormula("Sheet1", cell)
		if err != nil || formula != "SUM(A1:A3)" {
			t.Fatalf("%s formula = %q, %v; want SUM(A1:A3)", cell, formula, err)
		}
	}

	// 値の入ったセルへ数式を上書きしても、古い値ではなく計算結果が返る
	e.set("D1", n(100))
	e.call("エクセル数式設定", s("D1"), s("=1+1"))
	if num, ok := e.get("D1").Number(); !ok || num != 2 {
		t.Fatalf("数値セルへの数式上書き D1 = %v, want 2", e.get("D1"))
	}
	e.set("D2", s("古い文字列"))
	e.call("エクセル数式設定", s("D2"), s("=1+1"))
	if num, ok := e.get("D2").Number(); !ok || num != 2 {
		t.Fatalf("文字列セルへの数式上書き D2 = %v, want 2", e.get("D2"))
	}

	if err := e.callErr("エクセル数式設定", s("C1"), s("")); err == nil {
		t.Fatal("空の数式でエラーになるべき")
	}
	if err := e.callErr("エクセル数式設定", s("C1"), s("=")); err == nil {
		t.Fatal("「=」だけの数式でエラーになるべき")
	}
}

func TestExcelBorder(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("名前"))
	e.set("B1", s("点数"))
	e.call("エクセル罫線設定", s("A1:B1"), s("細線"))

	_, f := e.save()
	for _, cell := range []string{"A1", "B1"} {
		id, err := f.GetCellStyle("Sheet1", cell)
		if err != nil {
			t.Fatal(err)
		}
		style, err := f.GetStyle(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(style.Border) != 4 {
			t.Fatalf("%s border count = %d, want 4", cell, len(style.Border))
		}
		for _, bd := range style.Border {
			if bd.Style != 1 {
				t.Fatalf("%s border %s style = %d, want 1", cell, bd.Type, bd.Style)
			}
		}
	}

	// 英語名と単一セルも受け付ける
	e.call("エクセル罫線設定", s("C1"), s("double"))

	err := e.callErr("エクセル罫線設定", s("A1"), s("ギザギザ"))
	if err == nil || !strings.Contains(err.Error(), "ギザギザ") {
		t.Fatalf("不明な線種はエラーになるべき: %v", err)
	}
}

func TestExcelMerge(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("見出し"))
	e.call("エクセルセル結合", s("A1:C1"))

	_, f := e.save()
	merges, err := f.GetMergeCells("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if len(merges) != 1 || merges[0].GetStartAxis() != "A1" || merges[0].GetEndAxis() != "C1" {
		t.Fatalf("merges = %v, want [A1:C1]", merges)
	}
	if ref := merges[0][0]; ref != "A1:C1" {
		t.Fatalf("merge ref = %q, want A1:C1", ref)
	}

	e.call("エクセルセル結合解除", s("A1:C1"))
	_, f2 := e.save()
	merges, err = f2.GetMergeCells("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if len(merges) != 0 {
		t.Fatalf("結合解除後の結合数 = %d, want 0", len(merges))
	}

	if err := e.callErr("エクセルセル結合", s("A1")); err == nil {
		t.Fatal("「:」のない範囲はエラーになるべき")
	}
	if err := e.callErr("エクセルセル結合解除", s("A1")); err == nil {
		t.Fatal("「:」のない範囲はエラーになるべき")
	}
	for _, bad := range []string{"A1:B2:C3", "A1:", ":B2"} {
		if err := e.callErr("エクセルセル結合", s(bad)); err == nil {
			t.Fatalf("範囲 %q はエラーになるべき", bad)
		}
		if err := e.callErr("エクセルセル結合解除", s(bad)); err == nil {
			t.Fatalf("範囲 %q はエラーになるべき", bad)
		}
	}
}

func TestExcelRows(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("上"))
	e.set("A2", s("下"))

	e.call("エクセル行挿入", n(2))
	wantString(t, "A1", e.get("A1"), "上")
	wantString(t, "A2", e.get("A2"), "")
	wantString(t, "A3", e.get("A3"), "下")

	_, f := e.save()
	if v, _ := f.GetCellValue("Sheet1", "A3"); v != "下" {
		t.Fatalf("保存後の A3 = %q, want 下", v)
	}
	if v, _ := f.GetCellValue("Sheet1", "A2"); v != "" {
		t.Fatalf("保存後の A2 = %q, want 空", v)
	}

	e.call("エクセル行削除", n(2))
	wantString(t, "A2", e.get("A2"), "下")
	_, f2 := e.save()
	if v, _ := f2.GetCellValue("Sheet1", "A2"); v != "下" {
		t.Fatalf("保存後の A2 = %q, want 下", v)
	}

	// 複数行は命令を繰り返して削除する
	e.set("A3", s("三"))
	e.set("A4", s("四"))
	e.call("エクセル行削除", n(2))
	e.call("エクセル行削除", n(2))
	wantString(t, "A2", e.get("A2"), "四")

	for _, bad := range []float64{0, 1.5, excelize.TotalRows + 1} {
		if err := e.callErr("エクセル行挿入", n(bad)); err == nil {
			t.Fatalf("行番号 %v はエラーになるべき", bad)
		}
		if err := e.callErr("エクセル行削除", n(bad)); err == nil {
			t.Fatalf("行番号 %v はエラーになるべき", bad)
		}
	}
}

func TestExcelCols(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("左"))
	e.set("B1", s("右"))

	e.call("エクセル列挿入", s("B"))
	wantString(t, "A1", e.get("A1"), "左")
	wantString(t, "B1", e.get("B1"), "")
	wantString(t, "C1", e.get("C1"), "右")

	_, f := e.save()
	if v, _ := f.GetCellValue("Sheet1", "C1"); v != "右" {
		t.Fatalf("保存後の C1 = %q, want 右", v)
	}

	e.call("エクセル列削除", s("B"))
	wantString(t, "B1", e.get("B1"), "右")
	_, f2 := e.save()
	if v, _ := f2.GetCellValue("Sheet1", "B1"); v != "右" {
		t.Fatalf("保存後の B1 = %q, want 右", v)
	}

	// 列は数値でも指定できる
	e.call("エクセル列挿入", n(2))
	wantString(t, "C1", e.get("C1"), "右")

	if err := e.callErr("エクセル列挿入", s("1B")); err == nil {
		t.Fatal("不正な列名はエラーになるべき")
	}
	for _, bad := range []value.Value{n(0), n(1.5), n(excelize.MaxColumns + 1), s("XFE")} {
		if err := e.callErr("エクセル列挿入", bad); err == nil {
			t.Fatalf("列 %v はエラーになるべき", bad)
		}
		if err := e.callErr("エクセル列削除", bad); err == nil {
			t.Fatalf("列 %v はエラーになるべき", bad)
		}
	}
}

func TestExcelCopySheet(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("元の値"))

	got := e.call("エクセルシートコピー", s("Sheet1"), s("コピー"))
	wantString(t, "戻り値", got, "コピー")

	arr, ok := e.call("エクセルシート列挙").Array()
	if !ok || arr.Len() != 2 {
		t.Fatalf("シート列挙 = %v", arr)
	}
	wantString(t, "シート1", arr.Get(0), "Sheet1")
	wantString(t, "シート2", arr.Get(1), "コピー")

	// コピー後は新シートに注目している
	wantString(t, "コピー側のA1", e.get("A1"), "元の値")

	_, f := e.save()
	if v, _ := f.GetCellValue("コピー", "A1"); v != "元の値" {
		t.Fatalf("保存後のコピー側 A1 = %q", v)
	}

	err := e.callErr("エクセルシートコピー", s("存在しない"), s("X"))
	if err == nil || !strings.Contains(err.Error(), "存在しない") {
		t.Fatalf("存在しない元シートはエラーになるべき: %v", err)
	}

	// 既存名へのコピーはエラーで、コピー先の既存データは保持される
	e.call("エクセルシート名変更", s("Sheet1"), s("元"))
	e.call("エクセルシートコピー", s("元"), s("別")) // 別 に注目
	e.set("A1", s("別の値"))
	err = e.callErr("エクセルシートコピー", s("元"), s("別"))
	if err == nil || !strings.Contains(err.Error(), "既に存在") {
		t.Fatalf("既存名へのコピーはエラーになるべき: %v", err)
	}
	wantString(t, "別のA1", e.get("A1"), "別の値")
}

func TestExcelRenameSheet(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("値"))
	e.call("エクセルシート名変更", s("Sheet1"), s("集計"))

	arr, ok := e.call("エクセルシート列挙").Array()
	if !ok || arr.Len() != 1 {
		t.Fatalf("シート列挙 = %v", arr)
	}
	wantString(t, "シート名", arr.Get(0), "集計")

	// 注目シートのままセル取得できる
	wantString(t, "A1", e.get("A1"), "値")

	_, f := e.save()
	if v, _ := f.GetCellValue("集計", "A1"); v != "値" {
		t.Fatalf("保存後の集計 A1 = %q", v)
	}

	if err := e.callErr("エクセルシート名変更", s("存在しない"), s("X")); err == nil {
		t.Fatal("存在しないシートはエラーになるべき")
	}
}

func TestExcelRenameSheetCases(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("一"))
	e.call("エクセルシートコピー", s("Sheet1"), s("Sheet2")) // Sheet2 に注目

	// 重複名への変更はエラー
	err := e.callErr("エクセルシート名変更", s("Sheet2"), s("Sheet1"))
	if err == nil || !strings.Contains(err.Error(), "既に存在") {
		t.Fatalf("重複名への変更はエラーになるべき: %v", err)
	}

	// 非注目シート（Sheet1）の変更。注目はSheet2のまま
	e.call("エクセルシート名変更", s("Sheet1"), s("元"))
	wantString(t, "注目シートのA1", e.get("A1"), "一")
	arr, _ := e.call("エクセルシート列挙").Array()
	wantString(t, "シート1", arr.Get(0), "元")
	wantString(t, "シート2", arr.Get(1), "Sheet2")

	// 大文字小文字違いの旧名指定でも変更できる
	e.call("エクセルシート名変更", s("sheet2"), s("新"))
	arr, _ = e.call("エクセルシート列挙").Array()
	wantString(t, "シート2", arr.Get(1), "新")
	wantString(t, "注目シートのA1", e.get("A1"), "一")

	// 大文字小文字だけの変更は許す
	e.call("エクセルシート名変更", s("新"), s("新"))
}

func TestExcelFilter(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("名前"))
	e.set("B1", s("点数"))
	e.set("A2", s("田中"))
	e.set("B2", n(80))
	e.call("エクセルフィルタ設定", s("A1:B2"))

	path, _ := e.save()
	if got := autoFilterRef(t, readSheetXML(t, path)); got != "A1:B2" {
		t.Fatalf("autoFilter ref = %q, want A1:B2", got)
	}

	for _, bad := range []string{"A1:B2:C3", "A1:", ":B2", "A1"} {
		if err := e.callErr("エクセルフィルタ設定", s(bad)); err == nil {
			t.Fatalf("範囲 %q はエラーになるべき", bad)
		}
	}
}

var autoFilterRefRe = regexp.MustCompile(`<autoFilter[^>]*\sref="([^"]*)"`)

// autoFilterRef はシートXMLからautoFilterのrefを取り出す。excelizeは「$A$1:$B$2」と書くので$を除く。
func autoFilterRef(t *testing.T, xml string) string {
	t.Helper()
	m := autoFilterRefRe.FindStringSubmatch(xml)
	if m == nil {
		t.Fatalf("シートXMLに autoFilter がありません:\n%s", xml)
	}
	return strings.ReplaceAll(m[1], "$", "")
}

// styleOf はセルのスタイルを取得する。
func styleOf(t *testing.T, f *excelize.File, cell string) *excelize.Style {
	t.Helper()
	id, err := f.GetCellStyle("Sheet1", cell)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.GetStyle(id)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// readSheetXML はxlsxの1枚目のシートXMLを文字列で返す。
func readSheetXML(t *testing.T, path string) string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if zf.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	t.Fatal("xl/worksheets/sheet1.xml がありません")
	return ""
}

func TestExcelFreezePanes(t *testing.T) {
	e := newFinishEnv(t)
	for _, tc := range []struct {
		cell   string
		x, y   int
		active string
	}{
		{"A2", 0, 1, "bottomLeft"},
		{"B1", 1, 0, "topRight"},
		{"B2", 1, 1, "bottomRight"},
	} {
		e.call("エクセルウィンドウ枠固定", s(tc.cell))
		_, f := e.save()
		panes, err := f.GetPanes("Sheet1")
		if err != nil {
			t.Fatal(err)
		}
		if !panes.Freeze || panes.XSplit != tc.x || panes.YSplit != tc.y || panes.ActivePane != tc.active {
			t.Fatalf("%s: panes = %+v, want XSplit=%d YSplit=%d ActivePane=%s", tc.cell, panes, tc.x, tc.y, tc.active)
		}
	}

	// A1 を指定すると固定が解除される
	e.call("エクセルウィンドウ枠固定", s("A1"))
	_, f2 := e.save()
	panes, err := f2.GetPanes("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if panes.Freeze {
		t.Fatalf("A1 指定で固定が解除されるべき: %+v", panes)
	}
}

func TestExcelFinishScenario(t *testing.T) {
	e := newFinishEnv(t)
	e.set("A1", s("商品"))
	e.set("B1", s("金額"))
	e.set("A2", s("りんご"))
	e.set("B2", n(100))
	e.set("A3", s("みかん"))
	e.set("B3", n(200))

	e.call("エクセル背景色設定", s("A1:B1"), s("水色"))
	e.call("エクセル罫線設定", s("A1:B1"), s("太線"))
	e.call("エクセルフィルタ設定", s("A1:B3"))
	e.call("エクセルウィンドウ枠固定", s("A2"))
	e.set("A4", s("合計"))
	e.call("エクセル数式設定", s("B4"), s("=SUM(B2:B3)"))

	path, f := e.save()

	if v, _ := f.GetCellValue("Sheet1", "A1"); v != "商品" {
		t.Fatalf("A1 = %q", v)
	}
	if formula, _ := f.GetCellFormula("Sheet1", "B4"); formula != "SUM(B2:B3)" {
		t.Fatalf("B4 formula = %q", formula)
	}
	panes, err := f.GetPanes("Sheet1")
	if err != nil || !panes.Freeze || panes.YSplit != 1 || panes.XSplit != 0 {
		t.Fatalf("panes = %+v, %v", panes, err)
	}
	if got := autoFilterRef(t, readSheetXML(t, path)); got != "A1:B3" {
		t.Fatalf("autoFilter ref = %q, want A1:B3", got)
	}
	// 背景色と罫線が両方残っている
	style := styleOf(t, f, "A1")
	if len(style.Fill.Color) == 0 {
		t.Fatalf("A1 の背景色が消えています: %+v", style.Fill)
	}
	if len(style.Border) != 4 {
		t.Fatalf("A1 の罫線が4辺ありません: %+v", style.Border)
	}

	// gonakoで開き直しても壊れておらず、数式の結果が読める
	e.call("エクセル閉")
	e.call("エクセル開", s(path))
	wantString(t, "A1", e.get("A1"), "商品")
	if num, ok := e.get("B4").Number(); !ok || num != 300 {
		t.Fatalf("B4 = %v, want 300", e.get("B4"))
	}
}

func TestExcelFinishNoBook(t *testing.T) {
	impls := officelib.New().Impls()
	cases := map[string][]value.Value{
		"エクセル数式設定":     {s("A1"), s("=1+1")},
		"エクセル罫線設定":     {s("A1:B1"), s("細線")},
		"エクセルセル結合":     {s("A1:B1")},
		"エクセルセル結合解除":   {s("A1:B1")},
		"エクセル行挿入":      {n(1)},
		"エクセル行削除":      {n(1)},
		"エクセル列挿入":      {s("A")},
		"エクセル列削除":      {s("A")},
		"エクセルシートコピー":   {s("Sheet1"), s("X")},
		"エクセルシート名変更":   {s("Sheet1"), s("X")},
		"エクセルフィルタ設定":   {s("A1:B2")},
		"エクセルウィンドウ枠固定": {s("B2")},
	}
	for name, args := range cases {
		_, err := impls[name](nil, args)
		if err == nil || !strings.Contains(err.Error(), "エクセル新規ブック") {
			t.Errorf("%s: errNoBook 系のエラーになるべき: %v", name, err)
		}
	}
}
