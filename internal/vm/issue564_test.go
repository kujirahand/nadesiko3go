package vm_test

import (
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/vm"
)

// issue564Run はプログラムを実行し、出力（末尾の空白除去）とエラーを返す。
func issue564Run(code string) (string, error) {
	var out strings.Builder
	h := vm.NewCUIHost(&out, strings.NewReader(""), nil)
	err := vm.RunProgram(code, "issue564.nako3", h)
	return strings.TrimRight(out.String(), " \t\r\n"), err
}

// 『ナデシコ』『ナデシコ続』『__DEBUG』『__DEBUG_BP_WAIT』 (#564)
func TestIssue564Dynamic(t *testing.T) {
	tests := []struct{ name, code, want string }{
		{"基本", "「1+2を表示する。」をナデシコする。", "3"},
		{"外側変数を読める", "Aは3\n「1+Aを表示する。」をナデシコする。", "4"},
		{"それの引き継ぎ", "1と2を足す\n「それを表示」をナデシコする", "3"},
		{"戻り値は表示ログ", "Xは「『abc』と表示」をナデシコする。\nXを表示する。", "abc\nabc"},
		{"ナデシコは代入が漏れない", "Bは2\n「BはB+3。Bを表示する。」をナデシコする。\nBを表示する。", "5\n2"},
		{"ナデシコ続は代入が反映される", "Bは2\n「BはB+3。Bを表示する。」をナデシコ続ける。\nBを表示する。", "5\n5"},
		{"ナデシコ続で作った変数が見える", "「Cは10」をナデシコ続ける。\n「Cを表示する」をナデシコ続ける。", "10"},
		{"ナデシコは続で作った変数も書き換えない", "「Cは10」をナデシコ続ける。\n「Cは20」をナデシコする。\n「Cを表示」をナデシコ続ける。", "10"},
		{"入れ子", "『「42を表示する」をナデシコする』をナデシコする。", "42"},
		{"表示ログは退避分と実行分が繋がる", "「あ」と表示\n「『い』と表示」をナデシコする。\n表示ログを表示する。", "あ\nい\nあい"},
		{"__DEBUG", "__DEBUG\n「OK」と表示", "OK"},
		{"ブレイクポイントなしのBP_WAIT", "3で__DEBUG_BP_WAIT。\n「OK」と表示", "OK"},
		{"BP_WAITはタイマーで立つ待機フラグで解除される", "__DEBUGブレイクポイント一覧=[3]\n0.5秒後には\n　　__DEBUG待機フラグ=1\nここまで\n3で__DEBUG_BP_WAIT\n1秒待つ\n__DEBUG待機フラグを表示\n「通過」と表示", "0\n通過"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := issue564Run(tt.code)
			if err != nil {
				t.Fatalf("%q: %v", tt.code, err)
			}
			if got != tt.want {
				t.Errorf("%q = %q, want %q", tt.code, got, tt.want)
			}
		})
	}
}

func TestIssue564ErrorPropagates(t *testing.T) {
	_, err := issue564Run("「『テストエラー』のエラー発生」をナデシコする。")
	if err == nil {
		t.Fatal("エラーが伝播しませんでした")
	}
	if !strings.Contains(err.Error(), "テストエラー") {
		t.Errorf("エラー文言に「テストエラー」がありません: %v", err)
	}
}
