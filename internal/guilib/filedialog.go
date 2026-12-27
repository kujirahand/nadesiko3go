package guilib

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

type fileDialogs struct {
	open   func(defaultDir string, extensions []string) (string, error)
	save   func(defaultDir, defaultName, extension string) (string, error)
	folder func(defaultDir string) (string, error)
}

func nativeFileDialogs() fileDialogs {
	return fileDialogs{
		open:   openFileDialogPlatform,
		save:   saveFileDialogPlatform,
		folder: folderDialogPlatform,
	}
}

// OpenFileDialog shows the operating system's native open dialog.
// extension は「*.jpg;*.png」のように「;」区切りで複数指定できる。
func OpenFileDialog(defaultDir, extension string) (string, error) {
	return openFileDialogPlatform(normalizeDefaultDir(defaultDir), normalizeExtensions(extension))
}

// SaveFileDialog shows the operating system's native save dialog.
func SaveFileDialog(defaultDir, defaultName, extension string) (string, error) {
	// 保存先の拡張子は単一が自然なので、複数指定されたら先頭の有効な拡張子を使う
	extension = normalizeExtension(extension)
	if defaultName == "" {
		defaultName = defaultFileName(extension)
	}
	path, err := saveFileDialogPlatform(normalizeDefaultDir(defaultDir), defaultName, extension)
	if err != nil {
		return "", err
	}
	return addDefaultExtension(path, extension), nil
}

// FolderDialog shows the operating system's native folder selection dialog.
func FolderDialog(defaultDir string) (string, error) {
	return folderDialogPlatform(normalizeDefaultDir(defaultDir))
}

func normalizeDefaultDir(path string) string {
	if path == "" {
		if home, err := os.UserHomeDir(); err == nil {
			path = home
		}
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// normalizeExtensions は「*.jpg;*.png」「.jpg;.png」「jpg;png」のような
// 「;」区切りの複数拡張子を、先頭ドット付きの拡張子のスライスにする。
// 無効な要素は除外し、重複（大小文字違いを含む）は先に現れた表記で1つにまとめる。有効な要素が無ければ nil を返す。
func normalizeExtensions(extension string) []string {
	var list []string
	seen := map[string]bool{}
	for _, part := range strings.Split(extension, ";") {
		ext := normalizeSingleExtension(part)
		key := strings.ToLower(ext)
		if ext == "" || seen[key] {
			continue
		}
		seen[key] = true
		list = append(list, ext)
	}
	return list
}

// normalizeExtension は保存ダイアログなど単一の拡張子が必要な用途向け。
// 「;」区切りで複数指定された場合は、先頭の有効な拡張子を返す。
func normalizeExtension(extension string) string {
	if list := normalizeExtensions(extension); len(list) > 0 {
		return list[0]
	}
	return ""
}

// normalizeSingleExtension は「;」を含まない1つの拡張子を正規化する。
func normalizeSingleExtension(extension string) string {
	extension = strings.TrimSpace(extension)
	if extension == "" || extension == "." || extension == "*" || extension == "*.*" {
		return ""
	}
	if strings.HasPrefix(extension, "*.") {
		extension = extension[1:]
	} else if !strings.HasPrefix(extension, ".") {
		extension = "." + extension
	}
	if strings.ContainsAny(extension, `/\\*?;`) || len(extension) == 1 {
		return ""
	}
	return extension
}

// globPatterns は拡張子のスライスを「*.jpg」「*.png」のパターンへ変換する。
func globPatterns(extensions []string) []string {
	patterns := make([]string, len(extensions))
	for i, ext := range extensions {
		patterns[i] = "*" + ext
	}
	return patterns
}

// zenityFileFilter は zenity の --file-filter 引数を返す（スペース区切り）。
// 拡張子が無ければ空文字列。
func zenityFileFilter(extensions []string) string {
	if len(extensions) == 0 {
		return ""
	}
	return "--file-filter=対象ファイル | " + strings.Join(globPatterns(extensions), " ")
}

// kdialogFileFilter は kdialog のフィルター文字列を返す。
// 拡張子が無ければ「すべてのファイル」のみ。
func kdialogFileFilter(extensions []string) string {
	filter := "*|すべてのファイル (*)"
	if len(extensions) == 0 {
		return filter
	}
	patterns := strings.Join(globPatterns(extensions), " ")
	return patterns + "|対象ファイル (" + patterns + ")\n" + filter
}

func defaultFileName(extension string) string {
	if extension == "" {
		extension = ".nako3"
	}
	return "新規ファイル" + extension
}

func addDefaultExtension(path, extension string) string {
	if path == "" || filepath.Ext(path) != "" {
		return path
	}
	if extension == "" {
		extension = ".nako3"
	}
	return path + extension
}

func contextBaseDir(ctx stdlib.Context) string {
	if v := ctx.SysVar("母艦パス"); v.Kind() == value.KindString {
		if path := value.ToString(v); path != "" {
			return path
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return ""
}
