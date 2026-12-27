package stdlib_test

import (
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// aggRow は配列行を作る。
func aggRow(vs ...value.Value) value.Value {
	return value.ArrayValue(value.NewArray(vs...))
}

// aggTable は配列行の表を作る。
func aggTable(rows ...value.Value) value.Value {
	return value.ArrayValue(value.NewArray(rows...))
}

// aggDictRow は「キー, 値, キー, 値…」の順で辞書行を作る。
func aggDictRow(kv ...any) value.Value {
	d := value.NewDict()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1].(value.Value))
	}
	return value.DictValue(d)
}

// aggSpecDict は集計定義1件の辞書を作る。col が nil なら「列」を省く。
func aggSpecDict(method string, col *value.Value) value.Value {
	d := value.NewDict()
	if col != nil {
		d.Set("列", *col)
	}
	d.Set("方法", value.String(method))
	return value.DictValue(d)
}

func aggCol(v value.Value) *value.Value { return &v }

func callTable(t *testing.T, name string, args ...value.Value) (string, error) {
	t.Helper()
	r := stdlib.NewRegistry()
	e, ok := r.Lookup(name)
	if !ok {
		t.Fatalf("『%s』が登録されていない", name)
	}
	got, err := e.Fn(newContext(), args)
	if err != nil {
		return "", err
	}
	enc, _ := r.Lookup("JSONエンコード")
	out, err := enc.Fn(newContext(), []value.Value{got})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := out.String()
	return s, nil
}

func expectTable(t *testing.T, name, want string, args ...value.Value) {
	t.Helper()
	got, err := callTable(t, name, args...)
	if err != nil {
		t.Fatalf("『%s』でエラー: %v", name, err)
	}
	if got != want {
		t.Fatalf("『%s』の結果 = %s, 期待 = %s", name, got, want)
	}
}

func expectTableError(t *testing.T, name string, args ...value.Value) {
	t.Helper()
	if _, err := callTable(t, name, args...); err == nil {
		t.Fatalf("『%s』はエラーになるべき", name)
	}
}

func s(x string) value.Value { return value.String(x) }

func TestTableGroupAggregateBasic(t *testing.T) {
	table := aggTable(
		aggRow(s("A"), num(10)),
		aggRow(s("A"), num(30)),
		aggRow(s("B"), num(5)),
	)
	def := value.NewDict()
	def.Set("合計", aggSpecDict("合計", aggCol(num(1))))
	def.Set("件数", aggSpecDict("件数", nil))
	def.Set("平均", aggSpecDict("平均", aggCol(num(1))))
	def.Set("最大", aggSpecDict("最大", aggCol(num(1))))
	def.Set("最小", aggSpecDict("最小", aggCol(num(1))))
	expectTable(t, "表グループ集計", `[["A",40,2,20,30,10],["B",5,1,5,5,5]]`,
		table, num(0), value.DictValue(def))
}

func TestTableGroupAggregateOrderAndDuplicateKeys(t *testing.T) {
	table := aggTable(
		aggRow(s("B"), num(1)),
		aggRow(s("A"), num(2)),
		aggRow(s("B"), num(3)),
		aggRow(s("A"), num(4)),
	)
	def := value.NewDict()
	def.Set("計", aggSpecDict("合計", aggCol(num(1))))
	expectTable(t, "表グループ集計", `[["B",4],["A",6]]`, table, num(0), value.DictValue(def))
}

func TestTableGroupAggregateNonNumeric(t *testing.T) {
	table := aggTable(
		aggRow(s("A"), s("abc")),
		aggRow(s("A"), num(4)),
		aggRow(s("B"), s("x")),
	)
	def := value.NewDict()
	def.Set("合計", aggSpecDict("合計", aggCol(num(1))))
	def.Set("平均", aggSpecDict("平均", aggCol(num(1))))
	def.Set("最大", aggSpecDict("最大", aggCol(num(1))))
	def.Set("最小", aggSpecDict("最小", aggCol(num(1))))
	def.Set("件数", aggSpecDict("件数", nil))
	expectTable(t, "表グループ集計", `[["A",4,4,4,4,2],["B",0,"","","",1]]`,
		table, num(0), value.DictValue(def))
}

func TestTableGroupAggregateEmptyAndSingle(t *testing.T) {
	def := value.NewDict()
	def.Set("合計", aggSpecDict("合計", aggCol(num(1))))
	expectTable(t, "表グループ集計", `[]`, aggTable(), num(0), value.DictValue(def))
	expectTable(t, "表グループ集計", `[["A",7]]`,
		aggTable(aggRow(s("A"), num(7))), num(0), value.DictValue(def))
}

func TestTableGroupAggregateDictRows(t *testing.T) {
	table := aggTable(
		aggDictRow("店", s("東"), "金額", num(100)),
		aggDictRow("店", s("西"), "金額", num(50)),
		aggDictRow("店", s("東"), "金額", num(20)),
	)
	def := value.NewDict()
	def.Set("売上", aggSpecDict("合計", aggCol(s("金額"))))
	def.Set("件数", aggSpecDict("件数", nil))
	expectTable(t, "表グループ集計", `[{"店":"東","売上":120,"件数":2},{"店":"西","売上":50,"件数":1}]`,
		table, s("店"), value.DictValue(def))
	// 辞書行のキー列が列名でなければエラー
	expectTableError(t, "表グループ集計", table, num(0), value.DictValue(def))
}

func TestTableGroupAggregateErrors(t *testing.T) {
	table := aggTable(aggRow(s("A"), num(1)))
	expectTableError(t, "表グループ集計", s("x"), num(0), value.DictValue(value.NewDict()))
	expectTableError(t, "表グループ集計", table, num(0), s("定義"))

	bad := value.NewDict()
	bad.Set("x", s("合計"))
	expectTableError(t, "表グループ集計", table, num(0), value.DictValue(bad))

	unknown := value.NewDict()
	unknown.Set("x", aggSpecDict("中央値", aggCol(num(1))))
	expectTableError(t, "表グループ集計", table, num(0), value.DictValue(unknown))

	noCol := value.NewDict()
	noCol.Set("x", aggSpecDict("合計", nil))
	expectTableError(t, "表グループ集計", table, num(0), value.DictValue(noCol))
}

func TestTableJoinBasic(t *testing.T) {
	left := aggTable(
		aggRow(s("A"), num(1)),
		aggRow(s("B"), num(2)),
	)
	right := aggTable(
		aggRow(s("A"), s("りんご"), s("赤")),
		aggRow(s("C"), s("ぶどう"), s("紫")),
	)
	// 右に無いキーは "" 埋め、右だけにあるキーは出力されない
	expectTable(t, "表結合", `[["A",1,"りんご","赤"],["B",2,"",""]]`, left, right, num(0))
}

func TestTableJoinDuplicateRightKey(t *testing.T) {
	left := aggTable(aggRow(s("A"), num(1)))
	right := aggTable(
		aggRow(s("A"), s("先")),
		aggRow(s("A"), s("後")),
	)
	expectTable(t, "表結合", `[["A",1,"先"]]`, left, right, num(0))
}

func TestTableJoinEmpty(t *testing.T) {
	left := aggTable(aggRow(s("A"), num(1)))
	expectTable(t, "表結合", `[]`, aggTable(), left, num(0))
	expectTable(t, "表結合", `[["A",1]]`, left, aggTable(), num(0))
}

func TestTableJoinDictRows(t *testing.T) {
	left := aggTable(
		aggDictRow("ID", s("A"), "名前", s("左A")),
		aggDictRow("ID", s("B"), "名前", s("左B")),
	)
	right := aggTable(
		aggDictRow("ID", s("A"), "名前", s("右A"), "色", s("赤")),
	)
	// 同名キーは左を優先し、一致しない行は右表の列を "" で補完する
	expectTable(t, "表結合", `[{"ID":"A","名前":"左A","色":"赤"},{"ID":"B","名前":"左B","色":""}]`,
		left, right, s("ID"))
	// 配列行と辞書行の混在はエラー
	expectTableError(t, "表結合", left, aggTable(aggRow(s("A"), s("x"))), s("ID"))
}

func TestTableJoinErrors(t *testing.T) {
	ok := aggTable(aggRow(s("A"), num(1)))
	expectTableError(t, "表結合", s("x"), ok, num(0))
	expectTableError(t, "表結合", ok, s("x"), num(0))
}

func TestTableJoinDictRowsFillUnmatched(t *testing.T) {
	left := aggTable(
		aggDictRow("ID", s("A")),
		aggDictRow("ID", s("X")),
	)
	right := aggTable(
		aggDictRow("ID", s("A"), "色", s("赤")),
		aggDictRow("ID", s("B"), "色", s("青"), "形", s("丸")),
	)
	// 右表の列の和集合を出現順に補完する。一致した行に無い列も "" になる
	expectTable(t, "表結合", `[{"ID":"A","色":"赤","形":""},{"ID":"X","色":"","形":""}]`,
		left, right, s("ID"))
}

func TestTableRowKindErrors(t *testing.T) {
	def := value.NewDict()
	def.Set("合計", aggSpecDict("合計", aggCol(num(1))))
	defv := value.DictValue(def)

	// 集計: 配列行の中に辞書行
	mixed := aggTable(aggRow(s("A"), num(1)), aggDictRow("店", s("A")))
	expectTableError(t, "表グループ集計", mixed, num(0), defv)
	// 集計: 文字列行
	expectTableError(t, "表グループ集計", aggTable(aggRow(s("A"), num(1)), s("文字列")), num(0), defv)

	left := aggTable(aggRow(s("A"), num(1)))
	// 結合: 右表の2行目だけ型が異なる
	expectTableError(t, "表結合", left,
		aggTable(aggRow(s("A"), s("x")), aggDictRow("ID", s("A"))), num(0))
	// 結合: 文字列行を含む表
	expectTableError(t, "表結合", left, aggTable(s("文字列")), num(0))
	expectTableError(t, "表結合", aggTable(s("文字列")), aggTable(aggRow(s("A"))), num(0))
	// 右表が空でも左表は検証する
	expectTableError(t, "表結合", aggTable(s("文字列")), aggTable(), num(0))
}

func TestTableJoinMissingKeyNotJoined(t *testing.T) {
	left := aggTable(
		aggDictRow("名前", s("左1")),
		aggDictRow("ID", s("A"), "名前", s("左2")),
	)
	right := aggTable(
		aggDictRow("色", s("無キー")),
		aggDictRow("ID", s("A"), "色", s("赤")),
	)
	// キーが無い行同士は結合されず、"" 補完のみになる
	expectTable(t, "表結合", `[{"名前":"左1","色":""},{"ID":"A","名前":"左2","色":"赤"}]`,
		left, right, s("ID"))
}

func TestTableGroupAggregateOutputNameConflictsKey(t *testing.T) {
	table := aggTable(aggDictRow("店", s("東"), "金額", num(100)))
	def := value.NewDict()
	def.Set("店", aggSpecDict("合計", aggCol(s("金額"))))
	expectTableError(t, "表グループ集計", table, s("店"), value.DictValue(def))
}

func TestTableGroupAggregateNegativeOnly(t *testing.T) {
	table := aggTable(
		aggRow(s("A"), num(-5)),
		aggRow(s("A"), num(-3)),
	)
	def := value.NewDict()
	def.Set("最大", aggSpecDict("最大", aggCol(num(1))))
	def.Set("最小", aggSpecDict("最小", aggCol(num(1))))
	expectTable(t, "表グループ集計", `[["A",-3,-5]]`, table, num(0), value.DictValue(def))
}

func TestTableGroupAggregateNumericStrings(t *testing.T) {
	table := aggTable(
		aggRow(s("A"), s("100")),
		aggRow(s("A"), s("100円")),
		aggRow(s("A"), s("")),
	)
	def := value.NewDict()
	def.Set("合計", aggSpecDict("合計", aggCol(num(1))))
	def.Set("平均", aggSpecDict("平均", aggCol(num(1))))
	def.Set("件数", aggSpecDict("件数", nil))
	// "" は除外されるので平均の分母は2、件数は行数の3
	expectTable(t, "表グループ集計", `[["A",200,100,3]]`, table, num(0), value.DictValue(def))
}

func TestTableJoinUnevenRightRows(t *testing.T) {
	left := aggTable(
		aggRow(s("A")),
		aggRow(s("B")),
	)
	right := aggTable(
		aggRow(s("A"), s("x")),
		aggRow(s("B"), s("y"), s("z")),
	)
	// 右表の列数は最大行長に合わせ、足りない分は "" で補完する
	expectTable(t, "表結合", `[["A","x",""],["B","y","z"]]`, left, right, num(0))
}

func TestTableJoinKeyColumnNonZero(t *testing.T) {
	left := aggTable(aggRow(num(1), s("A")))
	right := aggTable(aggRow(s("りんご"), s("A"), s("赤")))
	// キー列(1列目)だけが右表から除かれる
	expectTable(t, "表結合", `[[1,"A","りんご","赤"]]`, left, right, num(1))
}

// 売上・商品マスタの受け入れシナリオ。
func TestTableJoinAndAggregateScenario(t *testing.T) {
	sales := aggTable(
		aggRow(s("A001"), num(1200)),
		aggRow(s("A002"), num(800)),
		aggRow(s("A001"), num(300)),
	)
	items := aggTable(
		aggRow(s("A001"), s("りんご")),
		aggRow(s("A002"), s("みかん")),
	)
	expectTable(t, "表結合", `[["A001",1200,"りんご"],["A002",800,"みかん"],["A001",300,"りんご"]]`,
		sales, items, num(0))
	def := value.NewDict()
	def.Set("合計金額", aggSpecDict("合計", aggCol(num(1))))
	expectTable(t, "表グループ集計", `[["A001",1500],["A002",800]]`,
		sales, num(0), value.DictValue(def))
}
