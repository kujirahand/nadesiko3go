package pdflib

// 既存PDFファイルを操作する命令（結合・分割・テキスト抽出・文字の差し込み）。
// 新規作成系の命令と違い、ドキュメントハンドルは使わずファイルパスで直接操作する。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func (p *Plugin) opCommands() map[string]stdlib.Command {
	return map[string]stdlib.Command{
		"PDF結合": { // @PDFファイルの配列Aを結合して、ファイルBへ保存する // @PDFけつごう
			Josi: [][]string{{"を"}, {"へ", "に"}}, ReturnNone: true, Fn: mergePDF,
		},
		"PDF分割": { // @PDFファイルAからページ範囲B(例:'1-3')を切り出して、ファイルCへ保存する // @PDFぶんかつ
			Josi: [][]string{{"を"}, {"で"}, {"へ", "に"}}, Fn: splitPDF, ReturnNone: true,
		},
		"PDFテキスト抽出": { // @PDFファイルAに含まれるテキストを抽出して返す（文字コードの変換表(ToUnicode)を持たないフォントの日本語などは、正確に復元できない場合があります） // @PDFてきすとちゅうしゅつ
			Josi: [][]string{{"を"}}, Fn: extractPDFText,
		},
		"PDF差込": { // @辞書Aの指定(ファイル・保存先・文字列・フォント・ページ・位置・サイズ)でPDFへ文字を重ねて保存する // @PDFさしこみ
			Josi: [][]string{{"を"}}, ReturnNone: true, Fn: stampPDF,
		},
	}
}

// pdfConf は pdfcpu の設定を返す。壊れ気味のPDFも扱えるよう Relaxed にする。
func pdfConf() *model.Configuration {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	return conf
}

func checkPDFExists(cmd, path string) error {
	st, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%sで指定されたPDF『%s』が見つかりません", cmd, path)
		}
		return fmt.Errorf("%sで指定されたPDF『%s』を確認できません: %w", cmd, path, err)
	}
	if st.IsDir() {
		return fmt.Errorf("%sでPDFファイルではなくフォルダが指定されています: 『%s』", cmd, path)
	}
	return nil
}

// sameFilePath は2つのパスが同じファイルを指すか(文字列一致または絶対パス化して一致)を返す。
func sameFilePath(a, b string) bool {
	if a == b {
		return true
	}
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && aa == bb
}

// checkPDFDest は保存先が空でなく、入力のどれとも同じでないことを確認する。
// pdfcpuは出力パスが空だと入力をインプレース更新するため、必ず事前に弾く。
func checkPDFDest(cmd, out string, inputs ...string) error {
	if strings.TrimSpace(out) == "" {
		return fmt.Errorf("%sの保存先が空です", cmd)
	}
	for _, in := range inputs {
		if sameFilePath(in, out) {
			return fmt.Errorf("%sの保存先には入力と同じファイルを指定できません", cmd)
		}
	}
	return nil
}

var pdfPageRangeRe = regexp.MustCompile(`^(\d+)(?:-(\d+))?$`)

// parsePDFPageRanges は "1,3-5" 形式のページ範囲を検証し、pdfcpuの選択式の配列にする。
func parsePDFPageRanges(spec string, pageCount int) ([]string, error) {
	if strings.TrimSpace(spec) == "" {
		return nil, errors.New("PDF分割のページ範囲が空です。'1-3' のように指定してください")
	}
	var pages []string
	for _, s := range strings.Split(spec, ",") {
		s = strings.TrimSpace(s)
		m := pdfPageRangeRe.FindStringSubmatch(s)
		if m == nil {
			return nil, fmt.Errorf("PDF分割のページ範囲『%s』が不正です。'1-3' のように指定してください", s)
		}
		start, err := strconv.Atoi(m[1])
		if err != nil || start < 1 {
			return nil, fmt.Errorf("PDF分割のページ範囲『%s』の開始ページは1以上で指定してください", s)
		}
		end := start
		if m[2] != "" {
			if end, err = strconv.Atoi(m[2]); err != nil || end < start {
				return nil, fmt.Errorf("PDF分割のページ範囲『%s』は開始ページ以上の終了ページを指定してください", s)
			}
		}
		if end > pageCount {
			return nil, fmt.Errorf("PDF分割のページ範囲『%s』が総ページ数(%d)を超えています", s, pageCount)
		}
		pages = append(pages, s)
	}
	return pages, nil
}

func mergePDF(_ stdlib.Context, args []value.Value) (value.Value, error) {
	arr, ok := stdlib.Arg(args, 0).Array()
	if !ok || arr.Len() < 2 {
		return value.Undefined(), errors.New("PDF結合には2つ以上のPDFファイルを配列で指定してください")
	}
	files := make([]string, arr.Len())
	for i := range files {
		files[i] = value.ToString(arr.Get(i))
		if err := checkPDFExists("PDF結合", files[i]); err != nil {
			return value.Undefined(), err
		}
	}
	out := value.ToString(stdlib.Arg(args, 1))
	if err := checkPDFDest("PDF結合", out, files...); err != nil {
		return value.Undefined(), err
	}
	if err := api.MergeCreateFile(context.Background(), files, out, false, pdfConf()); err != nil {
		return value.Undefined(), fmt.Errorf("PDF『%s』を保存できません: %w", out, err)
	}
	return value.Undefined(), nil
}

func splitPDF(_ stdlib.Context, args []value.Value) (value.Value, error) {
	in := value.ToString(stdlib.Arg(args, 0))
	if err := checkPDFExists("PDF分割", in); err != nil {
		return value.Undefined(), err
	}
	out := value.ToString(stdlib.Arg(args, 2))
	if err := checkPDFDest("PDF分割", out, in); err != nil {
		return value.Undefined(), err
	}
	total, err := api.PageCountFile(context.Background(), in)
	if err != nil {
		return value.Undefined(), fmt.Errorf("PDF分割: PDF『%s』のページ数を取得できません: %w", in, err)
	}
	// "1,3-5" のようなカンマ区切りは、pdfcpuの選択式1要素ずつに分ける
	pages, err := parsePDFPageRanges(value.ToString(stdlib.Arg(args, 1)), total)
	if err != nil {
		return value.Undefined(), err
	}
	if err := api.TrimFile(context.Background(), in, out, pages, pdfConf()); err != nil {
		return value.Undefined(), fmt.Errorf("PDF『%s』を保存できません: %w", out, err)
	}
	return value.Undefined(), nil
}

func extractPDFText(_ stdlib.Context, args []value.Value) (value.Value, error) {
	in := value.ToString(stdlib.Arg(args, 0))
	if err := checkPDFExists("PDFテキスト抽出", in); err != nil {
		return value.Undefined(), err
	}
	f, err := os.Open(in)
	if err != nil {
		return value.Undefined(), fmt.Errorf("PDF『%s』を開けません: %w", in, err)
	}
	defer f.Close()
	c := context.Background()
	xctx, err := api.ReadValidateAndOptimize(c, f, pdfConf(), nil)
	if err != nil {
		return value.Undefined(), fmt.Errorf("PDFテキスト抽出: PDF『%s』を読み込めません: %w", in, err)
	}
	texts := make([]string, 0, xctx.PageCount)
	fonts := &fontResolver{xt: xctx.XRefTable, fonts: map[types.IndirectRef]*pdfFont{}, cmaps: map[types.IndirectRef]*toUnicodeMap{}}
	for pageNr := 1; pageNr <= xctx.PageCount; pageNr++ {
		var sb strings.Builder
		r, err := pdfcpu.ExtractPageContent(c, xctx, pageNr)
		if err != nil {
			return value.Undefined(), fmt.Errorf("PDFテキスト抽出: PDF『%s』の%dページ目を読めません: %w", in, pageNr, err)
		}
		if r != nil {
			data, err := io.ReadAll(r)
			if err != nil {
				return value.Undefined(), fmt.Errorf("PDFテキスト抽出: PDF『%s』の%dページ目を読めません: %w", in, pageNr, err)
			}
			pd, _, inh, err := xctx.PageDict(c, pageNr, true)
			if err != nil {
				return value.Undefined(), fmt.Errorf("PDFテキスト抽出: PDF『%s』の%dページ目の情報を取得できません: %w", in, pageNr, err)
			}
			// 有効なリソース辞書は継承属性を優先し、無ければページ辞書の Resources を使う
			var res types.Dict
			if inh != nil && inh.Resources != nil {
				res = inh.Resources
			} else if o, ok := pd.Find("Resources"); ok {
				res, _ = xctx.XRefTable.DereferenceDict(o)
			}
			fx := &formExtractor{xt: xctx.XRefTable, fonts: fonts, active: map[string]bool{}}
			sb.WriteString(fx.scan(data, res, newTextState(), 0))
		}
		texts = append(texts, sb.String())
	}
	return value.String(strings.Join(texts, "\n")), nil
}

// formExtractor はページのコンテンツから、描画(Do演算子)された Form XObject の
// テキストを描画順に取り出す。pdfcpuのスタンプはForm XObjectとして書かれる。
type formExtractor struct {
	xt     *model.XRefTable
	fonts  *fontResolver
	active map[string]bool // 処理中のForm(循環参照のガード)
	count  int             // Form処理回数の累計
}

const (
	maxFormDepth = 3
	maxFormCount = 100
)

// scan はコンテンツ data を走査してテキストを返す。res はそのコンテンツの
// リソース辞書で、Do・Tf演算子の名前解決に使う。gs は開始時点の状態。
func (e *formExtractor) scan(data []byte, res types.Dict, gs textState, depth int) string {
	return scanContentText(data, gs,
		func(name string) *pdfFont { return e.fonts.font(res, name) },
		func(name string, cur textState) string { return e.form(res, name, cur, depth+1) },
		func(name string) *string {
			properties, err := e.xt.DereferenceDict(res["Properties"])
			if err != nil {
				return nil
			}
			return actualText(e.xt, properties[name])
		})
}

// actualText はプロパティ辞書から置換用のPDFテキスト文字列を読む。
func actualText(xt *model.XRefTable, obj types.Object) *string {
	if xt != nil {
		var err error
		if obj, err = xt.Dereference(obj); err != nil {
			return nil
		}
	}
	d, ok := obj.(types.Dict)
	if !ok {
		return nil
	}
	o := d["ActualText"]
	if xt != nil {
		var err error
		if o, err = xt.Dereference(o); err != nil {
			return nil
		}
	}
	s, err := types.StringOrHexLiteral(o)
	if err != nil {
		return nil
	}
	return s
}

func (e *formExtractor) form(res types.Dict, name string, gs textState, depth int) string {
	if depth > maxFormDepth || e.count >= maxFormCount || res == nil {
		return ""
	}
	xo, ok := res.Find("XObject")
	if !ok {
		return ""
	}
	xd, err := e.xt.DereferenceDict(xo)
	if err != nil || xd == nil {
		return ""
	}
	raw, ok := xd.Find(name)
	if !ok {
		return ""
	}
	// 循環ガード用のキー。オブジェクトを特定できれば参照、できなければ名前と深さ
	key := fmt.Sprintf("%s@%d", name, depth)
	if ref, ok := raw.(types.IndirectRef); ok {
		key = fmt.Sprintf("%d %d", ref.ObjectNumber, ref.GenerationNumber)
	}
	if e.active[key] {
		return ""
	}
	obj, err := e.xt.Dereference(raw)
	if err != nil || obj == nil {
		return ""
	}
	var sd *types.StreamDict
	switch v := obj.(type) {
	case types.StreamDict:
		sd = &v
	case *types.StreamDict:
		sd = v
	}
	if sd == nil || sd.Subtype() == nil || *sd.Subtype() != "Form" {
		return ""
	}
	if err := sd.Decode(); err != nil {
		return ""
	}
	e.count++
	e.active[key] = true
	defer delete(e.active, key)
	// Form自身のResourcesを優先し、無ければ呼び出し元のものを引き継ぐ
	childRes := res
	if o, ok := sd.Dict.Find("Resources"); ok {
		if d, err := e.xt.DereferenceDict(o); err == nil && d != nil {
			childRes = d
		}
	}
	return e.scan(sd.Content, childRes, gs, depth)
}

func stampPDF(_ stdlib.Context, args []value.Value) (value.Value, error) {
	d, ok := stdlib.Arg(args, 0).Dict()
	if !ok {
		return value.Undefined(), errors.New("PDF差込には辞書を指定してください")
	}
	str := func(key string) string {
		v, ok := d.Get(key)
		if !ok {
			return "" // ToString(未定義) は "undefined" になるため、無い場合を区別する
		}
		return value.ToString(v)
	}
	in, out, text := str("ファイル"), str("保存先"), str("文字列")
	if in == "" || out == "" || text == "" {
		return value.Undefined(), errors.New("PDF差込の辞書には『ファイル』『保存先』『文字列』が必要です")
	}
	if err := checkPDFExists("PDF差込", in); err != nil {
		return value.Undefined(), err
	}
	if err := checkPDFDest("PDF差込", out, in); err != nil {
		return value.Undefined(), err
	}
	fontFile := str("フォント")
	if fontFile == "" {
		// 標準フォント(Helvetica)で描けるのは英数字と一部の記号のみ
		for _, r := range text {
			if r > 0xFF {
				return value.Undefined(), errors.New("PDF差込で日本語などを差し込むには、辞書の『フォント』にフォントファイル(.ttf / .ttc)を指定してください")
			}
		}
	}
	size := 24
	if v, ok := d.Get("サイズ"); ok {
		n, err := positiveInt(v)
		if err != nil {
			return value.Undefined(), errors.New("PDF差込のサイズは1以上の整数で指定してください")
		}
		size = n
	}
	var pos []float64
	if v, ok := d.Get("位置"); ok {
		var err error
		if pos, err = numbers(v, 2, "PDF差込の位置"); err != nil {
			return value.Undefined(), err
		}
	}
	var pages []string
	if v, ok := d.Get("ページ"); ok {
		n, err := positiveInt(v)
		if err != nil {
			return value.Undefined(), errors.New("PDF差込のページは1以上の整数で指定してください")
		}
		pages = []string{strconv.Itoa(n)}
	}
	wm, err := textStamp(text, fontFile, size, pos)
	if err != nil {
		return value.Undefined(), err
	}
	if err := api.AddWatermarksFile(context.Background(), in, out, pages, wm, pdfConf()); err != nil {
		return value.Undefined(), fmt.Errorf("PDF『%s』を保存できません: %w", out, err)
	}
	return value.Undefined(), nil
}

// textStamp は文字列のスタンプを作る。fontFile が空なら標準フォントで描く。
// pos はページ左下からの位置。nil ならページの中央に置く。
func textStamp(text, fontFile string, size int, pos []float64) (*model.Watermark, error) {
	c := context.Background()
	// scale:1 abs で実寸にする(pdfcpuの既定は相対スケール)
	desc := "scale:1 abs, rotation:0"
	at := func(margin float64) string {
		if pos == nil {
			return ""
		}
		// pdfcpuのposは9方向のアンカー名のみ。左下を基点にoffsetで座標を指定する
		return ", pos:bl, offset:" + strconv.FormatFloat(pos[0]-margin, 'f', -1, 64) + " " + strconv.FormatFloat(pos[1]-margin, 'f', -1, 64)
	}
	if fontFile == "" {
		desc = "fontname:Helvetica, points:" + strconv.Itoa(size) + ", " + desc + at(0)
		wm, err := api.TextWatermark(c, text, desc, true, false, types.POINTS, pdfConf())
		if err != nil {
			return nil, fmt.Errorf("PDF差込の文字列を描画できません: %w", err)
		}
		return wm, nil
	}
	data, margin, err := textStampPDF(text, fontFile, size, pos == nil)
	if err != nil {
		return nil, err
	}
	wm, err := api.PDFWatermarkForReadSeeker(c, bytes.NewReader(data), 1, desc+at(margin), true, false, types.POINTS)
	if err != nil {
		return nil, fmt.Errorf("PDF差込の文字列を描画できません: %w", err)
	}
	return wm, nil
}

// positiveInt は値を1以上の整数として解釈する(小数・数値でない文字列はエラー)。
func positiveInt(v value.Value) (int, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(value.ToString(v)), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || f < 1 || f > math.MaxInt32 {
		return 0, errors.New("1以上の整数ではありません")
	}
	return int(f), nil
}

// scanContentText はページのコンテンツストリームから、テキスト表示演算子
// (Tj / TJ / ' / ") の文字列オペランドを取り出して連結する。
// 文字列の間の改行と空白は、描画位置と文字幅から textLayout が補う。
// gs は開始時点の状態。onFont は `/名前 サイズ Tf` のフォントを返す。
// onDo は `/名前 Do` のForm XObjectのテキストを返し、その位置に挿入される。
//
// 限界: ToUnicode CMap を持たないフォントでは、文字列のバイト列をそのまま
// 文字として解釈するため、独自の文字コードを使うPDFは正確に復元できない。
func scanContentText(data []byte, gs textState, onFont func(name string) *pdfFont, onDo func(name string, cur textState) string, onProperty func(name string) *string) string {
	l := newTextLayout(gs)
	// 直近の演算子より前に現れたオペランド
	lastName := ""     // 名前(Do・Tfの対象)
	var nums []float64 // 配列の外の数値
	var items []textItem
	var properties types.Dict // BDCに直接渡す辞書
	nameCount := 0
	inArray := false
	var source string
	n := len(data)
	for i := 0; i < n; {
		c := data[i]
		switch {
		case isPDFSpace(c):
			i++
		case c == '%':
			for i < n && data[i] != '\n' && data[i] != '\r' {
				i++
			}
		case c == '(':
			s, next := readLiteralString(data, i)
			items = append(items, textItem{str: s})
			i = next
		case c == '<':
			if i+1 < n && data[i+1] == '<' {
				if source == "" {
					source = string(data)
				}
				rest := source[i:]
				if obj, err := model.ParseObject(context.Background(), &rest, 0); err == nil {
					properties, _ = obj.(types.Dict)
					i = n - len(rest)
					continue
				}
				i += 2
				continue
			}
			j := bytes.IndexByte(data[i:], '>')
			if j < 0 {
				i = n
				continue
			}
			items = append(items, textItem{str: decodeHexString(data[i+1 : i+j])})
			i += j + 1
		case c == '[':
			inArray = true
			i++
		case c == ']':
			inArray = false
			i++
		case c == '/':
			i++
			start := i
			for i < n && !isPDFSpace(data[i]) && !isPDFDelim(data[i]) {
				i++
			}
			lastName, _ = types.DecodeName(string(data[start:i]))
			nameCount++
		case isPDFDelim(c):
			i++
		default:
			start := i
			for i < n && !isPDFSpace(data[i]) && !isPDFDelim(data[i]) {
				i++
			}
			tok := string(data[start:i])
			if f, err := strconv.ParseFloat(tok, 64); err == nil {
				if inArray {
					items = append(items, textItem{kern: f})
				} else {
					nums = append(nums, f)
				}
				continue
			}
			switch tok {
			case "Tf":
				l.gs.font = onFont(lastName)
				if len(nums) > 0 {
					l.gs.size = nums[len(nums)-1]
				}
			case "Do":
				if lastName != "" {
					if t := onDo(lastName, l.gs); t != "" {
						l.block(t)
					}
				}
			case "BDC":
				actual := actualText(nil, properties)
				if properties == nil && nameCount >= 2 && onProperty != nil {
					actual = onProperty(lastName)
				}
				l.beginMark(actual)
			case "BMC":
				l.beginMark(nil)
			case "EMC":
				l.endMark()
			case "BI": // インライン画像は読み飛ばす
				if j := bytes.Index(data[i:], []byte("EI")); j >= 0 {
					i += j + 2
				} else {
					i = n
				}
			default:
				l.operator(tok, nums, items)
			}
			nums, items, inArray, properties = nums[:0], items[:0], false, nil
			lastName, nameCount = "", 0
		}
	}
	return strings.TrimRight(l.sb.String(), "\n")
}

func isPDFSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == 0
}

func isPDFDelim(c byte) bool { return strings.IndexByte("()<>[]{}/%", c) >= 0 }

// readLiteralString は data[i]=='(' から始まるリテラル文字列を読み、
// 復号済みのバイト列と次の位置を返す。
func readLiteralString(data []byte, i int) ([]byte, int) {
	var out []byte
	depth := 0
	n := len(data)
	for i < n {
		c := data[i]
		i++
		switch c {
		case '(':
			if depth > 0 {
				out = append(out, c)
			}
			depth++
		case ')':
			depth--
			if depth == 0 {
				return out, i
			}
			out = append(out, c)
		case '\\':
			if i >= n {
				return out, i
			}
			e := data[i]
			i++
			switch e {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '\r': // 行継続
				if i < n && data[i] == '\n' {
					i++
				}
			case '\n':
			default:
				if e >= '0' && e <= '7' {
					v := int(e - '0')
					for k := 0; k < 2 && i < n && data[i] >= '0' && data[i] <= '7'; k++ {
						v = v*8 + int(data[i]-'0')
						i++
					}
					out = append(out, byte(v))
				} else {
					out = append(out, e)
				}
			}
		default:
			out = append(out, c)
		}
	}
	return out, i
}

func decodeHexString(h []byte) []byte {
	var digits []byte
	for _, c := range h {
		switch {
		case c >= '0' && c <= '9':
			digits = append(digits, c-'0')
		case c >= 'a' && c <= 'f':
			digits = append(digits, c-'a'+10)
		case c >= 'A' && c <= 'F':
			digits = append(digits, c-'A'+10)
		}
	}
	if len(digits)%2 == 1 {
		digits = append(digits, 0)
	}
	out := make([]byte, len(digits)/2)
	for i := range out {
		out[i] = digits[2*i]<<4 | digits[2*i+1]
	}
	return out
}

// cp1252High は Windows-1252 の 0x80-0x9F の割り当て(未定義は0)。
var cp1252High = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// decodePDFString は文字列オペランドのバイト列を文字列にする。
// FE FF で始まれば UTF-16BE、UTF-8として妥当ならそのまま、
// それ以外は Windows-1252 相当として扱う。
func decodePDFString(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		b = b[2:]
		u := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		}
		return string(utf16.Decode(u))
	}
	if utf8.Valid(b) {
		return string(b)
	}
	rs := make([]rune, len(b))
	for i, c := range b {
		r := rune(c)
		if c >= 0x80 && c <= 0x9F && cp1252High[c-0x80] != 0 {
			r = cp1252High[c-0x80]
		}
		rs[i] = r
	}
	return string(rs)
}
