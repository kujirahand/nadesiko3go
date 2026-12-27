package officelib

// Word(.docx)テンプレートへの差し込み命令。
// docxはZIPなので、標準ライブラリの archive/zip だけで処理する。

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

func (p *Plugin) wordCommands() map[string]stdlib.Command {
	return map[string]stdlib.Command{
		"ワード差込保存": { // @Wordテンプレート(.docx)Aの{{キー}}を辞書Bの値で置換して、ファイルCへ保存し、置換した件数を返す // @わーどさしこみほぞん
			Josi: [][]string{{"を"}, {"で"}, {"へ", "に"}}, Fn: wordMerge,
		},
	}
}

// wordXMLLimit は置換対象XML1パートの読み込み上限(メモリ枯渇の防止)。
const wordXMLLimit = 64 << 20

var (
	wordParaRe = regexp.MustCompile(`(?s)<w:p(?:\s[^>]*)?>.*?</w:p>`)
	// 自己終了タグ(<w:t ... />)を本文ありと誤認しないよう、属性の末尾が / のタグは除く
	wordTextRe        = regexp.MustCompile(`(?s)<w:t(\s*|\s[^>]*[^>/])>(.*?)</w:t>`)
	wordPlaceholderRe = regexp.MustCompile(`\{\{([^{}]+)\}\}`)
	xmlEntityRe       = regexp.MustCompile(`&(#[xX][0-9a-fA-F]+|#[0-9]+|lt|gt|quot|apos|amp);`)
	xmlEscaper        = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
)

// xmlUnescape は名前付きエンティティと数値文字参照(&#123; / &#x1F;)を復号する。
func xmlUnescape(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return xmlEntityRe.ReplaceAllStringFunc(s, func(m string) string {
		body := m[1 : len(m)-1]
		switch body {
		case "lt":
			return "<"
		case "gt":
			return ">"
		case "quot":
			return `"`
		case "apos":
			return "'"
		case "amp":
			return "&"
		}
		var n uint64
		var err error
		if body[1] == 'x' || body[1] == 'X' {
			n, err = strconv.ParseUint(body[2:], 16, 32)
		} else {
			n, err = strconv.ParseUint(body[1:], 10, 32)
		}
		if err != nil || !utf8.ValidRune(rune(n)) {
			return m
		}
		return string(rune(n))
	})
}

// stripXMLControl はXML 1.0で使えない制御文字(タブ・改行・復帰以外の0x20未満)を取り除く。
func stripXMLControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return -1
		}
		return r
	}, s)
}

// sameWordPath は2つのパスが同じファイルを指すか(文字列一致または絶対パス化して一致)を返す。
func sameWordPath(a, b string) bool {
	if a == b {
		return true
	}
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && aa == bb
}

// checkZipEntryName は絶対パス・..セグメント・バックスラッシュを含む危険なエントリ名を弾く。
func checkZipEntryName(name string) error {
	if strings.Contains(name, `\`) || strings.HasPrefix(name, "/") {
		return fmt.Errorf("不正なエントリ名『%s』が含まれています", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return fmt.Errorf("不正なエントリ名『%s』が含まれています", name)
		}
	}
	return nil
}

func wordMerge(_ stdlib.Context, args []value.Value) (value.Value, error) {
	tmpl := value.ToString(stdlib.Arg(args, 0))
	dict, ok := stdlib.Arg(args, 1).Dict()
	if !ok {
		return value.Undefined(), errors.New("ワード差込保存の差し込みデータは辞書で指定してください。")
	}
	dest := value.ToString(stdlib.Arg(args, 2))
	if strings.TrimSpace(dest) == "" {
		return value.Undefined(), errors.New("ワード差込保存の保存先が空です")
	}
	if sameWordPath(tmpl, dest) {
		return value.Undefined(), errors.New("ワード差込保存の保存先には入力と同じファイルを指定できません")
	}
	zr, err := zip.OpenReader(tmpl)
	if err != nil {
		return value.Undefined(), fmt.Errorf("Wordファイル『%s』を開けません: %w", tmpl, err)
	}
	defer zr.Close()

	hasDocument := false
	for _, f := range zr.File {
		if err := checkZipEntryName(f.Name); err != nil {
			return value.Undefined(), fmt.Errorf("ワード差込保存: Wordファイル『%s』に%w", tmpl, err)
		}
		if f.Name == "word/document.xml" {
			hasDocument = true
		}
	}
	if !hasDocument {
		return value.Undefined(), fmt.Errorf("ワード差込保存: 『%s』はWord文書(.docx)ではありません", tmpl)
	}

	// 保存先と同じフォルダの一時ファイルへ書き、成功したらrenameで置き換える
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".wordmerge-*.tmp")
	if err != nil {
		return value.Undefined(), fmt.Errorf("Wordファイル『%s』を保存できません: %w", dest, err)
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()

	zw := zip.NewWriter(tmp)
	total := 0
	for _, f := range zr.File {
		hdr := f.FileHeader
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			return value.Undefined(), fmt.Errorf("Wordファイル『%s』を保存できません: %w", dest, err)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return value.Undefined(), fmt.Errorf("Wordファイル『%s』を開けません: %w", tmpl, err)
		}
		if isWordTarget(f.Name) {
			data, err := io.ReadAll(io.LimitReader(rc, wordXMLLimit+1))
			rc.Close()
			if err != nil {
				return value.Undefined(), fmt.Errorf("Wordファイル『%s』を開けません: %w", tmpl, err)
			}
			if len(data) > wordXMLLimit {
				return value.Undefined(), fmt.Errorf("Wordファイル『%s』の『%s』が大きすぎます(上限64MiB)", tmpl, f.Name)
			}
			var n int
			data, n = mergeWordXML(data, dict)
			total += n
			if _, err := w.Write(data); err != nil {
				return value.Undefined(), fmt.Errorf("Wordファイル『%s』を保存できません: %w", dest, err)
			}
			continue
		}
		_, err = io.Copy(w, rc)
		rc.Close()
		if err != nil {
			return value.Undefined(), fmt.Errorf("Wordファイル『%s』を保存できません: %w", dest, err)
		}
	}
	if err := zw.Close(); err != nil {
		return value.Undefined(), fmt.Errorf("Wordファイル『%s』を保存できません: %w", dest, err)
	}
	if err := tmp.Close(); err != nil {
		return value.Undefined(), fmt.Errorf("Wordファイル『%s』を保存できません: %w", dest, err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return value.Undefined(), fmt.Errorf("Wordファイル『%s』を保存できません: %w", dest, err)
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return value.Undefined(), fmt.Errorf("Wordファイル『%s』を保存できません: %w", dest, err)
	}
	done = true
	return value.Number(float64(total)), nil
}

// isWordTarget は置換対象のパート(本文・ヘッダー・フッター)かどうかを返す。
func isWordTarget(name string) bool {
	if name == "word/document.xml" {
		return true
	}
	dir, base := path.Split(name)
	return dir == "word/" && strings.HasSuffix(base, ".xml") &&
		(strings.HasPrefix(base, "header") || strings.HasPrefix(base, "footer"))
}

// wordReplacement は連結文字列上の置換1件(範囲 [start,end) を repl に置き換える)。
type wordReplacement struct {
	start, end int
	repl       string
}

// mergeWordXML は段落単位で {{キー}} を置換し、置換したプレースホルダの件数を返す。
//
// Wordは1つの語を複数の run(<w:r>)に分割することがあるため、段落内の全 <w:t>
// を連結してから照合する。置換はプレースホルダの範囲だけに適用し、置換後の文字列は
// プレースホルダ開始を含む <w:t> に入れ、またがる後続の <w:t> からは該当部分だけを取り除く。
// プレースホルダの範囲外のテキストと、置換に関わらない run は変更しない。
func mergeWordXML(data []byte, dict *value.Dict) ([]byte, int) {
	count := 0
	out := wordParaRe.ReplaceAllFunc(data, func(para []byte) []byte {
		ms := wordTextRe.FindAllSubmatchIndex(para, -1)
		if len(ms) == 0 {
			return para
		}
		// 各 <w:t> の復号後テキストと、連結文字列上の担当範囲
		starts := make([]int, len(ms))
		ends := make([]int, len(ms))
		var text strings.Builder
		for i, m := range ms {
			starts[i] = text.Len()
			text.WriteString(xmlUnescape(string(para[m[4]:m[5]])))
			ends[i] = text.Len()
		}
		all := text.String()
		if !strings.Contains(all, "{{") {
			return para
		}
		var reps []wordReplacement
		for _, loc := range wordPlaceholderRe.FindAllStringSubmatchIndex(all, -1) {
			key := strings.TrimSpace(all[loc[2]:loc[3]])
			v, ok := dict.Get(key)
			if !ok {
				continue // 辞書に無いキーはそのまま残す
			}
			reps = append(reps, wordReplacement{loc[0], loc[1], stripXMLControl(value.ToString(v))})
		}
		if len(reps) == 0 {
			return para
		}
		count += len(reps)

		var sb strings.Builder
		last := 0
		for i, m := range ms {
			s, e := starts[i], ends[i]
			var b strings.Builder
			touched := false
			pos := s
			for _, r := range reps {
				if r.end <= s || r.start >= e {
					continue
				}
				touched = true
				if r.start > pos {
					b.WriteString(all[pos:r.start])
				}
				if r.start >= s {
					b.WriteString(r.repl)
				}
				if r.end < e {
					pos = r.end
				} else {
					pos = e
				}
			}
			if !touched {
				continue
			}
			if pos < e {
				b.WriteString(all[pos:e])
			}
			attrs := string(para[m[2]:m[3]])
			if !strings.Contains(attrs, "xml:space") {
				attrs += ` xml:space="preserve"`
			}
			sb.Write(para[last:m[0]])
			sb.WriteString("<w:t" + attrs + ">" + xmlEscaper.Replace(b.String()) + "</w:t>")
			last = m[1]
		}
		sb.Write(para[last:])
		return []byte(sb.String())
	})
	return out, count
}
