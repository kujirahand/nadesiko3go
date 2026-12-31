package wasmrt

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/errs"
)

func TestRunPrintsAndNotifies(t *testing.T) {
	var lines []string
	h := &Host{OnPrint: func(s string) { lines = append(lines, s) }}
	err := Run("「こんにちは」を表示。\n1+2*3を表示。\n「a,b」をCSV取得してJSONエンコードして表示。\n", "", h)
	if err != nil {
		t.Fatalf("実行に失敗しました: %v", err)
	}
	want := "こんにちは\n7\n[[\"a\",\"b\"]]\n"
	if got := h.Output(); got != want {
		t.Fatalf("出力が違います: got %q, want %q", got, want)
	}
	if len(lines) != 3 || lines[1] != "7" {
		t.Fatalf("OnPrintの通知が違います: %q", lines)
	}
}

func TestRunReportsNakoError(t *testing.T) {
	h := &Host{}
	err := Run("「あ」を表示。\n存在しない命令。\n", "test.nako3", h)
	var ne *errs.NakoError
	if !errors.As(err, &ne) {
		t.Fatalf("NakoErrorが返りませんでした: %v", err)
	}
	if ne.File != "test.nako3" {
		t.Fatalf("ファイル名が違います: %q", ne.File)
	}
}

func TestNodeLibIsNotAvailable(t *testing.T) {
	// コア機能だけに絞っているので、ファイル操作の命令は使えない
	if _, ok := Registry().Lookup("ファイル名一覧取得"); ok {
		t.Fatal("nodelibの命令が含まれています")
	}
}

// #666: ダイアログを出せない『言う』は、『表示』と同じく OnPrint に1行で届くこと。
// 『表示ログ』には残さない (#224)。
func TestSayFallbackNotifiesOnPrint(t *testing.T) {
	dialogs := map[string]func(kind, message string) (string, bool, bool, error){
		"Dialogなし": nil,
		"未対応を返す":   func(string, string) (string, bool, bool, error) { return "", false, false, nil },
	}
	for name, dialog := range dialogs {
		t.Run(name, func(t *testing.T) {
			var printed, written []string
			h := &Host{
				Dialog:  dialog,
				OnPrint: func(s string) { printed = append(printed, s) },
				OnWrite: func(s string) { written = append(written, s) },
			}
			if err := Run("「やあ」と言う。\n「[{表示ログ}]」を表示。", "", h); err != nil {
				t.Fatal(err)
			}
			if len(printed) != 2 || printed[0] != "やあ" || printed[1] != "[]" {
				t.Errorf("OnPrintの内容が違います: %q", printed)
			}
			if len(written) != 0 {
				t.Errorf("OnWriteに届いています: %q", written)
			}
			if h.Output() != "やあ\n[]\n" {
				t.Errorf("出力が違います: %q", h.Output())
			}
		})
	}
}

// PR #670 レビュー: OnPrint の処理時間をダイアログの応答待ちとみなして、
// プログラムの時計を進めないこと。『表示』と同じ扱いにする。
func TestSayFallbackDoesNotAdvanceClock(t *testing.T) {
	const wait = 100 * time.Millisecond
	for _, line := range []string{"「対象」を表示。", "「対象」と言う。"} {
		t.Run(line, func(t *testing.T) {
			var printed []string
			h := &Host{
				Dialog: func(string, string) (string, bool, bool, error) { return "", false, false, nil },
				OnPrint: func(s string) {
					printed = append(printed, s)
					if s == "対象" {
						time.Sleep(wait)
					}
				},
			}
			code := "開始=システム時間ミリ秒。\n" + line + "\n(システム時間ミリ秒-開始)を表示。"
			if err := Run(code, "", h); err != nil {
				t.Fatal(err)
			}
			if len(printed) != 2 || printed[0] != "対象" {
				t.Fatalf("OnPrintの内容が違います: %q", printed)
			}
			ms, err := strconv.ParseFloat(printed[1], 64)
			if err != nil {
				t.Fatal(err)
			}
			if ms >= float64(wait.Milliseconds()) {
				t.Errorf("OnPrintの処理時間だけ時計が進みました: %vms", ms)
			}
		})
	}
}

func TestSayUsesDialogOrFallsBack(t *testing.T) {
	h := &Host{}
	if err := Run("「やあ」と言う。", "", h); err != nil {
		t.Fatal(err)
	}
	if h.Output() != "やあ\n" {
		t.Fatalf("ダイアログ未対応なら表示に切り替わるはずです: %q", h.Output())
	}

	var got string
	h = &Host{Dialog: func(kind, message string) (string, bool, bool, error) {
		got = kind + ":" + message
		return "", true, true, nil
	}}
	if err := Run("「やあ」と言う。", "", h); err != nil {
		t.Fatal(err)
	}
	if got != "alert:やあ" || h.Output() != "" {
		t.Fatalf("ダイアログに渡りませんでした: %q / %q", got, h.Output())
	}
}
