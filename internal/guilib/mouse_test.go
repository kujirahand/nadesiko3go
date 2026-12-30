package guilib

import (
	"encoding/json"
	"strings"
	"testing"
)

// Issue #657: マウスイベント。本家wnako3の書き方でlisten操作が出ること。
func TestMouseEventsEmitListen(t *testing.T) {
	cases := []struct {
		phrase string
		event  string
	}{
		{"マウス押した時", "mousedown"},
		{"マウス離した時", "mouseup"},
		{"マウス移動した時", "mousemove"},
		{"マウス入った時", "mouseenter"},
		{"マウス出た時", "mouseleave"},
		{"マウスホイール時", "wheel"},
		{"ダブルクリックした時", "dblclick"},
		{"右クリックした時", "contextmenu"},
		{"マウス押時", "mousedown"},
		{"マウス離時", "mouseup"},
		{"マウス移動時", "mousemove"},
		{"マウス入時", "mouseenter"},
		{"マウス出時", "mouseleave"},
		{"ダブルクリック時", "dblclick"},
		{"右クリック時", "contextmenu"},
	}
	for _, c := range cases {
		t.Run(c.phrase, func(t *testing.T) {
			screen, _ := runGUIProgram(t, "絵=[320,200]のキャンバス作成\n絵を"+c.phrase+"には\n　「x」を表示\nここまで")
			found := false
			for _, op := range screen.DrainOperations() {
				if op.Type == "listen" && op.Event == c.event {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s の listen 操作(%s)がありません", c.phrase, c.event)
			}
		})
	}
}

// mousedown で座標とボタンがシステム変数に届く。
func TestMouseDownDeliversPosition(t *testing.T) {
	screen, out := runGUIProgram(t, `絵=[320,200]のキャンバス作成
絵をマウス押した時には
　マウスXを表示
　マウスYを表示
　押したボタンを表示
ここまで`)
	screen.DrainOperations()
	if err := screen.DispatchEvent(1, "mousedown", EventPayload{MouseX: 12, MouseY: 34, MouseButton: intPtr(2)}); err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(out.String())
	want := []string{"12", "34", "右"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("出力 = %v, want %v", got, want)
	}
}

// wheel で『マウスホイール値』が届く。
func TestMouseWheelDeliversDelta(t *testing.T) {
	screen, out := runGUIProgram(t, `絵=[320,200]のキャンバス作成
絵をマウスホイール時には
　マウスホイール値を表示
ここまで`)
	screen.DrainOperations()
	if err := screen.DispatchEvent(1, "wheel", EventPayload{WheelDelta: -100}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "-100" {
		t.Fatalf("マウスホイール値 = %q, want -100", got)
	}
}

// click でも座標が届く (Issue #657の発端)。
func TestClickDeliversPosition(t *testing.T) {
	screen, out := runGUIProgram(t, `絵=[320,200]のキャンバス作成
絵をクリックした時には
　マウスX&","&マウスY&","&押したボタンを表示
ここまで`)
	screen.DrainOperations()
	if err := screen.DispatchEvent(1, "click", EventPayload{MouseX: 5, MouseY: 6, MouseButton: intPtr(0)}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "5,6,左" {
		t.Fatalf("出力 = %q, want 5,6,左", got)
	}
}

func intPtr(n int) *int { return &n }

// mousemove はボタン操作ではないので『押したボタン』を設定しない。
// 同じ画面で mousedown(右) の後に mousemove が来ても、mousemove 側のハンドラは
// ボタン情報を上書きしない (mousedown 前なら空のまま)。
func TestMouseMoveDoesNotSetButton(t *testing.T) {
	screen, out := runGUIProgram(t, `絵=[320,200]のキャンバス作成
絵をマウス移動した時には
　「[」&押したボタン&「]」を表示
ここまで
絵をマウス押した時には
　「[」&押したボタン&「]」を表示
ここまで`)
	screen.DrainOperations()
	if err := screen.DispatchEvent(1, "mousemove", EventPayload{MouseX: 1, MouseY: 2}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "[]" {
		t.Fatalf("mousemove の押したボタン = %q, want []", got)
	}
	out.Reset()
	if err := screen.DispatchEvent(1, "mousedown", EventPayload{MouseButton: intPtr(2)}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "[右]" {
		t.Fatalf("mousedown の押したボタン = %q, want [右]", got)
	}
}

func TestMouseButtonName(t *testing.T) {
	for button, want := range map[int]string{0: "左", 1: "中央", 2: "右", 3: ""} {
		if got := mouseButtonName(button); got != want {
			t.Errorf("mouseButtonName(%d) = %q, want %q", button, got, want)
		}
	}
}

// JS側からは {"mouseX":12,...} の形で届く。EventPayload へ読み込めること。
func TestMousePayloadJSON(t *testing.T) {
	var payload EventPayload
	if err := json.Unmarshal([]byte(`{"mouseX":12,"mouseY":34,"mouseButton":2,"wheelDelta":-3}`), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.MouseX != 12 || payload.MouseY != 34 || payload.MouseButton == nil || *payload.MouseButton != 2 || payload.WheelDelta != -3 {
		t.Fatalf("payload = %#v", payload)
	}
}
