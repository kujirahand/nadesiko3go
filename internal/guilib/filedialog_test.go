package guilib

import (
	"reflect"
	"testing"
)

func TestNormalizeExtension(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{".txt", ".txt"},
		{"txt", ".txt"},
		{"*.nako3", ".nako3"},
		{"*.*", ""},
		{"../txt", ""},
	}
	for _, test := range tests {
		if got := normalizeExtension(test.input); got != test.want {
			t.Errorf("normalizeExtension(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestNormalizeExtensions(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{"", nil},
		{".txt", []string{".txt"}},
		{"*.jpg;*.png", []string{".jpg", ".png"}},
		{".jpg;.png", []string{".jpg", ".png"}},
		{"jpg;png", []string{".jpg", ".png"}},
		{" *.jpg ; ;*.png; ", []string{".jpg", ".png"}},
		{"jpg;../x;*.*;png", []string{".jpg", ".png"}},
		{"jpg;.jpg;*.jpg", []string{".jpg"}},
		{"jpg;JPG;png", []string{".jpg", ".png"}},
		{"JPG;jpg;png", []string{".JPG", ".png"}},
		{"*.*", nil},
	}
	for _, test := range tests {
		got := normalizeExtensions(test.input)
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("normalizeExtensions(%q) = %q, want %q", test.input, got, test.want)
		}
	}
	// 保存用の単一拡張子は先頭の有効な要素になる
	if got := normalizeExtension("*.jpg;*.png"); got != ".jpg" {
		t.Errorf("normalizeExtension(複数) = %q, want .jpg", got)
	}
}

func TestDialogFilters(t *testing.T) {
	exts := []string{".jpg", ".png"}
	if got, want := zenityFileFilter(exts), "--file-filter=対象ファイル | *.jpg *.png"; got != want {
		t.Errorf("zenityFileFilter = %q, want %q", got, want)
	}
	if got := zenityFileFilter(nil); got != "" {
		t.Errorf("zenityFileFilter(nil) = %q, want empty", got)
	}
	if got, want := kdialogFileFilter(exts), "*.jpg *.png|対象ファイル (*.jpg *.png)\n*|すべてのファイル (*)"; got != want {
		t.Errorf("kdialogFileFilter = %q, want %q", got, want)
	}
	if got, want := kdialogFileFilter(nil), "*|すべてのファイル (*)"; got != want {
		t.Errorf("kdialogFileFilter(nil) = %q, want %q", got, want)
	}
}

func TestAddDefaultExtension(t *testing.T) {
	tests := []struct {
		path      string
		extension string
		want      string
	}{
		{"", ".txt", ""},
		{"program", ".txt", "program.txt"},
		{"program.nako", ".txt", "program.nako"},
		{"program.php", ".nako3", "program.php"},
		{"program.nako3", ".nako3", "program.nako3"},
		{"program.php", "", "program.php"},
		{"program", "", "program.nako3"},
	}
	for _, test := range tests {
		if got := addDefaultExtension(test.path, test.extension); got != test.want {
			t.Errorf("addDefaultExtension(%q, %q) = %q, want %q", test.path, test.extension, got, test.want)
		}
	}
}
