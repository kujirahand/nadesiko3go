package stdlib

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/value"
)

// 業務日付（営業日・祝日・月末）の命令 (#644)。
// 日本の祝日は年ごとに規則から生成する。保証範囲は2016〜2099年。

const businessDateLayout = "2006/01/02"

const (
	// 祝日の保証範囲（年）
	holidayMinYear = 2016
	holidayMaxYear = 2099
	// 営業日加算・減算で受け付ける営業日数の絶対値の上限
	maxBusinessDays = 100000
)

// holidayCache は年→祝日集合のキャッシュ（並行安全）。
// 格納された map は読み取り専用として扱うこと。
var holidayCache sync.Map // map[int]map[string]bool

// parseBusinessDate は業務日付命令用の日付パース。
// 時刻だけの入力（"12:34" など）はエラーにする。limitYear が真なら年を2016〜2099に制限する。
func parseBusinessDate(s string, loc *time.Location, limitYear bool) (time.Time, error) {
	// parseDate が受理する日付ありの形式は必ず "/" か "-" を含む
	if !strings.ContainsAny(s, "/-") {
		return time.Time{}, fmt.Errorf("日付の形式が不正です（日付部分がありません）: %s", s)
	}
	t, err := parseDate(s, loc)
	if err != nil {
		return time.Time{}, err
	}
	if limitYear && (t.Year() < holidayMinYear || t.Year() > holidayMaxYear) {
		return time.Time{}, fmt.Errorf("祝日を判定できるのは%d年〜%d年の日付です: %s", holidayMinYear, holidayMaxYear, s)
	}
	return t, nil
}

func businessDateImpls(m map[string]Impl) {
	m["営業日"] = func(ctx Context, a []value.Value) (value.Value, error) { // @日付Aが営業日(土日・日本の祝日以外)かどうかを真偽値で返す(2016〜2099年) // @えいぎょうび
		t, err := parseBusinessDate(str(a, 0), ctx.Now().Location(), true)
		if err != nil {
			return value.Undefined(), err
		}
		return value.Bool(isBusinessDay(t)), nil
	}
	m["祝日"] = func(ctx Context, a []value.Value) (value.Value, error) { // @日付Aが日本の祝日(振替休日・国民の休日を含む)かどうかを真偽値で返す(2016〜2099年) // @しゅくじつ
		t, err := parseBusinessDate(str(a, 0), ctx.Now().Location(), true)
		if err != nil {
			return value.Undefined(), err
		}
		return value.Bool(isJapaneseHoliday(t)), nil
	}
	m["営業日加算"] = func(ctx Context, a []value.Value) (value.Value, error) { // @日付AのB営業日後の日付を「YYYY/MM/DD」形式で返す // @えいぎょうびかさん
		return addBusinessDays(ctx, str(a, 0), value.ToNumber(Arg(a, 1)), 1)
	}
	m["営業日減算"] = func(ctx Context, a []value.Value) (value.Value, error) { // @日付AのB営業日前の日付を「YYYY/MM/DD」形式で返す // @えいぎょうびげんさん
		return addBusinessDays(ctx, str(a, 0), value.ToNumber(Arg(a, 1)), -1)
	}
	m["月末取得"] = func(ctx Context, a []value.Value) (value.Value, error) { // @日付Aが属する月の末日を「YYYY/MM/DD」形式で返す // @げつまつしゅとく
		t, err := parseBusinessDate(str(a, 0), ctx.Now().Location(), false)
		if err != nil {
			return value.Undefined(), err
		}
		// 戻り値は常に YYYY/MM/DD 形式（時刻部分は付かない）
		last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location())
		return value.String(last.Format(businessDateLayout)), nil
	}
	m["祝日一覧取得"] = func(_ Context, a []value.Value) (value.Value, error) { // @A年(2016〜2099)の日本の祝日を「YYYY/MM/DD」形式の配列で返す // @しゅくじついちらんしゅとく
		y := value.ToNumber(Arg(a, 0))
		if math.IsNaN(y) || math.IsInf(y, 0) || y != math.Trunc(y) || y < holidayMinYear || y > holidayMaxYear {
			return value.Undefined(), fmt.Errorf("『祝日一覧取得』の年は%d〜%dの整数で指定してください", holidayMinYear, holidayMaxYear)
		}
		set := japaneseHolidays(int(y))
		keys := make([]string, 0, len(set))
		for k := range set {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		items := make([]value.Value, len(keys))
		for i, k := range keys {
			items[i] = value.String(k)
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}
}

// addBusinessDays は s の日付から n 営業日だけ dir 方向（1=加算 / -1=減算）へ進めた日付を返す。
// n が負なら逆方向へ進む。戻り値は常に YYYY/MM/DD 形式（n=0 でも時刻部分は付かない）。
func addBusinessDays(ctx Context, s string, n float64, dir int) (value.Value, error) {
	if math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || math.Abs(n) > maxBusinessDays {
		return value.Undefined(), fmt.Errorf("営業日数は絶対値%d以下の整数で指定してください", maxBusinessDays)
	}
	t, err := parseBusinessDate(s, ctx.Now().Location(), true)
	if err != nil {
		return value.Undefined(), err
	}
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	count := int(n) // 上限検証済みなのでオーバーフローしない
	step := dir
	if count < 0 {
		step, count = -step, -count
	}
	for count > 0 {
		t = t.AddDate(0, 0, step)
		if t.Year() < holidayMinYear || t.Year() > holidayMaxYear {
			return value.Undefined(), errors.New("営業日の計算結果が祝日の保証範囲外になりました")
		}
		if isBusinessDay(t) {
			count--
		}
	}
	return value.String(t.Format(businessDateLayout)), nil
}

func isBusinessDay(t time.Time) bool {
	if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	return !isJapaneseHoliday(t)
}

func isJapaneseHoliday(t time.Time) bool {
	return japaneseHolidays(t.Year())[t.Format(businessDateLayout)]
}

// japaneseHolidays はその年の祝日集合（キーは "2006/01/02"）を返す。
// 返した map は読み取り専用として扱うこと。
func japaneseHolidays(year int) map[string]bool {
	if v, ok := holidayCache.Load(year); ok {
		return v.(map[string]bool)
	}
	set := buildJapaneseHolidays(year)
	// 並行に構築された場合は先に登録された実体を使う
	v, _ := holidayCache.LoadOrStore(year, set)
	return v.(map[string]bool)
}

func buildJapaneseHolidays(year int) map[string]bool {
	utc := time.UTC
	national := map[string]bool{} // 規則で直接決まる「国民の祝日」
	add := func(month time.Month, day int) {
		national[time.Date(year, month, day, 0, 0, 0, 0, utc).Format(businessDateLayout)] = true
	}
	// n 番目の月曜日
	nthMonday := func(month time.Month, n int) int {
		first := time.Date(year, month, 1, 0, 0, 0, 0, utc)
		return 1 + (int(time.Monday)-int(first.Weekday())+7)%7 + (n-1)*7
	}

	// 固定日
	add(time.January, 1)
	add(time.February, 11)
	add(time.April, 29)
	add(time.May, 3)
	add(time.May, 4)
	add(time.May, 5)
	add(time.November, 3)
	add(time.November, 23)
	// 天皇誕生日
	switch {
	case year >= 2020:
		add(time.February, 23)
	case year >= 1989 && year != 2019:
		add(time.December, 23)
	}
	// 春分・秋分（1980〜2099年の近似式）
	y := float64(year - 1980)
	leap := (year - 1980) / 4
	add(time.March, int(20.8431+0.242194*y)-leap)
	add(time.September, int(23.2488+0.242194*y)-leap)

	// ハッピーマンデーと山の日（五輪特例年は別扱い）
	add(time.January, nthMonday(time.January, 2))
	add(time.September, nthMonday(time.September, 3))
	switch year {
	case 2020:
		add(time.July, 23)
		add(time.July, 24)
		add(time.August, 10)
	case 2021:
		add(time.July, 22)
		add(time.July, 23)
		add(time.August, 8)
	default:
		add(time.July, nthMonday(time.July, 3))
		add(time.October, nthMonday(time.October, 2))
		if year >= 2016 {
			add(time.August, 11)
		}
	}
	// 2019年の特別な祝日（4/30・5/2 は国民の休日の規則でも生成されるが和集合で吸収される）
	if year == 2019 {
		add(time.April, 30)
		add(time.May, 1)
		add(time.May, 2)
		add(time.October, 22)
	}

	// 振替休日: 日曜の国民の祝日の直後で、国民の祝日でも既存の振替でもない最初の日
	var sundays []time.Time
	for k := range national {
		d, _ := time.ParseInLocation(businessDateLayout, k, utc)
		if d.Weekday() == time.Sunday {
			sundays = append(sundays, d)
		}
	}
	sort.Slice(sundays, func(i, j int) bool { return sundays[i].Before(sundays[j]) })
	substitutes := map[string]bool{}
	for _, d := range sundays {
		d = d.AddDate(0, 0, 1)
		for national[d.Format(businessDateLayout)] || substitutes[d.Format(businessDateLayout)] {
			d = d.AddDate(0, 0, 1)
		}
		substitutes[d.Format(businessDateLayout)] = true
	}

	// 国民の休日: 前日・翌日がともに「国民の祝日」である平日（national だけで判定する）
	citizens := map[string]bool{}
	for d := time.Date(year, 1, 2, 0, 0, 0, 0, utc); d.Year() == year; d = d.AddDate(0, 0, 1) {
		k := d.Format(businessDateLayout)
		if national[k] || d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		if national[d.AddDate(0, 0, -1).Format(businessDateLayout)] && national[d.AddDate(0, 0, 1).Format(businessDateLayout)] {
			citizens[k] = true
		}
	}

	// national＋振替休日＋国民の休日の和集合
	set := make(map[string]bool, len(national)+len(substitutes)+len(citizens))
	for _, m := range []map[string]bool{national, substitutes, citizens} {
		for k := range m {
			set[k] = true
		}
	}
	return set
}
