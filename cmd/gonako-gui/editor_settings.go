package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/kujirahand/nadesiko3go/internal/deskutil"
	"github.com/kujirahand/nadesiko3go/internal/guilib"
)

const (
	editorSettingsDirName  = "gonako-gui"
	editorSettingsFileName = "settings.json"
)

// EditorSettings はエディタの利用者設定である。
type EditorSettings struct {
	Theme string `json:"theme"`
	// DefaultFolder はファイルを開く・保存するときの既定のフォルダ。
	// 空のときはドキュメントフォルダを使う。
	DefaultFolder string `json:"defaultFolder"`
}

func defaultEditorSettings() EditorSettings {
	return EditorSettings{Theme: guilib.ThemeAuto}
}

// editorSettingsPath は、分かりやすさを優先してどのOSでも
// ~/.config/gonako-gui/settings.json を使う。XDG_CONFIG_HOMEがあればそちらを使う。
func editorSettingsPath() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("ホームフォルダが分かりません: %w", err)
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, editorSettingsDirName, editorSettingsFileName), nil
}

// loadEditorSettings は設定ファイルを読む。ファイルがなければ既定値を返す。
// 不正な値は既定値に置き換え、エディタの起動を妨げない。
func loadEditorSettings() (EditorSettings, error) {
	settings := defaultEditorSettings()
	path, err := editorSettingsPath()
	if err != nil {
		return settings, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return settings, fmt.Errorf("%sを読めません: %w", path, err)
	}
	var loaded EditorSettings
	if err := json.Unmarshal(data, &loaded); err != nil {
		return settings, fmt.Errorf("%sをJSONとして読めません: %w", path, err)
	}
	if theme, err := guilib.NormalizeWindowTheme(loaded.Theme); err == nil {
		settings.Theme = theme
	}
	// 相対パスは基準が不定なので採用せず、既定のフォルダに倒す。
	if filepath.IsAbs(loaded.DefaultFolder) {
		settings.DefaultFolder = filepath.Clean(loaded.DefaultFolder)
	}
	return settings, nil
}

// saveEditorTheme はテーマだけを書き換える。ほかの項目は残す。
func saveEditorTheme(theme string) error {
	return saveEditorSetting("theme", theme)
}

// saveEditorDefaultFolder はデフォルトフォルダだけを書き換える。ほかの項目は残す。
// 空文字列は「未設定（ドキュメントフォルダ）に戻す」を表す。
func saveEditorDefaultFolder(folder string) error {
	return saveEditorSetting("defaultFolder", folder)
}

// getDefaultFolder はエディタのデフォルトフォルダを返す。
// 設定した実在のフォルダ、ドキュメントフォルダ、デスクトップの順に採用する。
func getDefaultFolder() string {
	if settings, err := loadEditorSettings(); err == nil && settings.DefaultFolder != "" {
		if fi, err := os.Stat(settings.DefaultFolder); err == nil && fi.IsDir() {
			return settings.DefaultFolder
		}
	}
	if docs := deskutil.DocumentsDir(); docs != "" {
		if fi, err := os.Stat(docs); err == nil && fi.IsDir() {
			return docs
		}
	}
	return getDesktopDir()
}

// saveEditorSetting は文字列の設定項目を1つだけ書き換える。ほかの項目は残す。
func saveEditorSetting(key, value string) error {
	path, err := editorSettingsPath()
	if err != nil {
		return err
	}
	// ほかの項目は値を解釈せずそのまま残す（大きな整数の丸めなどを防ぐ）。
	// 既存ファイルを読めないときは、上書きして設定を失わないようエラーにする。
	raw := map[string]json.RawMessage{}
	if existing, readErr := os.ReadFile(path); readErr == nil {
		if err := json.Unmarshal(existing, &raw); err != nil {
			return fmt.Errorf("%sをJSONとして読めません: %w", path, err)
		}
		if raw == nil {
			raw = map[string]json.RawMessage{}
		}
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return fmt.Errorf("%sを読めません: %w", path, readErr)
	}
	valueData, err := json.Marshal(value)
	if err != nil {
		return err
	}
	raw[key] = valueData
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("設定フォルダを作れません: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("%sへ書き込めません: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("%sへ書き込めません: %w", path, err)
	}
	return nil
}
