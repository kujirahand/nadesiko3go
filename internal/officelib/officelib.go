// Package officelib implements spreadsheet commands for the CUI runtime.
//
// Command names and behaviour follow nadesiko3-office where practical. Go
// objects never cross the Value boundary: workbooks and sheets are represented
// by numeric handles, while commands without a handle operate on the currently
// selected workbook and sheet.
package officelib

import (
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/lexer"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
	"github.com/xuri/excelize/v2"
)

const (
	officeVersion = "1.0.0-go"
	errNoBook     = "Excel関連の命令を使う時は、最初に『エクセル新規ブック』や『エクセル開』などでブックを用意してください。"
)

type workbook struct {
	file  *excelize.File
	sheet string
}

// Plugin owns spreadsheet handles for one runtime.
type Plugin struct {
	books  map[int64]*workbook
	active int64
	next   int64
}

func New() *Plugin { return &Plugin{books: map[int64]*workbook{}} }

func (p *Plugin) FuncList() lexer.FuncList {
	list := lexer.FuncList{
		"OFFICEバージョン": {Name: "OFFICEバージョン", Type: "const", Value: officeVersion}, // @Office命令プラグインの版を表す文字列定数です // @OFFICEバージョン
	}
	stdlib.AddCommands(list, p.commands(), false)
	return list
}

func (p *Plugin) Impls() map[string]stdlib.Impl {
	return stdlib.CommandImpls(p.commands())
}

func (p *Plugin) commands() map[string]stdlib.Command {
	cmds := map[string]stdlib.Command{
		"エクセル新規ブック": { // @新規Excelブックオブジェクトを作成してハンドルを返す // @えくせるしんきぶっく
			Fn: p.newBook,
		},
		"エクセル開": { // @指定パスのExcelブックを開いてハンドルを返す // @えくせるひらく
			Josi: [][]string{{"を", "の", "から"}}, Fn: p.open,
		},
		"エクセル保存": { // @現在のアクティブExcelブックを指定パスへ保存する // @えくせるほぞん
			Josi: [][]string{{"へ", "に"}}, ReturnNone: true, Fn: p.save,
		},
		"エクセルCSV保存": { // @現在のアクティブシートをCSV形式で指定パスへ保存する // @えくせるCSVほぞん
			Josi: [][]string{{"へ", "に"}}, ReturnNone: true, Fn: p.saveCSV,
		},
		"エクセル閉": { // @現在のアクティブExcelブックのハンドルを閉じる // @えくせるとじる
			ReturnNone: true, Fn: p.close,
		},
		"エクセルブック切替": { // @操作対象のExcelブックをハンドルで切り替える // @えくせるぶっくきりかえ
			Josi: [][]string{{"に", "へ"}}, ReturnNone: true, Fn: p.switchBook,
		},
		"エクセル新規シート": { // @現在のExcelブックに新しいシートを追加する // @えくせるしんきしーと
			Josi: [][]string{{"の", "で"}}, Fn: p.newSheet,
		},
		"エクセルシート取得": { // @現在のExcelブックの指定名シートを操作対象として取得する // @えくせるしーとしゅとく
			Josi: [][]string{{"の"}}, Fn: p.getSheet,
		},
		"エクセルシート注目": { // @現在のExcelブックの指定名シートをアクティブシートに切り替える // @えくせるしーとちゅうもく
			Josi: [][]string{{"の", "に", "を"}}, Fn: p.selectSheet,
		},
		"エクセルセル設定": { // @指定シートのセル位置（例: 'A1'）に値を書き込む // @えくせるせるせってい
			Josi: [][]string{{"へ", "に"}, {"を"}}, ReturnNone: true, Fn: p.setCell,
		},
		"エクセル設定": { // @指定シートのセル位置（例: 'A1'）に値を書き込む(『エクセルセル設定』の別名) // @えくせるせってい
			Josi: [][]string{{"へ", "に"}, {"を"}}, ReturnNone: true, Fn: p.setCell,
		},
		"エクセル一括設定": { // @指定範囲（例: 'A1' から 'C10'）に2次元配列の値を一括設定する // @えくせるいっかつせってい
			Josi: [][]string{{"へ", "に"}, {"を"}}, ReturnNone: true, Fn: p.setRange,
		},
		"エクセルセル取得": { // @指定セル位置（例: 'A1'）の値を取得して返す // @えくせるせるしゅとく
			Josi: [][]string{{"から", "を", "の"}}, Fn: p.getCell,
		},
		"エクセル取得": { // @指定セル位置（例: 'A1'）の値を取得して返す(『エクセルセル取得』の別名) // @えくせるしゅとく
			Josi: [][]string{{"から", "を", "の"}}, Fn: p.getCell,
		},
		"エクセル一括取得": { // @指定範囲（例: 'A1' から 'C10'）の値を2次元配列として一括取得する // @えくせるいっかつしゅとく
			Josi: [][]string{{"から"}, {"までの", "まで", "の"}}, Fn: p.getRange,
		},
		"エクセルシート列挙": { // @Excelブック内のシート名一覧を配列で返す // @えくせるしーとれっきょ
			Fn: p.listSheets,
		},
		"エクセルシート削除": { // @現在のExcelブックから指定名シートを削除する // @えくせるしーとさくじょ
			Josi: [][]string{{"の", "を"}}, ReturnNone: true, Fn: p.deleteSheet,
		},
		"エクセルセル幅設定": { // @指定列の幅を設定する // @えくせるせるはばせってい
			Josi: [][]string{{"を"}, {"に", "へ"}}, ReturnNone: true, Fn: p.setColWidth,
		},
		"エクセル背景色設定": { // @指定セル位置の背景色を16進カラーコードで設定する // @えくせるはいけいしょくせってい
			Josi: [][]string{{"を"}, {"に", "へ"}}, ReturnNone: true, Fn: p.setBackground,
		},
		"エクセル文字色設定": { // @指定セル位置の文字色を16進カラーコードで設定する // @えくせるもじしょくせってい
			Josi: [][]string{{"を"}, {"に", "へ"}}, ReturnNone: true, Fn: p.setFontColor,
		},
		"エクセル数式設定": { // @指定セルへ数式（先頭の=は省略可）を設定する // @えくせるすうしきせってい
			Josi: [][]string{{"へ", "に"}, {"を"}}, ReturnNone: true, Fn: p.setFormula,
		},
		"エクセル罫線設定": { // @指定範囲の四辺へ罫線（細線/太線/破線/点線/極太線/二重線）を引く // @えくせるけいせんせってい
			Josi: [][]string{{"を"}, {"に", "へ"}}, ReturnNone: true, Fn: p.setBorder,
		},
		"エクセルセル結合": { // @指定範囲（例: 'A1:C1'）のセルを結合する // @えくせるせるけつごう
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.mergeCells,
		},
		"エクセルセル結合解除": { // @指定範囲（例: 'A1:C1'）のセル結合を解除する // @えくせるせるけつごうかいじょ
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.unmergeCells,
		},
		"エクセル行挿入": { // @指定行の位置へ空行を1行挿入する(複数行は繰り返し使う) // @えくせるぎょうそうにゅう
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.insertRows,
		},
		"エクセル行削除": { // @指定行を1行削除する(複数行は繰り返し使う) // @えくせるぎょうさくじょ
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.removeRows,
		},
		"エクセル列挿入": { // @指定列の位置へ空列を1列挿入する(列は'C'または3、複数列は繰り返し使う) // @えくせるれつそうにゅう
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.insertCols,
		},
		"エクセル列削除": { // @指定列を1列削除する(列は'C'または3、複数列は繰り返し使う) // @えくせるれつさくじょ
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.removeCols,
		},
		"エクセルシートコピー": { // @元のシートを新しい名前で複製し、複製したシートに注目して新シート名を返す // @えくせるしーとこぴー
			Josi: [][]string{{"を"}, {"に", "へ"}}, Fn: p.copySheet,
		},
		"エクセルシート名変更": { // @シートの名前を変更する // @えくせるしーとめいへんこう
			Josi: [][]string{{"を"}, {"に", "へ"}}, ReturnNone: true, Fn: p.renameSheet,
		},
		"エクセルフィルタ設定": { // @指定範囲（例: 'A1:C10'）にオートフィルタを設定する // @えくせるふぃるたせってい
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.setFilter,
		},
		"エクセルウィンドウ枠固定": { // @指定セルの上と左を固定する(例: 'B2'で1行目とA列を固定) // @えくせるうぃんどうわくこてい
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: p.freezePanes,
		},
	}
	for name, c := range p.wordCommands() {
		cmds[name] = c
	}
	return cmds
}

func (p *Plugin) newBook(_ stdlib.Context, _ []value.Value) (value.Value, error) {
	f := excelize.NewFile()
	p.next++
	p.books[p.next] = &workbook{file: f, sheet: f.GetSheetName(f.GetActiveSheetIndex())}
	p.active = p.next
	return value.Number(float64(p.next)), nil
}

func (p *Plugin) open(_ stdlib.Context, args []value.Value) (value.Value, error) {
	filename := value.ToString(stdlib.Arg(args, 0))
	f, err := excelize.OpenFile(filename)
	if err != nil {
		return value.Undefined(), fmt.Errorf("Excelファイル『%s』を開けません: %w", filename, err)
	}
	p.next++
	sheets := f.GetSheetList()
	selected := ""
	if len(sheets) > 0 {
		selected = sheets[0]
	}
	p.books[p.next] = &workbook{file: f, sheet: selected}
	p.active = p.next
	return value.Number(float64(p.next)), nil
}

func (p *Plugin) save(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.current()
	if err != nil {
		return value.Undefined(), err
	}
	filename := value.ToString(stdlib.Arg(args, 0))
	if err := b.file.SaveAs(filename); err != nil {
		return value.Undefined(), fmt.Errorf("Excelファイル『%s』を保存できません: %w", filename, err)
	}
	return value.Undefined(), nil
}

func (p *Plugin) saveCSV(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	rows, err := b.file.GetRows(b.sheet)
	if err != nil {
		return value.Undefined(), err
	}
	filename := value.ToString(stdlib.Arg(args, 0))
	f, err := os.Create(filename)
	if err != nil {
		return value.Undefined(), fmt.Errorf("CSVファイル『%s』を保存できません: %w", filename, err)
	}
	w := csv.NewWriter(f)
	writeErr := w.WriteAll(rows)
	w.Flush()
	if writeErr == nil {
		writeErr = w.Error()
	}
	closeErr := f.Close()
	if writeErr != nil {
		return value.Undefined(), writeErr
	}
	return value.Undefined(), closeErr
}

func (p *Plugin) close(_ stdlib.Context, _ []value.Value) (value.Value, error) {
	b, err := p.current()
	if err != nil {
		return value.Undefined(), err
	}
	id := p.active
	p.active = 0
	delete(p.books, id)
	return value.Undefined(), b.file.Close()
}

func (p *Plugin) switchBook(_ stdlib.Context, args []value.Value) (value.Value, error) {
	id := int64(value.ToNumber(stdlib.Arg(args, 0)))
	if p.books[id] == nil {
		return value.Undefined(), errors.New("エクセルブック切替で指定されたブックは開かれていません。")
	}
	p.active = id
	return value.Undefined(), nil
}

func (p *Plugin) newSheet(_ stdlib.Context, args []value.Value) (value.Value, error) {
	if p.active == 0 {
		if _, err := p.newBook(nil, nil); err != nil {
			return value.Undefined(), err
		}
	}
	b, _ := p.current()
	name := value.ToString(stdlib.Arg(args, 0))
	if name == "" {
		name = "Sheet" + strconv.Itoa(len(b.file.GetSheetList())+1)
	}
	idx, err := b.file.NewSheet(name)
	if err != nil {
		return value.Undefined(), err
	}
	b.file.SetActiveSheet(idx)
	b.sheet = name
	return value.String(name), nil
}

func (p *Plugin) getSheet(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.current()
	if err != nil {
		return value.Undefined(), err
	}
	name := value.ToString(stdlib.Arg(args, 0))
	idx, err := b.file.GetSheetIndex(name)
	if err != nil || idx < 0 {
		return value.Undefined(), fmt.Errorf("Excelシート『%s』が見つかりません。", name)
	}
	return value.String(name), nil
}

func (p *Plugin) selectSheet(ctx stdlib.Context, args []value.Value) (value.Value, error) {
	v, err := p.getSheet(ctx, args)
	if err != nil {
		return value.Undefined(), err
	}
	name := value.ToString(v)
	b, _ := p.current()
	idx, _ := b.file.GetSheetIndex(name)
	b.file.SetActiveSheet(idx)
	b.sheet = name
	return v, nil
}

func (p *Plugin) setCell(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	cell := strings.ToUpper(value.ToString(stdlib.Arg(args, 0)))
	v := stdlib.Arg(args, 1)
	if v.Kind() == value.KindString && strings.HasPrefix(value.ToString(v), "=") {
		err = b.file.SetCellFormula(b.sheet, cell, strings.TrimPrefix(value.ToString(v), "="))
	} else {
		err = b.file.SetCellValue(b.sheet, cell, excelValue(v))
	}
	return value.Undefined(), err
}

func (p *Plugin) setRange(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	start := strings.Split(value.ToString(stdlib.Arg(args, 0)), ":")[0]
	col, row, err := excelize.CellNameToCoordinates(start)
	if err != nil {
		return value.Undefined(), err
	}
	rows, ok := stdlib.Arg(args, 1).Array()
	if !ok {
		return value.Undefined(), errors.New("エクセル一括設定には二次元配列を指定してください。")
	}
	for y, rowValue := range rows.Values() {
		cells, ok := rowValue.Array()
		if !ok {
			return value.Undefined(), errors.New("エクセル一括設定には二次元配列を指定してください。")
		}
		for x, cellValue := range cells.Values() {
			name, _ := excelize.CoordinatesToCellName(col+x, row+y)
			if err := b.file.SetCellValue(b.sheet, name, excelValue(cellValue)); err != nil {
				return value.Undefined(), err
			}
		}
	}
	return value.Undefined(), nil
}

func (p *Plugin) getCell(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	return p.readCell(b, strings.ToUpper(value.ToString(stdlib.Arg(args, 0))))
}

// readCell はセルの値をセル型に基づいてなでしこの値へ変換して返す。
func (p *Plugin) readCell(b *workbook, cell string) (value.Value, error) {
	s, err := b.file.GetCellValue(b.sheet, cell)
	if err != nil {
		return value.Undefined(), err
	}
	cellType, err := b.file.GetCellType(b.sheet, cell)
	if err != nil {
		return value.Undefined(), err
	}
	// 数式セルのキャッシュ値は古い可能性があるため、常に計算して結果の
	// 型（数値/文字列）を判定する。計算に失敗したら従来どおり返す。
	if cellType == excelize.CellTypeFormula {
		if calc, calcErr := b.file.CalcCellValue(b.sheet, cell, excelize.Options{RawCellValue: true}); calcErr == nil {
			return formulaResult(calc), nil
		}
	}
	return cellValue(s, cellType), nil
}

func (p *Plugin) getRange(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	c1, r1, err := excelize.CellNameToCoordinates(value.ToString(stdlib.Arg(args, 0)))
	if err != nil {
		return value.Undefined(), err
	}
	c2, r2, err := excelize.CellNameToCoordinates(value.ToString(stdlib.Arg(args, 1)))
	if err != nil {
		return value.Undefined(), err
	}
	if c1 > c2 || r1 > r2 {
		return value.Undefined(), errors.New("エクセル一括取得の範囲が逆順です。")
	}
	rows := make([]value.Value, 0, r2-r1+1)
	for row := r1; row <= r2; row++ {
		cells := make([]value.Value, 0, c2-c1+1)
		for col := c1; col <= c2; col++ {
			name, _ := excelize.CoordinatesToCellName(col, row)
			cellVal, getErr := p.readCell(b, name)
			if getErr != nil {
				return value.Undefined(), getErr
			}
			cells = append(cells, cellVal)
		}
		rows = append(rows, value.ArrayValue(value.NewArray(cells...)))
	}
	return value.ArrayValue(value.NewArray(rows...)), nil
}

func (p *Plugin) listSheets(_ stdlib.Context, _ []value.Value) (value.Value, error) {
	b, err := p.current()
	if err != nil {
		return value.Undefined(), err
	}
	items := make([]value.Value, 0, len(b.file.GetSheetList()))
	for _, name := range b.file.GetSheetList() {
		items = append(items, value.String(name))
	}
	return value.ArrayValue(value.NewArray(items...)), nil
}

func (p *Plugin) deleteSheet(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.current()
	if err != nil {
		return value.Undefined(), err
	}
	name := value.ToString(stdlib.Arg(args, 0))
	if err := b.file.DeleteSheet(name); err != nil {
		return value.Undefined(), err
	}
	sheets := b.file.GetSheetList()
	if b.sheet == name {
		b.sheet = ""
		if len(sheets) > 0 {
			b.sheet = sheets[0]
		}
	}
	return value.Undefined(), nil
}

func (p *Plugin) setColWidth(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	col := value.ToString(stdlib.Arg(args, 0))
	if n := int(value.ToNumber(stdlib.Arg(args, 0))); stdlib.Arg(args, 0).Kind() == value.KindNumber {
		col, err = excelize.ColumnNumberToName(n)
		if err != nil {
			return value.Undefined(), err
		}
	}
	return value.Undefined(), b.file.SetColWidth(b.sheet, col, col, value.ToNumber(stdlib.Arg(args, 1)))
}

func (p *Plugin) setBackground(_ stdlib.Context, args []value.Value) (value.Value, error) {
	return p.setColor(args, true)
}

func (p *Plugin) setFontColor(_ stdlib.Context, args []value.Value) (value.Value, error) {
	return p.setColor(args, false)
}

func (p *Plugin) setColor(args []value.Value, background bool) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	rangeName := strings.ToUpper(value.ToString(stdlib.Arg(args, 0)))
	colorCode, err := normalizeColor(value.ToString(stdlib.Arg(args, 1)))
	if err != nil {
		return value.Undefined(), err
	}
	style := &excelize.Style{}
	if background {
		style.Fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{colorCode}}
	} else {
		style.Font = &excelize.Font{Color: colorCode}
	}
	styleID, err := b.file.NewStyle(style)
	if err != nil {
		return value.Undefined(), err
	}
	ends := strings.SplitN(rangeName, ":", 2)
	end := ends[0]
	if len(ends) == 2 {
		end = ends[1]
	}
	return value.Undefined(), b.file.SetCellStyle(b.sheet, ends[0], end, styleID)
}

// setFormula は指定セルへ数式を設定する。先頭の「=」はあってもなくてもよい。
// gonakoが書いた数式セルは結果のキャッシュ値を持たないため、読み戻し時の
// エクセルセル取得は計算結果を返す（readCell の CalcCellValue フォールバック）。
func (p *Plugin) setFormula(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	cell := strings.ToUpper(strings.TrimSpace(value.ToString(stdlib.Arg(args, 0))))
	formula := strings.TrimPrefix(strings.TrimSpace(value.ToString(stdlib.Arg(args, 1))), "=")
	if strings.TrimSpace(formula) == "" {
		return value.Undefined(), errors.New("エクセル数式設定には数式を指定してください。")
	}
	return value.Undefined(), b.file.SetCellFormula(b.sheet, cell, formula)
}

// borderStyles は線種名からexcelizeの罫線スタイル番号への対応表。
var borderStyles = map[string]int{
	"細線": 1, "thin": 1,
	"太線": 2, "medium": 2,
	"破線": 3, "dashed": 3,
	"点線": 4, "dotted": 4,
	"極太線": 5, "thick": 5,
	"二重線": 6, "double": 6,
}

// setBorder は範囲内の全セルの四辺へ黒の罫線を引く。
// セルの既存スタイル（背景色・文字色など）は保持したまま罫線だけを設定する。
func (p *Plugin) setBorder(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	rangeName := strings.ToUpper(strings.TrimSpace(value.ToString(stdlib.Arg(args, 0))))
	kind := strings.TrimSpace(value.ToString(stdlib.Arg(args, 1)))
	style, ok := borderStyles[strings.ToLower(kind)]
	if !ok {
		return value.Undefined(), fmt.Errorf("線種『%s』は細線・太線・破線・点線・極太線・二重線のいずれかで指定してください。", kind)
	}
	var borders []excelize.Border
	for _, side := range []string{"left", "right", "top", "bottom"} {
		borders = append(borders, excelize.Border{Type: side, Color: "000000", Style: style})
	}
	ends := strings.SplitN(rangeName, ":", 2)
	end := ends[0]
	if len(ends) == 2 {
		end = ends[1]
	}
	c1, r1, err := excelize.CellNameToCoordinates(ends[0])
	if err != nil {
		return value.Undefined(), err
	}
	c2, r2, err := excelize.CellNameToCoordinates(end)
	if err != nil {
		return value.Undefined(), err
	}
	if c1 > c2 {
		c1, c2 = c2, c1
	}
	if r1 > r2 {
		r1, r2 = r2, r1
	}
	// 既存スタイル（背景色・文字色など）を残すため、セルごとに罫線だけ差し替える。
	cache := map[int]int{} // 元のスタイルID → 罫線付きの新スタイルID
	for r := r1; r <= r2; r++ {
		for c := c1; c <= c2; c++ {
			cell, err := excelize.CoordinatesToCellName(c, r)
			if err != nil {
				return value.Undefined(), err
			}
			oldID, err := b.file.GetCellStyle(b.sheet, cell)
			if err != nil {
				return value.Undefined(), err
			}
			newID, ok := cache[oldID]
			if !ok {
				ns := excelize.Style{}
				if oldID != 0 {
					old, err := b.file.GetStyle(oldID)
					if err != nil {
						return value.Undefined(), err
					}
					if old != nil {
						ns = *old
					}
				}
				ns.Border = borders
				newID, err = b.file.NewStyle(&ns)
				if err != nil {
					return value.Undefined(), err
				}
				cache[oldID] = newID
			}
			if err := b.file.SetCellStyle(b.sheet, cell, cell, newID); err != nil {
				return value.Undefined(), err
			}
		}
	}
	return value.Undefined(), nil
}

// splitCellRange は「A1:C1」形式の範囲を始点と終点へ分ける。
// 要素数がちょうど2で、両端がセル名として正しい場合だけ受け付ける。
func splitCellRange(name, cmd string) (string, string, error) {
	ends := strings.Split(strings.ToUpper(strings.TrimSpace(name)), ":")
	if len(ends) != 2 {
		return "", "", fmt.Errorf("%sには『A1:C1』のように範囲を指定してください。", cmd)
	}
	for _, end := range ends {
		if _, _, err := excelize.CellNameToCoordinates(end); err != nil {
			return "", "", fmt.Errorf("%sには『A1:C1』のように範囲を指定してください。", cmd)
		}
	}
	return ends[0], ends[1], nil
}

func (p *Plugin) mergeCells(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	from, to, err := splitCellRange(value.ToString(stdlib.Arg(args, 0)), "エクセルセル結合")
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), b.file.MergeCell(b.sheet, from, to)
}

func (p *Plugin) unmergeCells(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	from, to, err := splitCellRange(value.ToString(stdlib.Arg(args, 0)), "エクセルセル結合解除")
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), b.file.UnmergeCell(b.sheet, from, to)
}

// rowArg は行番号引数を読む。整数で1〜excelize.TotalRowsの範囲だけ受け付ける。
func rowArg(args []value.Value, cmd string) (int, error) {
	n := value.ToNumber(stdlib.Arg(args, 0))
	if n != math.Trunc(n) {
		return 0, fmt.Errorf("%sの行番号は整数で指定してください。", cmd)
	}
	if n < 1 || n > excelize.TotalRows {
		return 0, fmt.Errorf("%sの行番号は1〜%dの範囲で指定してください。", cmd, excelize.TotalRows)
	}
	return int(n), nil
}

// colArg は列引数を読む。'C'のような列名でも3のような数値でもよい。
func colArg(args []value.Value, cmd string) (string, error) {
	v := stdlib.Arg(args, 0)
	if v.Kind() == value.KindNumber {
		n := value.ToNumber(v)
		if n != math.Trunc(n) {
			return "", fmt.Errorf("%sの列番号は整数で指定してください。", cmd)
		}
		if n < 1 || n > excelize.MaxColumns {
			return "", fmt.Errorf("%sの列番号は1〜%dの範囲で指定してください。", cmd, excelize.MaxColumns)
		}
		col, err := excelize.ColumnNumberToName(int(n))
		if err != nil {
			return "", fmt.Errorf("%sの列の指定が正しくありません: %w", cmd, err)
		}
		return col, nil
	}
	col := strings.ToUpper(strings.TrimSpace(value.ToString(v)))
	n, err := excelize.ColumnNameToNumber(col)
	if err != nil || n > excelize.MaxColumns {
		return "", fmt.Errorf("%sの列『%s』の指定が正しくありません。", cmd, col)
	}
	return col, nil
}

func (p *Plugin) insertRows(_ stdlib.Context, args []value.Value) (value.Value, error) {
	const cmd = "エクセル行挿入"
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	row, err := rowArg(args, cmd)
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), b.file.InsertRows(b.sheet, row, 1)
}

func (p *Plugin) removeRows(_ stdlib.Context, args []value.Value) (value.Value, error) {
	const cmd = "エクセル行削除"
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	row, err := rowArg(args, cmd)
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), b.file.RemoveRow(b.sheet, row)
}

func (p *Plugin) insertCols(_ stdlib.Context, args []value.Value) (value.Value, error) {
	const cmd = "エクセル列挿入"
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	col, err := colArg(args, cmd)
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), b.file.InsertCols(b.sheet, col, 1)
}

func (p *Plugin) removeCols(_ stdlib.Context, args []value.Value) (value.Value, error) {
	const cmd = "エクセル列削除"
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	col, err := colArg(args, cmd)
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), b.file.RemoveCol(b.sheet, col)
}

func (p *Plugin) copySheet(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.current()
	if err != nil {
		return value.Undefined(), err
	}
	from := value.ToString(stdlib.Arg(args, 0))
	to := value.ToString(stdlib.Arg(args, 1))
	src, err := b.file.GetSheetIndex(from)
	if err != nil || src < 0 {
		return value.Undefined(), fmt.Errorf("Excelシート『%s』が見つかりません。", from)
	}
	if to == "" {
		return value.Undefined(), errors.New("エクセルシートコピーには新しいシート名を指定してください。")
	}
	// NewSheet は同名シートがあってもエラーにならず既存を返すため、先に確認する
	if idx, err := b.file.GetSheetIndex(to); err == nil && idx >= 0 {
		return value.Undefined(), fmt.Errorf("Excelシート『%s』は既に存在します。", to)
	}
	dst, err := b.file.NewSheet(to)
	if err != nil {
		return value.Undefined(), err
	}
	if err := b.file.CopySheet(src, dst); err != nil {
		_ = b.file.DeleteSheet(to)
		return value.Undefined(), err
	}
	b.file.SetActiveSheet(dst)
	b.sheet = to
	return value.String(to), nil
}

func (p *Plugin) renameSheet(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.current()
	if err != nil {
		return value.Undefined(), err
	}
	oldName := value.ToString(stdlib.Arg(args, 0))
	newName := value.ToString(stdlib.Arg(args, 1))
	oldIdx, err := b.file.GetSheetIndex(oldName)
	if err != nil || oldIdx < 0 {
		return value.Undefined(), fmt.Errorf("Excelシート『%s』が見つかりません。", oldName)
	}
	// 大文字小文字違いの指定でも正しく変更できるよう、正式名へ解決する
	official := b.file.GetSheetName(oldIdx)
	if idx, err := b.file.GetSheetIndex(newName); err == nil && idx >= 0 && idx != oldIdx {
		return value.Undefined(), fmt.Errorf("Excelシート『%s』は既に存在します。", newName)
	}
	activeIdx, _ := b.file.GetSheetIndex(b.sheet)
	if err := b.file.SetSheetName(official, newName); err != nil {
		return value.Undefined(), err
	}
	if activeIdx == oldIdx {
		b.sheet = newName
	}
	return value.Undefined(), nil
}

func (p *Plugin) setFilter(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	from, to, err := splitCellRange(value.ToString(stdlib.Arg(args, 0)), "エクセルフィルタ設定")
	if err != nil {
		return value.Undefined(), err
	}
	return value.Undefined(), b.file.AutoFilter(b.sheet, from+":"+to, nil)
}

// freezePanes は指定セルの上と左を固定する。「A1」を指定すると固定が解除される。
func (p *Plugin) freezePanes(_ stdlib.Context, args []value.Value) (value.Value, error) {
	b, err := p.currentSheet()
	if err != nil {
		return value.Undefined(), err
	}
	cell := strings.ToUpper(strings.TrimSpace(value.ToString(stdlib.Arg(args, 0))))
	col, row, err := excelize.CellNameToCoordinates(cell)
	if err != nil {
		return value.Undefined(), err
	}
	if col == 1 && row == 1 {
		return value.Undefined(), b.file.SetPanes(b.sheet, &excelize.Panes{})
	}
	// ActivePane は固定方向（行だけ・列だけ・両方）に合わせる
	active := "bottomRight"
	if col == 1 {
		active = "bottomLeft"
	} else if row == 1 {
		active = "topRight"
	}
	panes := &excelize.Panes{
		Freeze:      true,
		XSplit:      col - 1,
		YSplit:      row - 1,
		TopLeftCell: cell,
		ActivePane:  active,
	}
	return value.Undefined(), b.file.SetPanes(b.sheet, panes)
}

func (p *Plugin) current() (*workbook, error) {
	if p.active == 0 || p.books[p.active] == nil {
		return nil, errors.New(errNoBook)
	}
	return p.books[p.active], nil
}

func (p *Plugin) currentSheet() (*workbook, error) {
	b, err := p.current()
	if err != nil {
		return nil, err
	}
	if b.sheet == "" {
		return nil, errors.New("注目中のExcelシートがありません。")
	}
	return b, nil
}

func excelValue(v value.Value) any {
	switch v.Kind() {
	case value.KindUndefined, value.KindNull:
		return nil
	case value.KindBool:
		b, _ := v.Bool()
		return b
	case value.KindNumber:
		n, _ := v.Number()
		return n
	case value.KindString:
		return value.ToString(v)
	default:
		return value.ToString(v)
	}
}

// cellValue はセルの表示文字列をセル型に基づいてなでしこの値へ変換する。
// 文字列セル（共有文字列・インライン文字列）や、Excelが保存した文字列結果の
// 数式セル（t="str"）は「00123」のように数値に見える内容でも文字列のまま返す。
// 数値結果の数式セルは t 属性を持たないので CellTypeUnset となり、
// 下のフォールバック分支で数値として扱われる。
func cellValue(s string, cellType excelize.CellType) value.Value {
	switch cellType {
	case excelize.CellTypeBool:
		if b, err := strconv.ParseBool(s); err == nil {
			return value.Bool(b)
		}
		return value.String(s)
	case excelize.CellTypeSharedString, excelize.CellTypeInlineString,
		excelize.CellTypeFormula, excelize.CellTypeError:
		return value.String(s)
	}
	// 数値セル（t省略・"n"）や日付・未設定セルは表示文字列が数値なら数値として返す
	if s == "" {
		return value.String("")
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return value.Number(n)
	}
	return value.String(s)
}

// formulaResult は CalcCellValue の計算結果をなでしこの値へ変換する。
// excelize は数値結果を常に正規形（FormatFloat の最小表現）で返すため、
// 「00123」のように数値として解析できるが正規形ではない文字列は
// 文字列結果（="00123" など）と判定して文字列のまま返す。
func formulaResult(s string) value.Value {
	if s == "" {
		return value.String("")
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return value.String(s)
	}
	f := strconv.FormatFloat(n, 'f', -1, 64)
	g := strings.ToUpper(strconv.FormatFloat(n, 'G', -1, 64))
	if strings.EqualFold(s, f) || strings.ToUpper(s) == g {
		return value.Number(n)
	}
	return value.String(s)
}

func normalizeColor(s string) (string, error) {
	named := map[string]string{
		"黒": "000000", "白": "FFFFFF", "赤": "FF0000", "緑": "008000", "青": "0000FF",
		"黄": "FFFF00", "紫": "800080", "水色": "00FFFF", "灰": "808080", "橙": "FFA500",
	}
	if c, ok := named[strings.TrimSpace(s)]; ok {
		return c, nil
	}
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 8 {
		s = s[2:]
	}
	if len(s) != 6 {
		return "", fmt.Errorf("色『%s』は色名または#RRGGBBで指定してください。", s)
	}
	if _, err := strconv.ParseUint(s, 16, 32); err != nil {
		return "", fmt.Errorf("色『%s』は色名または#RRGGBBで指定してください。", s)
	}
	return strings.ToUpper(s), nil
}
