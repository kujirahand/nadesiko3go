package stdlib

import (
	"errors"
	"math"
	"math/rand/v2"
	"regexp"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

// arrayImpls returns the plugin_system_array commands.
//
// Arrays are references, so the commands that reorder or extend one change the
// caller's array in place, exactly as the JavaScript ones do.
func arrayImpls(m map[string]Impl) {
	m["要素数"] = func(_ Context, a []value.Value) (value.Value, error) {
		return value.Number(float64(elementCount(Arg(a, 0)))), nil
	}
	m["配列要素数"] = m["要素数"]
	m["LEN"] = m["要素数"]

	m["配列結合"] = func(_ Context, a []value.Value) (value.Value, error) {
		sep := str(a, 1)
		if arr, ok := Arg(a, 0).Array(); ok {
			// 本家は a.join(s) なので、join 規則で null/undefined は空文字になる (#221)
			return value.String(value.JoinString(arr.Values(), sep)), nil
		}
		// 配列でなければ改行で区切ってから繋ぎ直す
		return value.String(strings.Join(strings.Split(str(a, 0), "\n"), sep)), nil
	}
	m["配列只結合"] = func(ctx Context, a []value.Value) (value.Value, error) {
		return m["配列結合"](ctx, []value.Value{Arg(a, 0), value.String("")})
	}

	m["配列検索"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Number(-1), nil
		}
		want := Arg(a, 1)
		for i := 0; i < arr.Len(); i++ {
			if value.StrictEquals(arr.Get(i), want) {
				return value.Number(float64(i)), nil
			}
		}
		return value.Number(-1), nil
	}

	// --- 出し入れ ---

	m["配列追加"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列追加』で配列以外の処理。")
		}
		arr.Set(arr.Len(), Arg(a, 1))
		return Arg(a, 0), nil
	}
	m["配列プッシュ"] = m["配列追加"]

	m["配列ポップ"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列ポップ』で配列以外の処理。")
		}
		if arr.Len() == 0 {
			return value.Undefined(), nil
		}
		last := arr.Get(arr.Len() - 1)
		arr.Truncate(arr.Len() - 1)
		return last, nil
	}

	m["配列挿入"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列挿入』で配列以外の要素への挿入。")
		}
		arr.Insert(int(value.ToNumber(Arg(a, 1))), Arg(a, 2))
		// splice の戻り値は取り除いた要素の配列。挿入だけなので空になる。
		return value.ArrayValue(value.NewArray()), nil
	}
	m["配列一括挿入"] = func(_ Context, a []value.Value) (value.Value, error) {
		dst, ok := Arg(a, 0).Array()
		src, srcOK := Arg(a, 2).Array()
		if !ok || !srcOK {
			return value.Undefined(), errors.New("『配列一括挿入』で配列以外の要素への挿入。")
		}
		// 挿入元を固定し、同じ配列への挿入でも処理が終わるようにする。
		items := src.Values()
		number := value.ToNumber(Arg(a, 1))
		// 公式実装と同じく、数値に変換できない位置 (NaN) は先頭として扱う。
		// 範囲外の float64→int 変換は処理系依存で、amd64 では正の巨大値
		// (1e300 や +Inf) まで MinInt になってしまうため、変換前に範囲で
		// 寄せる (レビュー指摘で実測確認)。
		switch {
		case math.IsNaN(number):
			dst.InsertAll(0, items)
		case math.IsInf(number, 1) || number >= float64(math.MaxInt):
			// splice では末尾への追加になる。
			dst.InsertAll(dst.Len(), items)
		case math.IsInf(number, -1) || number <= float64(math.MinInt):
			// splice では毎回先頭になるため逆順に入る。
			dst.InsertAll(math.MinInt, items)
		case number < 0 && number != math.Trunc(number):
			// 負の小数は、先に切り捨ててから加算すると公式とずれる
			// (例: -0.5 は splice ごとに -0.5, 0.5, 1.5... を切り捨てる)。
			// 公式どおり pos+j を要素ごとに切り捨てて逐次挿入する。
			for j, item := range items {
				dst.Insert(spliceStartInt(number+float64(j)), item)
			}
		default:
			// 非負位置は InsertAll が一括確保と copy で O(n+m) に処理し、
			// 負位置は逐次再評価の意味を保つ (#344)。
			dst.InsertAll(int(number), items)
		}
		return Arg(a, 0), nil
	}

	m["配列取出"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列取出』で配列以外を指定。")
		}
		removed := arr.Remove(int(value.ToNumber(Arg(a, 1))), int(value.ToNumber(Arg(a, 2))))
		return value.ArrayValue(value.NewArray(removed...)), nil
	}

	m["配列削除"] = func(_ Context, a []value.Value) (value.Value, error) {
		return arrayCut(Arg(a, 0), Arg(a, 1))
	}
	m["配列切取"] = m["配列削除"]

	// --- 並べ替え ---

	m["配列ソート"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列ソート』で配列以外が指定されました。")
		}
		// 既定の Array.prototype.sort は文字列として比べる
		arr.SortStable(func(x, y value.Value) bool {
			return value.ToString(x) < value.ToString(y)
		})
		return Arg(a, 0), nil
	}

	m["配列数値ソート"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列数値ソート』で配列以外が指定されました。")
		}
		arr.SortStable(func(x, y value.Value) bool {
			return value.ParseFloat(x) < value.ParseFloat(y)
		})
		return Arg(a, 0), nil
	}
	m["配列数値変換"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列数値変換』で配列以外が指定されました。")
		}
		for i := 0; i < arr.Len(); i++ {
			arr.Set(i, value.Number(value.ParseFloat(arr.Get(i))))
		}
		return Arg(a, 0), nil
	}
	m["配列シャッフル"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列シャッフル』で配列以外が指定されました。")
		}
		shuffleArray(arr, rand.IntN)
		return Arg(a, 0), nil
	}

	m["配列逆順"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列逆順』で配列以外が指定されました。")
		}
		arr.Reverse()
		return Arg(a, 0), nil
	}

	// --- 集計 ---

	m["配列合計"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列合計』で配列変数以外の値が指定されました。")
		}
		total := 0.0
		for i := 0; i < arr.Len(); i++ {
			// 数値にできない要素は読み飛ばす
			if n := value.ParseFloat(arr.Get(i)); !math.IsNaN(n) {
				total += n
			}
		}
		return value.Number(total), nil
	}
	m["配列最大値"] = reduceNumbers(math.Max)
	m["配列最小値"] = reduceNumbers(math.Min)

	// --- 生成 ---

	m["配列連番作成"] = func(_ Context, a []value.Value) (value.Value, error) {
		from, err := rangeEndpoint(Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		to, err := rangeEndpoint(Arg(a, 1))
		if err != nil {
			return value.Undefined(), err
		}
		// 要素数は式で事前算出せず、生成しながら数える。2の52乗付近では加算の
		// 刻み幅が1にならず、to-from+1 では実際の反復回数と食い違うため (#2472)
		items := make([]value.Value, 0, rangeCapacity(from, to))
		for i := from; i <= to; i++ {
			if len(items) >= maxRangeLength {
				return value.Undefined(), errors.New("『配列連番作成』で生成される配列の要素数が多すぎます。")
			}
			items = append(items, value.Number(i))
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}

	m["配列要素作成"] = func(_ Context, a []value.Value) (value.Value, error) {
		return makeArrayShape(Arg(a, 0), Arg(a, 1)), nil
	}

	m["配列複製"] = func(_ Context, a []value.Value) (value.Value, error) {
		return cloneValue(Arg(a, 0)), nil
	}
	m["配列範囲コピー"] = func(_ Context, a []value.Value) (value.Value, error) {
		got, err := arrayReference(Arg(a, 0), Arg(a, 1))
		if err != nil {
			return value.Undefined(), err
		}
		return cloneValue(got), nil
	}
	m["参照"] = func(_ Context, a []value.Value) (value.Value, error) {
		return arrayReference(Arg(a, 0), Arg(a, 1))
	}
	m["配列参照"] = m["参照"]
	m["配列足"] = func(_ Context, a []value.Value) (value.Value, error) {
		left, ok := Arg(a, 0).Array()
		if !ok {
			return cloneValue(Arg(a, 0)), nil
		}
		items := make([]value.Value, 0, left.Len())
		for i := 0; i < left.Len(); i++ {
			items = append(items, left.Get(i))
		}
		if right, ok := Arg(a, 1).Array(); ok {
			for i := 0; i < right.Len(); i++ {
				items = append(items, right.Get(i))
			}
		} else {
			items = append(items, Arg(a, 1))
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}
	m["配列入替"] = func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok {
			return value.Undefined(), errors.New("『配列入替』の第1引数には配列を指定してください。")
		}
		i, j := int(value.ToNumber(Arg(a, 1))), int(value.ToNumber(Arg(a, 2)))
		x, y := arr.Get(i), arr.Get(j)
		arr.Set(i, y)
		arr.Set(j, x)
		return Arg(a, 0), nil
	}

	// --- 関数を受け取る命令 ---

	m["配列マップ"] = func(ctx Context, a []value.Value) (value.Value, error) {
		return eachElement(ctx, a, func(out *[]value.Value, item, got value.Value) {
			*out = append(*out, got)
		})
	}
	m["配列関数適用"] = m["配列マップ"]

	m["配列フィルタ"] = func(ctx Context, a []value.Value) (value.Value, error) {
		return eachElement(ctx, a, func(out *[]value.Value, item, got value.Value) {
			if value.ToBool(got) {
				*out = append(*out, item)
			}
		})
	}
	m["配列カスタムソート"] = func(ctx Context, a []value.Value) (value.Value, error) {
		fn, ok := Arg(a, 0).Func()
		if !ok && Arg(a, 0).Kind() == value.KindString {
			fn = ctx.FindFunc(value.ToString(Arg(a, 0)))
			ok = fn != nil
		}
		arr, arrOK := Arg(a, 1).Array()
		if !ok || !arrOK {
			return value.Undefined(), errors.New("『配列カスタムソート』には関数と配列を指定する必要があります。")
		}
		var callErr error
		arr.SortStable(func(x, y value.Value) bool {
			if callErr != nil {
				return false
			}
			got, err := ctx.CallFunc(fn, []value.Value{x, y})
			if err != nil {
				callErr = err
				return false
			}
			return value.ToNumber(got) < 0
		})
		if callErr != nil {
			return value.Undefined(), callErr
		}
		return Arg(a, 1), nil
	}

	// --- 二次元配列処理 ---
	m["表ソート"] = tableSort(false)
	m["表数値ソート"] = tableSort(true)
	m["表ピックアップ"] = tableFilter(func(cell, wanted value.Value) bool {
		return strings.Contains(value.ToString(cell), value.ToString(wanted))
	})
	m["表完全一致ピックアップ"] = tableFilter(value.StrictEquals)
	m["表検索"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表検索", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		col, start, wanted := Arg(a, 1), int(value.ToNumber(Arg(a, 2))), Arg(a, 3)
		for i := max(start, 0); i < table.Len(); i++ {
			if value.StrictEquals(tableCell(table.Get(i), col), wanted) {
				return value.Number(float64(i)), nil
			}
		}
		return value.Number(-1), nil
	}
	m["表列数"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表列数", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		cols := 1
		for i := 0; i < table.Len(); i++ {
			if n := elementCount(table.Get(i)); n > cols {
				cols = n
			}
		}
		return value.Number(float64(cols)), nil
	}
	m["表行数"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表行数", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		return value.Number(float64(table.Len())), nil
	}
	m["表行列交換"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表行列交換", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		return transposeTable("表行列交換", table, false)
	}
	m["表右回転"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表右回転", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		return transposeTable("表右回転", table, true)
	}
	m["表重複削除"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表重複削除", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		col := Arg(a, 1)
		seen := map[string]bool{}
		rows := make([]value.Value, 0, table.Len())
		for i := 0; i < table.Len(); i++ {
			key := value.ToString(tableCell(table.Get(i), col))
			if !seen[key] {
				seen[key] = true
				rows = append(rows, table.Get(i))
			}
		}
		return value.ArrayValue(value.NewArray(rows...)), nil
	}
	m["表列取得"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表列取得", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		col := Arg(a, 1)
		items := make([]value.Value, table.Len())
		for i := range items {
			items[i] = tableCell(table.Get(i), col)
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}
	m["表列挿入"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表列挿入", Arg(a, 0))
		column, ok := Arg(a, 2).Array()
		if err != nil || !ok {
			if err != nil {
				return value.Undefined(), err
			}
			return value.Undefined(), errors.New("『表列挿入』の挿入値には配列を指定する必要があります。")
		}
		at := int(value.ToNumber(Arg(a, 1)))
		rows := make([]value.Value, 0, table.Len())
		for i := 0; i < table.Len(); i++ {
			row, ok := table.Get(i).Array()
			if !ok {
				return value.Undefined(), errors.New("『表列挿入』の各行は配列でなければなりません。")
			}
			copyRow := value.NewArray(row.Values()...)
			copyRow.Insert(at, column.Get(i))
			rows = append(rows, value.ArrayValue(copyRow))
		}
		return value.ArrayValue(value.NewArray(rows...)), nil
	}
	m["表列削除"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表列削除", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		at := int(value.ToNumber(Arg(a, 1)))
		rows := make([]value.Value, 0, table.Len())
		for i := 0; i < table.Len(); i++ {
			row, ok := table.Get(i).Array()
			if !ok {
				return value.Undefined(), errors.New("『表列削除』の各行は配列でなければなりません。")
			}
			copyRow := value.NewArray(row.Values()...)
			copyRow.Remove(at, 1)
			rows = append(rows, value.ArrayValue(copyRow))
		}
		return value.ArrayValue(value.NewArray(rows...)), nil
	}
	m["表列合計"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表列合計", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		col, total := Arg(a, 1), 0.0
		for i := 0; i < table.Len(); i++ {
			total += value.ToNumber(tableCell(table.Get(i), col))
		}
		return value.Number(total), nil
	}
	m["表曖昧検索"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表曖昧検索", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		start, col := int(value.ToNumber(Arg(a, 1))), Arg(a, 2)
		re, err := regexp.Compile(str(a, 3))
		if err != nil {
			return value.Undefined(), err
		}
		for i := max(start, 0); i < table.Len(); i++ {
			if re.MatchString(value.ToString(tableCell(table.Get(i), col))) {
				return value.Number(float64(i)), nil
			}
		}
		return value.Number(-1), nil
	}
	m["表正規表現ピックアップ"] = func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表正規表現ピックアップ", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		col := Arg(a, 1)
		re, err := regexp.Compile(str(a, 2))
		if err != nil {
			return value.Undefined(), err
		}
		rows := make([]value.Value, 0)
		for i := 0; i < table.Len(); i++ {
			if re.MatchString(value.ToString(tableCell(table.Get(i), col))) {
				rows = append(rows, cloneValue(table.Get(i)))
			}
		}
		return value.ArrayValue(value.NewArray(rows...)), nil
	}
	m["表グループ集計"] = tableGroupAggregate // @二次元配列Aをキー列でグループ化し、集計定義{出力列名:{「列」:列,「方法」:「合計|件数|平均|最大|最小」}}に従って集計して返す。数値にできないセルは件数を除き集計から除外する。 // @ひょうぐるーぷしゅうけい
	m["表結合"] = tableJoin               // @二次元配列Aのキー列で二次元配列Bを引いて列を連結する(左結合)。Bに一致するキーがない行は空文字列で埋め、Bでキーが重複する場合は最初の行を使う。 // @ひょうけつごう
}

// aggSpec は表グループ集計の集計定義1件を表す。
type aggSpec struct {
	name   string
	col    value.Value
	hasCol bool
	method string
}

// aggState は1グループ×1集計定義の逐次集計状態を表す。
type aggState struct {
	n   int // 数値にできたセルの件数
	sum float64
	max float64
	min float64
}

// add は数値セルを1件取り込む。
func (st *aggState) add(f float64) {
	if st.n == 0 || f > st.max {
		st.max = f
	}
	if st.n == 0 || f < st.min {
		st.min = f
	}
	st.sum += f
	st.n++
}

// result は集計方法に応じた結果を返す。件数は呼び出し側で扱う。
// 数値セルが無いとき、合計は0、平均・最大・最小は空文字列になる。
func (st *aggState) result(method string) value.Value {
	switch method {
	case "合計":
		return value.Number(st.sum)
	case "平均":
		if st.n == 0 {
			return value.String("")
		}
		return value.Number(st.sum / float64(st.n))
	case "最大":
		if st.n == 0 {
			return value.String("")
		}
		return value.Number(st.max)
	case "最小":
		if st.n == 0 {
			return value.String("")
		}
		return value.Number(st.min)
	}
	return value.String("")
}

// tableRowKind は行が辞書行か配列行かを返す。どちらでもなければ ok が false になる。
func tableRowKind(row value.Value) (isDict, ok bool) {
	if _, is := row.Dict(); is {
		return true, true
	}
	if _, is := row.Array(); is {
		return false, true
	}
	return false, false
}

// validateTableRows は表の各行が配列行か辞書行のどちらかにそろっているか検証する。
// 空表は検証せず、先頭行が辞書行かどうかを返す。
func validateTableRows(fn string, table *value.Array) (bool, error) {
	if table.Len() == 0 {
		return false, nil
	}
	first, _ := tableRowKind(table.Get(0))
	for i := 0; i < table.Len(); i++ {
		isDict, ok := tableRowKind(table.Get(i))
		if !ok {
			return false, errors.New("『" + fn + "』の各行は配列か辞書でなければなりません。")
		}
		if isDict != first {
			return false, errors.New("『" + fn + "』の表の行に配列と辞書が混在しています。どちらかにそろえてください。")
		}
	}
	return first, nil
}

// tableGroupAggregate は表をキー列でグループ化して集計する。
// 行を1回だけ走査し、グループごとの状態を逐次更新する。
func tableGroupAggregate(_ Context, a []value.Value) (value.Value, error) {
	table, err := requireTable("表グループ集計", Arg(a, 0))
	if err != nil {
		return value.Undefined(), err
	}
	keyCol := Arg(a, 1)
	def, ok := Arg(a, 2).Dict()
	if !ok {
		return value.Undefined(), errors.New("『表グループ集計』の集計定義には辞書を指定する必要があります。")
	}
	specs := make([]aggSpec, 0, def.Len())
	for _, name := range def.Keys() {
		v, _ := def.Get(name)
		d, ok := v.Dict()
		if !ok {
			return value.Undefined(), errors.New("『表グループ集計』の集計定義『" + name + "』には辞書を指定する必要があります。")
		}
		sp := aggSpec{name: name}
		mv, _ := d.Get("方法")
		sp.method = value.ToString(mv)
		switch sp.method {
		case "合計", "件数", "平均", "最大", "最小":
		default:
			return value.Undefined(), errors.New("『表グループ集計』の集計定義『" + name + "』の方法『" + sp.method + "』は未対応です。")
		}
		if c, has := d.Get("列"); has {
			sp.col, sp.hasCol = c, true
		}
		if !sp.hasCol && sp.method != "件数" {
			return value.Undefined(), errors.New("『表グループ集計』の集計定義『" + name + "』には「列」が必要です。")
		}
		specs = append(specs, sp)
	}
	if table.Len() == 0 {
		return value.ArrayValue(value.NewArray()), nil
	}
	dictRows, err := validateTableRows("表グループ集計", table)
	if err != nil {
		return value.Undefined(), err
	}
	if dictRows {
		if keyCol.Kind() != value.KindString {
			return value.Undefined(), errors.New("『表グループ集計』の辞書行ではキー列に列名を指定する必要があります。")
		}
		keyName := value.ToString(keyCol)
		for _, sp := range specs {
			if sp.name == keyName {
				return value.Undefined(), errors.New("『表グループ集計』の集計定義『" + sp.name + "』がキー列と重複しています。")
			}
		}
	}
	// グループは最初に現れた順に並べる
	type group struct {
		key    value.Value
		count  int
		states []aggState
	}
	index := map[string]int{}
	groups := []*group{}
	for i := 0; i < table.Len(); i++ {
		row := table.Get(i)
		kv := tableCell(row, keyCol)
		ks := value.ToString(kv)
		gi, found := index[ks]
		if !found {
			gi = len(groups)
			index[ks] = gi
			groups = append(groups, &group{key: kv, states: make([]aggState, len(specs))})
		}
		g := groups[gi]
		g.count++
		for si, sp := range specs {
			if sp.method == "件数" {
				continue
			}
			// 数値にできないセルは合計・平均・最大・最小から除外する
			f := value.ParseFloat(tableCell(row, sp.col))
			if math.IsNaN(f) {
				continue
			}
			g.states[si].add(f)
		}
	}
	out := make([]value.Value, 0, len(groups))
	for _, g := range groups {
		results := make([]value.Value, len(specs))
		for si, sp := range specs {
			if sp.method == "件数" {
				results[si] = value.Number(float64(g.count))
			} else {
				results[si] = g.states[si].result(sp.method)
			}
		}
		if dictRows {
			d := value.NewDict()
			d.Set(value.ToString(keyCol), g.key)
			for si, sp := range specs {
				d.Set(sp.name, results[si])
			}
			out = append(out, value.DictValue(d))
		} else {
			row := append([]value.Value{g.key}, results...)
			out = append(out, value.ArrayValue(value.NewArray(row...)))
		}
	}
	return value.ArrayValue(value.NewArray(out...)), nil
}

// tableJoin は左表のキー列で右表を引いて列を連結する(左結合)。
func tableJoin(_ Context, a []value.Value) (value.Value, error) {
	left, err := requireTable("表結合", Arg(a, 0))
	if err != nil {
		return value.Undefined(), err
	}
	right, err := requireTable("表結合", Arg(a, 1))
	if err != nil {
		return value.Undefined(), err
	}
	keyCol := Arg(a, 2)
	if left.Len() == 0 {
		return value.ArrayValue(value.NewArray()), nil
	}
	leftDict, err := validateTableRows("表結合", left)
	if err != nil {
		return value.Undefined(), err
	}
	if right.Len() == 0 {
		return cloneValue(Arg(a, 0)), nil
	}
	rightDict, err := validateTableRows("表結合", right)
	if err != nil {
		return value.Undefined(), err
	}
	if leftDict != rightDict {
		return value.Undefined(), errors.New("『表結合』の左右の表は、配列行か辞書行のどちらかにそろえる必要があります。")
	}
	// 右表の索引。キーが重複する場合は最初の行を採用し、キーが無い行は対象にしない
	index := map[string]value.Value{}
	for i := 0; i < right.Len(); i++ {
		row := right.Get(i)
		kv := tableCell(row, keyCol)
		if kv.Kind() == value.KindUndefined {
			continue
		}
		ks := value.ToString(kv)
		if _, found := index[ks]; !found {
			index[ks] = row
		}
	}
	// 左行のキーに対応する右行を探す。キーが無い左行は一致なしとする
	lookup := func(row value.Value) (value.Value, bool) {
		kv := tableCell(row, keyCol)
		if kv.Kind() == value.KindUndefined {
			return value.Undefined(), false
		}
		rr, found := index[value.ToString(kv)]
		return rr, found
	}
	out := make([]value.Value, 0, left.Len())
	if leftDict {
		// 右表のキー列以外の列名を出現順に集める
		keyName := value.ToString(keyCol)
		seen := map[string]bool{}
		rightKeys := []string{}
		for i := 0; i < right.Len(); i++ {
			rd, _ := right.Get(i).Dict()
			for _, k := range rd.Keys() {
				if k == keyName || seen[k] {
					continue
				}
				seen[k] = true
				rightKeys = append(rightKeys, k)
			}
		}
		for i := 0; i < left.Len(); i++ {
			ld, _ := left.Get(i).Dict()
			merged := cloneValue(value.DictValue(ld))
			md, _ := merged.Dict()
			var rd *value.Dict
			if rr, found := lookup(left.Get(i)); found {
				rd, _ = rr.Dict()
			}
			for _, k := range rightKeys {
				// 同名の列は左を優先する
				if _, exists := md.Get(k); exists {
					continue
				}
				if rd != nil {
					if v, has := rd.Get(k); has {
						md.Set(k, cloneValue(v))
						continue
					}
				}
				md.Set(k, value.String(""))
			}
			out = append(out, merged)
		}
		return value.ArrayValue(value.NewArray(out...)), nil
	}
	// 配列行: 右表の列数は最大行長で決め、キー列(列番号)を除く
	width := 0
	for i := 0; i < right.Len(); i++ {
		rr, _ := right.Get(i).Array()
		width = max(width, rr.Len())
	}
	skip, hasSkip := value.AsArrayIndex(keyCol)
	rightCols := make([]int, 0, width)
	for c := 0; c < width; c++ {
		if hasSkip && c == skip {
			continue
		}
		rightCols = append(rightCols, c)
	}
	for i := 0; i < left.Len(); i++ {
		lr, _ := left.Get(i).Array()
		row := make([]value.Value, 0, lr.Len()+len(rightCols))
		for c := 0; c < lr.Len(); c++ {
			row = append(row, joinCell(lr.Get(c)))
		}
		rr, found := lookup(left.Get(i))
		for _, c := range rightCols {
			if found {
				row = append(row, joinCell(tableCell(rr, value.Number(float64(c)))))
			} else {
				row = append(row, value.String(""))
			}
		}
		out = append(out, value.ArrayValue(value.NewArray(row...)))
	}
	return value.ArrayValue(value.NewArray(out...)), nil
}

// joinCell は表結合の出力セルを複製し、undefined は空文字列にする。
func joinCell(v value.Value) value.Value {
	if v.Kind() == value.KindUndefined {
		return value.String("")
	}
	return cloneValue(v)
}

// spliceStartInt は JS の ToIntegerOrInfinity 相当の変換を行う。
// 0方向へ切り捨て、int の範囲を超える値は範囲内に寄せる。
func spliceStartInt(f float64) int {
	if f >= float64(math.MaxInt) {
		return math.MaxInt
	}
	if f <= float64(math.MinInt) {
		return math.MinInt
	}
	return int(f)
}

// shuffleArray は本家 TypeScript 版と同じ Fisher-Yates 法で配列をその場で
// 並べ替える。intn は [0, n) の一様な整数を返す関数で、本番では
// math/rand/v2 の IntN を渡し、テストでは決定的な系列に差し替える (#345)。
func shuffleArray(arr *value.Array, intn func(int) int) {
	for i := arr.Len() - 1; i > 0; i-- {
		j := intn(i + 1)
		item := arr.Get(i)
		arr.Set(i, arr.Get(j))
		arr.Set(j, item)
	}
}

func requireTable(name string, v value.Value) (*value.Array, error) {
	table, ok := v.Array()
	if !ok {
		return nil, errors.New("『" + name + "』には配列を指定する必要があります。")
	}
	return table, nil
}

func tableCell(row, col value.Value) value.Value {
	if items, ok := row.Array(); ok {
		if idx, isIdx := value.AsArrayIndex(col); isIdx {
			return items.Get(idx)
		}
		return items.GetProp(value.ToString(col))
	}
	if dict, ok := row.Dict(); ok {
		v, _ := dict.Get(value.ToString(col))
		return v
	}
	if row.Kind() == value.KindString {
		runes := []rune(value.ToString(row))
		i := int(value.ToNumber(col))
		if i >= 0 && i < len(runes) {
			return value.String(string(runes[i]))
		}
	}
	return value.Undefined()
}

func tableSort(numeric bool) Impl {
	return func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表ソート", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		col := Arg(a, 1)
		table.SortStable(func(x, y value.Value) bool {
			if numeric {
				return value.ToNumber(tableCell(x, col)) < value.ToNumber(tableCell(y, col))
			}
			return value.ToString(tableCell(x, col)) < value.ToString(tableCell(y, col))
		})
		return Arg(a, 0), nil
	}
}

func tableFilter(match func(cell, wanted value.Value) bool) Impl {
	return func(_ Context, a []value.Value) (value.Value, error) {
		table, err := requireTable("表ピックアップ", Arg(a, 0))
		if err != nil {
			return value.Undefined(), err
		}
		col, wanted := Arg(a, 1), Arg(a, 2)
		rows := make([]value.Value, 0)
		for i := 0; i < table.Len(); i++ {
			if match(tableCell(table.Get(i), col), wanted) {
				rows = append(rows, table.Get(i))
			}
		}
		return value.ArrayValue(value.NewArray(rows...)), nil
	}
}

func transposeTable(name string, table *value.Array, rotate bool) (value.Value, error) {
	cols := 1
	for i := 0; i < table.Len(); i++ {
		row, ok := table.Get(i).Array()
		if !ok {
			return value.Undefined(), errors.New("『" + name + "』の各行は配列でなければなりません。")
		}
		if row.Len() > cols {
			cols = row.Len()
		}
	}
	rows := make([]value.Value, 0, cols)
	for r := 0; r < cols; r++ {
		items := make([]value.Value, table.Len())
		for c := 0; c < table.Len(); c++ {
			source := c
			if rotate {
				source = table.Len() - c - 1
			}
			cell := tableCell(table.Get(source), value.Number(float64(r)))
			if cell.Kind() == value.KindUndefined && !rotate {
				cell = value.String("")
			}
			items[c] = cell
		}
		rows = append(rows, value.ArrayValue(value.NewArray(items...)))
	}
	return value.ArrayValue(value.NewArray(rows...)), nil
}

func arrayReference(container, index value.Value) (value.Value, error) {
	if span, ok := index.Dict(); ok {
		first, firstOK := span.Get("先頭")
		last, lastOK := span.Get("末尾")
		if firstOK && lastOK {
			// int化すると Inf/NaN/巨大値で不定動作になるため、float64のまま正規化する (#342)
			startF, endF := value.ToNumber(first), value.ToNumber(last)+1
			switch container.Kind() {
			case value.KindArray:
				a, _ := container.Array()
				start, end := jsSliceBounds(a.Len(), startF, endF)
				items := make([]value.Value, 0, end-start)
				for i := start; i < end; i++ {
					items = append(items, a.Get(i))
				}
				return value.ArrayValue(value.NewArray(items...)), nil
			case value.KindString:
				r := []rune(value.ToString(container))
				start, end := jsSubstringBounds(len(r), startF, endF)
				return value.String(string(r[start:end])), nil
			}
		}
	}
	switch container.Kind() {
	case value.KindArray:
		a, _ := container.Array()
		if idx, ok := value.AsArrayIndex(index); ok {
			return a.Get(idx), nil
		}
		return a.GetProp(value.ToString(index)), nil
	case value.KindDict:
		d, _ := container.Dict()
		if got, found := d.Get(value.ToString(index)); found {
			return got, nil
		}
		return value.Undefined(), nil
	case value.KindString:
		if n, ok := index.Number(); ok {
			i := int(n)
			r := []rune(value.ToString(container))
			if i < 0 || i >= len(r) {
				return value.Undefined(), nil
			}
			return value.String(string(r[i])), nil
		}
	}
	return value.Undefined(), errors.New("『参照』で文字列/配列/辞書型以外の値が指定されました。")
}

// jsSubstringBounds は JS の String.prototype.substring(start, end) と同じ規約で
// 長さnの範囲を [s, e) に正規化する。本家の『参照』(文字列) の挙動 (#342)。
//
// NaN は 0、負数は 0、n 超は n、小数は 0 方向へ切り捨てる。
// start > end のときは入れ替える。float64 のままクランプしてから int にする。
func jsSubstringBounds(n int, start, end float64) (int, int) {
	clamp := func(x float64) int {
		if math.IsNaN(x) || x <= 0 {
			return 0
		}
		if x >= float64(n) {
			return n
		}
		return int(math.Trunc(x))
	}
	s, e := clamp(start), clamp(end)
	if s > e {
		s, e = e, s
	}
	return s, e
}

// jsSliceStart は JS の Array.prototype.slice の開始位置の正規化である。
// NaN は 0、小数は切り捨て、負数は末尾から数え、範囲は [0, n] に収める。
func jsSliceStart(n int, x float64) int {
	if math.IsNaN(x) {
		return 0
	}
	x = math.Trunc(x)
	if x < 0 {
		x += float64(n)
		if x < 0 {
			return 0
		}
	}
	if x > float64(n) {
		return n
	}
	return int(x)
}

// jsSliceBounds は JS の Array.prototype.slice(start, end) と同じ規約で
// 長さnの範囲を [s, e) に正規化する。本家の『参照』(配列) の挙動 (#342)。
// 正規化後に e < s なら空にする (substring と違い入れ替えない)。
func jsSliceBounds(n int, start, end float64) (int, int) {
	s, e := jsSliceStart(n, start), jsSliceStart(n, end)
	if e < s {
		e = s
	}
	return s, e
}

// jsSpliceBounds は本家の a.splice(先頭, 末尾-先頭+1) に対応する、
// 開始位置と削除数を返す。開始は slice と同じ正規化、削除数は
// NaN・負数を 0 とし、残りの要素数までに制限する (#342)。
func jsSpliceBounds(n int, first, last float64) (int, int) {
	s := jsSliceStart(n, first)
	c := last - first + 1
	if math.IsNaN(c) || c <= 0 {
		return s, 0
	}
	if c >= float64(n-s) {
		return s, n - s
	}
	return s, int(math.Trunc(c))
}

// eachElement runs a function value over every element of an array and lets
// collect decide what to keep. 『配列マップ』 and 『配列フィルタ』 differ only there.
func eachElement(ctx Context, a []value.Value, collect func(out *[]value.Value, item, got value.Value)) (value.Value, error) {
	fn, ok := Arg(a, 0).Func()
	if !ok && Arg(a, 0).Kind() == value.KindString {
		fn = ctx.FindFunc(value.ToString(Arg(a, 0)))
		ok = fn != nil
	}
	if !ok {
		return value.Undefined(), errors.New("配列に適用する関数が関数ではありません。")
	}
	arr, ok := Arg(a, 1).Array()
	if !ok {
		return value.Undefined(), errors.New("配列以外が指定されました。")
	}
	var out []value.Value
	for i := 0; i < arr.Len(); i++ {
		item := arr.Get(i)
		got, err := ctx.CallFunc(fn, []value.Value{item})
		if err != nil {
			return value.Undefined(), err
		}
		collect(&out, item, got)
	}
	return value.ArrayValue(value.NewArray(out...)), nil
}

// arrayCut removes one element by index from an array, or one key from a
// dictionary, and returns what was removed.
func arrayCut(container, index value.Value) (value.Value, error) {
	switch container.Kind() {
	case value.KindArray:
		arr, _ := container.Array()
		if span, ok := index.Dict(); ok {
			first, firstOK := span.Get("先頭")
			last, lastOK := span.Get("末尾")
			if firstOK && lastOK {
				start, count := jsSpliceBounds(arr.Len(), value.ToNumber(first), value.ToNumber(last))
				removed := arr.Remove(start, count)
				return value.ArrayValue(value.NewArray(removed...)), nil
			}
		}
		removed := arr.Remove(int(value.ToNumber(index)), 1)
		if len(removed) == 0 {
			return value.Null(), nil
		}
		return removed[0], nil
	case value.KindDict:
		d, _ := container.Dict()
		key := value.ToString(index)
		v, ok := d.Get(key)
		if !ok {
			return value.Null(), nil
		}
		d.Delete(key)
		return v, nil
	}
	return value.Null(), nil
}

func makeArrayShape(item, shape value.Value) value.Value {
	if dims, ok := shape.Array(); ok {
		if dims.Len() == 0 {
			return value.ArrayValue(value.NewArray())
		}
		count := max(int(value.ToNumber(dims.Get(0))), 0)
		if dims.Len() == 1 {
			values := make([]value.Value, count)
			for i := range values {
				values[i] = cloneValue(item)
			}
			return value.ArrayValue(value.NewArray(values...))
		}
		restValues := make([]value.Value, dims.Len()-1)
		for i := 1; i < dims.Len(); i++ {
			restValues[i-1] = dims.Get(i)
		}
		rest := value.ArrayValue(value.NewArray(restValues...))
		values := make([]value.Value, count)
		for i := range values {
			values[i] = makeArrayShape(item, rest)
		}
		return value.ArrayValue(value.NewArray(values...))
	}
	count := max(int(value.ToNumber(shape)), 0)
	values := make([]value.Value, count)
	for i := range values {
		values[i] = cloneValue(item)
	}
	return value.ArrayValue(value.NewArray(values...))
}

// reduceNumbers builds 『配列最大値』 and 『配列最小値』.
func reduceNumbers(f func(a, b float64) float64) Impl {
	return func(_ Context, a []value.Value) (value.Value, error) {
		arr, ok := Arg(a, 0).Array()
		if !ok || arr.Len() == 0 {
			return value.Undefined(), errors.New("空の配列は集計できません。")
		}
		acc := value.ToNumber(arr.Get(0))
		for i := 1; i < arr.Len(); i++ {
			acc = f(acc, value.ToNumber(arr.Get(i)))
		}
		return value.Number(acc), nil
	}
}

// maxRangeLength は『配列連番作成』が生成できる要素数の上限。
// 本家 TypeScript 版 plugin_system_array.mts の MAX_RANGE_LENGTH と同じ値。
// うっかり広い範囲を指定したときにメモリが枯渇するのを防ぐ (#2472)。
const maxRangeLength = 1000000

// maxSafeInteger は JS の Number.MAX_SAFE_INTEGER (2の53乗-1)。
// 絶対値がこれを超える値は1を足しても値が変わらず、ループが進展しなくなる。
const maxSafeInteger = 9007199254740991

// rangeEndpoint は『配列連番作成』の端点を有限の数値に整える。
//
// 本家と同じく、数値はそのまま、空でない文字列は数値として読む。
// 空文字列・空白だけの文字列や数値以外の値は有限な数値にできないので
// エラーにする。小数の端点(1.5から3.5までなど)は従来どおり許すため、
// 整数かどうかではなく絶対値の大きさだけを見る (#2472)。
func rangeEndpoint(v value.Value) (float64, error) {
	var n float64
	switch v.Kind() {
	case value.KindNumber:
		n, _ = v.Number()
	case value.KindString:
		s, _ := v.String()
		// 空白の判定は value.ToNumber と同じ JS の trim に合わせる。
		// strings.TrimSpace は BOM(U+FEFF) を残すため、ToNumber が0にする
		// 文字列を空と判定できず、本家ならエラーになる入力を通してしまう
		if value.TrimJSSpace(s) == "" {
			n = math.NaN()
		} else {
			n = value.ToNumber(v)
		}
	default:
		n = math.NaN()
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, errors.New("『配列連番作成』には有限の数値を指定してください。")
	}
	if math.Abs(n) > maxSafeInteger {
		return 0, errors.New("『配列連番作成』には絶対値が2の53乗-1(9007199254740991)以下の数値を指定してください。")
	}
	return n, nil
}

// rangeCapacity は確保量の目安を返す。実際の要素数は生成しながら数えるので、
// ここでは上限を超えて確保しないことだけを守る (#2472)。
func rangeCapacity(from, to float64) int {
	if to < from {
		return 0
	}
	if n := to - from + 1; n < maxRangeLength {
		return int(n)
	}
	return maxRangeLength
}

// elementCount reports the number of elements: array length, dictionary key
// count, or rune count for a string. Anything else counts as one.
func elementCount(v value.Value) int {
	switch v.Kind() {
	case value.KindArray:
		arr, _ := v.Array()
		return arr.Len()
	case value.KindDict:
		d, _ := v.Dict()
		return d.Len()
	case value.KindString:
		s, _ := v.String()
		return runeLen(s)
	}
	return 1
}

// cloneValue は値の深いコピー（ディープコピー）を作成する。
// 循環参照（自己参照プロパティなど）が存在する場合も無限再帰せず複製する。
func cloneValue(v value.Value) value.Value {
	return cloneValueSeen(v, make(map[any]value.Value))
}

func cloneValueSeen(v value.Value, seen map[any]value.Value) value.Value {
	switch v.Kind() {
	case value.KindArray:
		arr, _ := v.Array()
		if existing, ok := seen[arr]; ok {
			return existing
		}
		newArr := value.NewArray()
		res := value.ArrayValue(newArr)
		seen[arr] = res

		for i := 0; i < arr.Len(); i++ {
			newArr.Set(i, cloneValueSeen(arr.Get(i), seen))
		}
		if props := arr.Props(); props != nil {
			for _, k := range props.Keys() {
				if item, ok := props.Get(k); ok {
					newArr.SetProp(k, cloneValueSeen(item, seen))
				}
			}
		}
		return res

	case value.KindDict:
		d, _ := v.Dict()
		if existing, ok := seen[d]; ok {
			return existing
		}
		out := value.NewDict()
		res := value.DictValue(out)
		seen[d] = res

		for _, k := range d.Keys() {
			item, _ := d.Get(k)
			out.Set(k, cloneValueSeen(item, seen))
		}
		return res
	}
	return v
}
