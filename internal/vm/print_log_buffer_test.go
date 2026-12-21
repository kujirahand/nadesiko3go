package vm_test

import (
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/value"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

// 『表示』の表示ログ追記はバッファへ貯め、参照の直前にセルへ書き戻す (#581)。
// 末尾の `Z=表示ログ` は、表示ログを大域変数として確保するための参照。
func runPrintLog(t *testing.T, code string, names ...string) *vm.Result {
	t.Helper()
	r, err := vm.RunSource(code, "main.nako3", append([]string{"表示ログ"}, names...))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPrintLogBufferRepeat(t *testing.T) {
	r := runPrintLog(t, "100回\n　　「あ」と表示\nここまで\nZ=表示ログ")
	want := strings.TrimSuffix(strings.Repeat("あ\n", 100), "\n")
	if got := value.ToString(r.Vars["表示ログ"]); got != want {
		t.Errorf("表示ログ = %q, want %q", got, want)
	}
}

func TestPrintLogBufferReadMidway(t *testing.T) {
	r := runPrintLog(t, "「a」と表示\nA=表示ログ\n「b」と表示\nZ=表示ログ", "A")
	if got := value.ToString(r.Vars["A"]); got != "a" {
		t.Errorf("A = %q, want %q", got, "a")
	}
	if got := value.ToString(r.Vars["表示ログ"]); got != "a\nb" {
		t.Errorf("表示ログ = %q, want %q", got, "a\nb")
	}
}

func TestPrintLogBufferUserAssign(t *testing.T) {
	r := runPrintLog(t, "「a」と表示\n表示ログ=「X」\n「b」と表示\nZ=表示ログ")
	if got := value.ToString(r.Vars["表示ログ"]); got != "X\nb" {
		t.Errorf("表示ログ = %q, want %q", got, "X\nb")
	}
}

func TestPrintLogBufferClear(t *testing.T) {
	r := runPrintLog(t, "「a」と表示\n表示ログクリア\n「b」と表示\nZ=表示ログ")
	if got := value.ToString(r.Vars["表示ログ"]); got != "b" {
		t.Errorf("表示ログ = %q, want %q", got, "b")
	}
}

// 動的実行の子VMとバッファを共有しても、退避・復元が崩れない。
// 復元は退避分と実行分を区切りなしで連結するのが従来からの動作
// （issue564_test.go の「あ\nい\nあい」もこの前提）。
func TestPrintLogBufferDynamic(t *testing.T) {
	r := runPrintLog(t, "「あ」と表示\n「『い』と表示」をナデシコする。\n「う」と表示\nZ=表示ログ")
	if got := value.ToString(r.Vars["表示ログ"]); got != "あい\nう" {
		t.Errorf("表示ログ = %q, want %q", got, "あい\nう")
	}
}

func TestPrintLogBufferMany(t *testing.T) {
	r := runPrintLog(t, "20000回\n　　「あ」と表示\nここまで\nZ=表示ログ")
	got := value.ToString(r.Vars["表示ログ"])
	lines := strings.Split(got, "\n")
	if len(lines) != 20000 {
		t.Fatalf("行数 = %d, want 20000", len(lines))
	}
	if lines[0] != "あ" || lines[len(lines)-1] != "あ" {
		t.Errorf("先頭・末尾 = %q, %q", lines[0], lines[len(lines)-1])
	}
}
