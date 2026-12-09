package value

import (
	"math"
	"slices"
	"sort"
	"strconv"
)

// Array keeps explicit undefined values when it is extended, matching a
// JavaScript sparse array's observable reads without exposing Go nil values.
type Array struct {
	items []Value
	props *Dict // 配列の名前付きプロパティ（非整数キー用）
}

func NewArray(values ...Value) *Array {
	items := append([]Value(nil), values...)
	return &Array{items: items}
}

// GetProp は配列の名前付きプロパティを取得する。存在しない場合は Undefined() を返す。
func (a *Array) GetProp(key string) Value {
	if a.props == nil {
		return Undefined()
	}
	v, ok := a.props.Get(key)
	if !ok {
		return Undefined()
	}
	return v
}

// SetProp は配列の名前付きプロパティを設定する。
func (a *Array) SetProp(key string, v Value) {
	if a.props == nil {
		a.props = NewDict()
	}
	a.props.Set(key, v)
}

// Props は配列のプロパティ辞書を返す（存在しない場合は nil）。
func (a *Array) Props() *Dict {
	return a.props
}

// HasProp は指定した名前付きプロパティが存在するかどうかを返す。
func (a *Array) HasProp(key string) bool {
	if a.props == nil {
		return false
	}
	_, ok := a.props.Get(key)
	return ok
}

// DeleteProp は指定した名前付きプロパティを削除する。
func (a *Array) DeleteProp(key string) bool {
	if a.props == nil {
		return false
	}
	return a.props.Delete(key)
}

func (a *Array) Len() int { return len(a.items) }

func (a *Array) Get(index int) Value {
	if index < 0 || index >= len(a.items) {
		return Undefined()
	}
	return a.items[index]
}

func (a *Array) Set(index int, v Value) bool {
	if index < 0 {
		return false
	}
	if index >= len(a.items) {
		a.grow(index + 1)
	}
	a.items[index] = v
	return true
}

// grow は配列を n 要素に伸ばし、増えた分を undefined で埋める。
//
// 篩のように末尾の先へ1つずつ代入していく書き方では、append の伸長率
// (大きい配列では約1.25倍) だと写し直しが何度も起きる。容量が足りない
// ときは今の2倍以上を確保して、写し直しの回数と割り当て量を抑える
// (Sieve ベンチで 36MB → 22MB、実行時間 -8%)。
func (a *Array) grow(n int) {
	old := len(a.items)
	if n > cap(a.items) {
		newCap := 2 * cap(a.items)
		if newCap < n {
			newCap = n
		}
		items := make([]Value, old, newCap)
		copy(items, a.items)
		a.items = items
	}
	a.items = a.items[:n]
	for i := old; i < n; i++ {
		a.items[i] = Undefined()
	}
}

func (a *Array) Values() []Value {
	return append([]Value(nil), a.items...)
}

// Truncate shortens the array to n elements.
func (a *Array) Truncate(n int) {
	if n < 0 {
		n = 0
	}
	if n < len(a.items) {
		// 切り捨てる要素への参照を基底配列から消し、配列が生きている間も
		// 削除した値がGCで回収されるようにする (#343)。
		clear(a.items[n:])
		a.items = a.items[:n]
	}
}

// Insert puts v at index, shifting the rest right. An index past the end
// appends, and a negative index counts from the end, as splice does.
func (a *Array) Insert(index int, v Value) {
	index = a.clampSpliceStart(index)
	a.items = append(a.items, Undefined())
	copy(a.items[index+1:], a.items[index:])
	a.items[index] = v
}

// InsertAll は values の要素を index から順に一括挿入する。
//
// 非負の index では末尾を一度だけ伸ばし、後続要素を copy で一度だけ
// ずらすため、全体の移動量は O(len(a.items)+len(values)) で済む (#344)。
// 負の index では公式実装 (plugin_system_array) と同じく、splice ごとに
// 添字を再評価する意味を保つため、従来どおり要素ごとの Insert に委ねる。
// 挿入元が自分自身の要素列を参照していても結果が変わらないよう、
// 値列は最初に固定 (snapshot) する。
func (a *Array) InsertAll(index int, values []Value) {
	if len(values) == 0 {
		return
	}
	// 挿入元を固定し、自己挿入でも処理が終わるようにする。
	src := append([]Value(nil), values...)
	if index < 0 {
		// i は非負なので index+i が MinInt 側から溢れることはない。
		// 極端に負の index は Insert の clamp で毎回 0 になり、先頭への
		// 逆順挿入になる (公式実装で位置が -Inf の場合の挙動と同じ)。
		for i, item := range src {
			a.Insert(index+i, item)
		}
		return
	}
	if index > len(a.items) {
		index = len(a.items)
	}
	oldLen := len(a.items)
	count := len(src)
	a.items = slices.Grow(a.items, count)
	a.items = a.items[:oldLen+count]
	// 右側の既存要素を一度だけ移動する。copy は領域の重なりを安全に処理する。
	copy(a.items[index+count:], a.items[index:oldLen])
	copy(a.items[index:index+count], src)
}

// Remove takes count elements away starting at index and returns them, with
// the same clamping rules as splice.
func (a *Array) Remove(index, count int) []Value {
	index = a.clampSpliceStart(index)
	if count < 0 {
		count = 0
	}
	end := index + count
	if end > len(a.items) {
		end = len(a.items)
	}
	removed := append([]Value(nil), a.items[index:end]...)
	// 残存要素を前へ詰めた後、新しい長さより後ろに残る複製への参照を消し、
	// 削除した値がGCで回収されるようにする (#343)。
	// removed はコピーなので、利用側が保持しても値は失われない。
	newLen := len(a.items) - (end - index)
	copy(a.items[index:], a.items[end:])
	clear(a.items[newLen:])
	a.items = a.items[:newLen]
	return removed
}

// clampSpliceStart resolves a splice start index: negative counts from the
// end, and anything past the end lands at the end.
func (a *Array) clampSpliceStart(index int) int {
	if index < 0 {
		index += len(a.items)
		if index < 0 {
			index = 0
		}
	}
	if index > len(a.items) {
		index = len(a.items)
	}
	return index
}

// SortStable reorders the array in place, keeping equal elements in order.
func (a *Array) SortStable(less func(x, y Value) bool) {
	sort.SliceStable(a.items, func(i, j int) bool { return less(a.items[i], a.items[j]) })
}

// Reverse reverses the array in place.
func (a *Array) Reverse() {
	for i, j := 0, len(a.items)-1; i < j; i, j = i+1, j-1 {
		a.items[i], a.items[j] = a.items[j], a.items[i]
	}
}

// MaxArrayIndex はJavaScript (ECMA-262) の配列インデックスの上限（2^32 - 2）。
const MaxArrayIndex = 4294967294

// AsArrayIndex は値 v が配列要素のインデックス（非負整数）かどうかを判定し、
// 配列インデックスであればその整数値と true を返す。
// それ以外のキー（非数値文字列、負数、小数など）はオブジェクトのプロパティ名として扱う。
func AsArrayIndex(v Value) (int, bool) {
	switch v.Kind() {
	case KindNumber:
		n, _ := v.Number()
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || math.Trunc(n) != n || n > MaxArrayIndex {
			return 0, false
		}
		return int(n), true
	case KindString:
		s, _ := v.String()
		if s == "" {
			return 0, false
		}
		// 正準数値文字列: "0" は許容するが、先行ゼロを持つ "01" 等はプロパティ名
		if len(s) > 1 && s[0] == '0' {
			return 0, false
		}
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return 0, false
			}
		}
		u, err := strconv.ParseUint(s, 10, 64)
		if err != nil || u > MaxArrayIndex {
			return 0, false
		}
		return int(u), true
	default:
		return 0, false
	}
}
