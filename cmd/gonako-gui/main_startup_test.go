package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kujirahand/nadesiko3go/internal/guilib"
)

func TestClassifyPositionalArgURL(t *testing.T) {
	for _, arg := range []string{"http://example.com/", "https://example.com/"} {
		got, err := classifyPositionalArg([]string{arg}, "", "")
		if err != nil {
			t.Fatalf("%s: エラーになりました: %v", arg, err)
		}
		if got.targetURL != arg || got.targetDir != "" || got.initialFile != "" || got.startPage != "index.html" {
			t.Fatalf("%s: 振り分けが違います: %#v", arg, got)
		}
	}
}

func TestClassifyPositionalArgDir(t *testing.T) {
	dir := t.TempDir()
	got, err := classifyPositionalArg([]string{dir}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.targetDir != dir || got.targetURL != "" || got.initialFile != "" || got.startPage != "index.html" {
		t.Fatalf("フォルダの振り分けが違います: %#v", got)
	}
}

func TestClassifyPositionalArgHTML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "page.HTML")
	if err := os.WriteFile(path, []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := classifyPositionalArg([]string{path}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.targetDir != dir || got.startPage != "page.HTML" || got.initialFile != "" || got.targetURL != "" {
		t.Fatalf("HTMLファイルの振り分けが違います: %#v", got)
	}
}

func TestClassifyPositionalArgNako3(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.nako3")
	if err := os.WriteFile(path, []byte("「こんにちは」を表示。"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := classifyPositionalArg([]string{path}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.initialFile != path || got.targetDir != "" || got.targetURL != "" || got.startPage != "index.html" {
		t.Fatalf(".nako3ファイルの振り分けが違います: %#v", got)
	}
}

func TestClassifyPositionalArgMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nothing.nako3")
	_, err := classifyPositionalArg([]string{path}, "", "")
	if err == nil {
		t.Fatal("存在しないパスでエラーになりません")
	}
	want := "指定されたパス『" + path + "』が見つかりません: "
	if !strings.HasPrefix(err.Error(), want) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("エラーの文言が違います: %v", err)
	}
}

func TestClassifyPositionalArgIgnoredWithFlags(t *testing.T) {
	// -dir / -url があるときは位置引数を見ない（存在しないパスでもエラーにしない）。
	missing := filepath.Join(t.TempDir(), "nothing")
	got, err := classifyPositionalArg([]string{missing}, "web", "")
	if err != nil || got.targetDir != "web" || got.targetURL != "" {
		t.Fatalf("-dir指定時の結果が違います: %#v err=%v", got, err)
	}
	got, err = classifyPositionalArg([]string{missing}, "", "https://example.com/")
	if err != nil || got.targetURL != "https://example.com/" || got.targetDir != "" {
		t.Fatalf("-url指定時の結果が違います: %#v err=%v", got, err)
	}
	got, err = classifyPositionalArg(nil, "", "")
	if err != nil || got != (startupTarget{startPage: "index.html"}) {
		t.Fatalf("引数なしの結果が違います: %#v err=%v", got, err)
	}
}

func TestReadIndexJSON(t *testing.T) {
	dir := t.TempDir()
	data, found, err := readIndexJSON(dir)
	if err != nil || found || data != nil {
		t.Fatalf("index.jsonがない場合の結果が違います: data=%q found=%v err=%v", data, found, err)
	}
	content := `{"タイトル":"見本"}`
	if err := os.WriteFile(filepath.Join(dir, windowConfigFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	data, found, err = readIndexJSON(dir)
	if err != nil || !found || string(data) != content {
		t.Fatalf("index.jsonを読めません: data=%q found=%v err=%v", data, found, err)
	}
}

func TestResolveWindowSettingsDefault(t *testing.T) {
	got, data, err := resolveWindowSettings("", false, "既定", 1080, 720, "", map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if data != nil {
		t.Fatalf("index.jsonの中身は nil のはずです: %q", data)
	}
	if want := defaultWindowSettings("既定", 1080, 720); got != want {
		t.Fatalf("既定値が違います: got=%#v want=%#v", got, want)
	}
}

func TestResolveWindowSettingsEditorTheme(t *testing.T) {
	// エディタモードではエディタ設定のテーマを使う。
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, editorSettingsDirName, editorSettingsFileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _, err := resolveWindowSettings("", true, "既定", 1080, 720, "", map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != guilib.ThemeDark {
		t.Fatalf("エディタ設定のテーマが反映されていません: %#v", got)
	}
}

func TestResolveWindowSettingsMergeIndexJSON(t *testing.T) {
	dir := t.TempDir()
	content := `{"サイズ":[640,480],"タイトル":"見本","テーマ":"ライト"}`
	if err := os.WriteFile(filepath.Join(dir, windowConfigFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, data, err := resolveWindowSettings(dir, false, "既定", 1080, 720, "", map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Fatalf("index.jsonの中身が返りません: %q", data)
	}
	if got.Title != "見本" || got.Width != 640 || got.Height != 480 || got.Theme != guilib.ThemeLight {
		t.Fatalf("index.jsonが合成されていません: %#v", got)
	}
}

func TestResolveWindowSettingsExplicitFlagsWin(t *testing.T) {
	dir := t.TempDir()
	content := `{"サイズ":[640,480],"タイトル":"見本","テーマ":"ライト"}`
	if err := os.WriteFile(filepath.Join(dir, windowConfigFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	explicit := map[string]bool{"title": true, "width": true, "theme": true}
	got, _, err := resolveWindowSettings(dir, false, "指定", 800, 720, "dark", explicit)
	if err != nil {
		t.Fatal(err)
	}
	// 高さは明示していないので index.json の値が残る。
	if got.Title != "指定" || got.Width != 800 || got.Height != 480 || got.Theme != guilib.ThemeDark {
		t.Fatalf("明示したオプションが優先されていません: %#v", got)
	}
}

func TestResolveWindowSettingsInvalidIndexJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, windowConfigFile), []byte(`{"サイズ":`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, data, err := resolveWindowSettings(dir, false, "既定", 1080, 720, "", map[string]bool{})
	if err == nil {
		t.Fatal("不正なindex.jsonでエラーになりません")
	}
	if !strings.Contains(err.Error(), "index.json") {
		t.Fatalf("エラーの文言が違います: %v", err)
	}
	if data != nil {
		t.Fatalf("エラー時の中身は nil のはずです: %q", data)
	}
}

func TestResolveWindowSettingsNoIndexJSON(t *testing.T) {
	dir := t.TempDir()
	got, data, err := resolveWindowSettings(dir, false, "既定", 1080, 720, "", map[string]bool{})
	if err != nil {
		t.Fatalf("index.jsonの無いフォルダでエラーになりました: %v", err)
	}
	if data != nil {
		t.Fatalf("index.jsonの中身は nil のはずです: %q", data)
	}
	if want := defaultWindowSettings("既定", 1080, 720); got != want {
		t.Fatalf("既定値が違います: got=%#v want=%#v", got, want)
	}
}

func TestResolveWindowSettingsInvalidTheme(t *testing.T) {
	_, _, err := resolveWindowSettings("", false, "既定", 1080, 720, "purple", map[string]bool{"theme": true})
	if err == nil {
		t.Fatal("不正なテーマでエラーになりません")
	}
	if want := "テーマ『purple』は指定できません"; !strings.Contains(err.Error(), want) {
		t.Fatalf("エラーの文言が違います: %v", err)
	}
}
