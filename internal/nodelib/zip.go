package nodelib

import (
	"archive/zip"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/safepath"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

func zipCommands(m map[string]stdlib.Command) {
	m["ZIP一覧取得"] = stdlib.Command{ // @ZIPファイルAのエントリ一覧を辞書(名前・サイズ・圧縮後サイズ・更新日時・フォルダ)の配列で返す // @ZIPいちらんしゅとく
		Josi: [][]string{{"の", "を"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			return zipList(str(a, 0))
		},
	}

	m["ZIPエントリ読"] = stdlib.Command{ // @ZIPファイルAからエントリ名Bの内容をバイト配列で読む // @ZIPえんとりよ
		Josi: [][]string{{"の", "から"}, {"を"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			data, err := zipReadEntry(str(a, 0), str(a, 1))
			if err != nil {
				return value.Undefined(), err
			}
			return bytesValue(data), nil
		},
	}

	m["ZIP追加"] = stdlib.Command{ // @ZIPファイルAへエントリ名BでデータC(文字列またはバイト配列)を追加する(ZIPが無ければ新規作成。同じZIPへの同時追加は不可) // @ZIPついか
		Josi:       [][]string{{"へ", "に"}, {"で"}, {"を"}},
		ReturnNone: true,
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			data, err := anyBytes(stdlib.Arg(a, 2))
			if err != nil {
				return value.Undefined(), err
			}
			if err := zipAddEntry(str(a, 0), str(a, 1), data); err != nil {
				return value.Undefined(), err
			}
			return value.Undefined(), nil
		},
	}

	m["圧縮"] = stdlib.Command{ // @ファイルまたはフォルダAをZIP形式でBへ圧縮する(Go標準のarchive/zipで処理するため外部ツールは不要) // @あっしゅく
		Josi: [][]string{{"を", "から"}, {"へ", "に", "で"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			if err := createZipFromValue(stdlib.Arg(a, 0), str(a, 1)); err != nil {
				return value.Bool(false), err
			}
			return value.Bool(true), nil
		},
	}

	m["解凍"] = stdlib.Command{ // @ZIPファイルAをフォルダBへ解凍する(Go標準のarchive/zipで処理するため外部ツールは不要) // @かいとう
		Josi: [][]string{{"を", "から"}, {"へ", "に", "で"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			src := str(a, 0)
			dst := str(a, 1)
			if dst == "" {
				dst = "."
			}
			if err := extractZip(src, dst); err != nil {
				return value.Bool(false), err
			}
			return value.Bool(true), nil
		},
	}

	m["圧縮解凍ツールパス変更"] = stdlib.Command{
		Josi:       [][]string{{"に", "へ"}},
		ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			ctx.SetSysVar("圧縮解凍ツールパス", stdlib.Arg(a, 0))
			return value.Undefined(), nil
		},
	}

	m["圧縮時"] = stdlib.Command{
		Josi: [][]string{{"で", "の"}, {"を", "から"}, {"に", "へ"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			if err := createZipFromValue(stdlib.Arg(a, 1), str(a, 2)); err != nil {
				return value.Bool(false), err
			}
			ctx.SetSysVar("対象", value.Bool(true))
			if fn, ok := toFunc(ctx, stdlib.Arg(a, 0)); ok {
				return ctx.CallFunc(fn, []value.Value{value.Bool(true)})
			}
			return value.Bool(true), nil
		},
	}

	m["解凍時"] = stdlib.Command{
		Josi: [][]string{{"で", "の"}, {"を", "から"}, {"に", "へ"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			src := str(a, 1)
			dst := str(a, 2)
			if dst == "" {
				dst = "."
			}
			if err := extractZip(src, dst); err != nil {
				return value.Bool(false), err
			}
			ctx.SetSysVar("対象", value.Bool(true))
			if fn, ok := toFunc(ctx, stdlib.Arg(a, 0)); ok {
				return ctx.CallFunc(fn, []value.Value{value.Bool(true)})
			}
			return value.Bool(true), nil
		},
	}
}

func createZip(src, dst string) error {
	if dst == "" {
		dst = src + ".zip"
	}
	return createZipFromSources([]string{src}, dst)
}

// createZipFromValue は圧縮元の文字列または配列を処理する。
func createZipFromValue(src value.Value, dst string) error {
	if arr, ok := src.Array(); ok {
		srcs := make([]string, 0, arr.Len())
		for i := 0; i < arr.Len(); i++ {
			srcs = append(srcs, value.ToString(arr.Get(i)))
		}
		return createZipFromSources(srcs, dst)
	}
	srcPath := str([]value.Value{src}, 0)
	if dst == "" && !isGlobPattern(srcPath) {
		dst = srcPath + ".zip"
	}
	return createZipFromSources([]string{srcPath}, dst)
}

type zipEntrySource struct {
	path     string
	info     os.FileInfo
	skipPath string
}

// createZipFromSources は複数のファイル、フォルダ、ワイルドカードをZIPへ圧縮する。
func createZipFromSources(srcs []string, dst string) error {
	items, flexible, err := expandZipSources(srcs)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return errors.New("圧縮対象が見つかりません")
	}

	commonBase := zipCommonBase(items)
	if dst == "" {
		switch {
		case len(srcs) == 1 && isGlobPattern(srcs[0]):
			dst = zipGlobDefaultDestination(srcs[0])
		case len(srcs) == 1:
			dst = srcs[0] + ".zip"
		case commonBase != "" && !isZipRootDir(commonBase):
			dst = commonBase + ".zip"
		default:
			return errors.New("圧縮先を指定してください")
		}
	}

	dstInfo, dstExistsErr := os.Stat(dst)
	dstExists := dstExistsErr == nil
	if dstExistsErr != nil && !errors.Is(dstExistsErr, os.ErrNotExist) {
		return dstExistsErr
	}

	filtered := items[:0]
	for _, item := range items {
		// 入出力が同じ実体だと、rename でも元データが ZIP に置き換わる (#189)。
		if dstExists && os.SameFile(item.info, dstInfo) {
			if flexible {
				continue
			}
			return fmt.Errorf("圧縮先が圧縮元と同一です: %s", dst)
		}
		if item.info.IsDir() && pathInside(item.path, dst) {
			return fmt.Errorf("圧縮先が圧縮元フォルダと同一またはその内側です: %s", dst)
		}
		filtered = append(filtered, item)
	}
	items = filtered
	if len(items) == 0 {
		return errors.New("圧縮対象が見つかりません")
	}

	// 出力先の種別で書き方を振り分ける (#424)。
	// ディレクトリへ書けるはずがないので、全部圧縮してから rename で失敗する前に弾く。
	if dstExists && dstInfo.IsDir() {
		return fmt.Errorf("圧縮先がフォルダです: %s", dst)
	}

	skipPath := resolveExisting(dst)
	for i := range items {
		items[i].skipPath = skipPath
	}

	// 特殊ファイル (/dev/full・FIFO・デバイス) は一時ファイルも rename も使えない。
	// 従来どおり直接書く。壊れたファイルが残る問題自体がないので、削除もしない。
	if dstExists && !dstInfo.Mode().IsRegular() {
		zipFile, err := os.Create(dst)
		if err != nil {
			return err
		}
		return writeZipEntries(items, zipFile)
	}
	return writeZipReplacing(items, dst, dstInfo, dstExists)
}

// syncCloseFile は Close の前に Sync する。rename で既存の成果物を置き換える
// ため、クラッシュで空のファイルに入れ替わらないよう内容を確定させる。
type syncCloseFile struct {
	*os.File
}

func (f syncCloseFile) Close() error {
	syncErr := f.File.Sync()
	return errors.Join(syncErr, f.File.Close())
}

// createZipTemp は dir に一時ファイルを排他的に作る。
// os.CreateTemp は 0600 固定で、新規 ZIP の権限が現行より狭くなる後退に
// なるため、bundle の createOutputTemp と同じく権限指定で作る。
func createZipTemp(dir string, perm os.FileMode) (*os.File, string, error) {
	for range 10 {
		name := filepath.Join(dir, ".gonako-zip-"+rand.Text())
		out, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
		if os.IsExist(err) {
			continue
		}
		return out, name, err
	}
	return nil, "", errors.New("一時ファイル名が重複しました")
}

// writeZipReplacing は ZIP を実体の隣の一時ファイルへ書き、成功したときだけ
// rename で dst へ置き換える。失敗しても dst (既存の成果物を含む) には
// 触れず、壊れた ZIP を残さない (#424)。dst がシンボリックリンクなら
// リンクを辿り、リンク先の実体を置き換える (リンクは維持される)。
func writeZipReplacing(items []zipEntrySource, dst string, dstInfo os.FileInfo, dstExists bool) (err error) {
	perm := os.FileMode(0o666) // 新規は umask を OS が適用する (os.Create と同じ)
	if dstExists {
		perm = dstInfo.Mode().Perm()
		// rename はディレクトリの権限で通るため、書き込み不可の既存ファイルを
		// 上書きしてしまう。現行 (os.Create) のエラーを保つため、切り詰めずに確認する。
		f, openErr := os.OpenFile(dst, os.O_WRONLY, 0)
		if openErr != nil {
			return openErr
		}
		if closeErr := f.Close(); closeErr != nil {
			return closeErr
		}
	}

	final := resolveExisting(dst)
	tmp, tmpPath, err := createZipTemp(filepath.Dir(final), perm)
	if err != nil {
		return fmt.Errorf("圧縮先『%s』を作成できません: %w", dst, err)
	}
	renamed := false
	defer func() {
		if renamed {
			return
		}
		if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("一時ファイル『%s』を削除できません: %w", tmpPath, rmErr))
		}
	}()

	// writeZipEntries は戻る前に必ず tmp を閉じる (Windows は開いたまま rename できない)。
	if err := writeZipEntries(items, syncCloseFile{tmp}); err != nil {
		return err
	}
	if dstExists {
		// umask の影響を打ち消し、既存の権限を保つ。
		if err := os.Chmod(tmpPath, perm); err != nil {
			return fmt.Errorf("圧縮先の権限を設定できません: %w", err)
		}
	}
	if err := os.Rename(tmpPath, final); err != nil {
		return fmt.Errorf("圧縮先『%s』を置き換えられません: %w", dst, err)
	}
	renamed = true
	return nil
}

func expandZipSources(srcs []string) ([]zipEntrySource, bool, error) {
	items := make([]zipEntrySource, 0, len(srcs))
	seen := make(map[string]struct{})
	flexible := len(srcs) > 1
	for _, src := range srcs {
		paths := []string{src}
		if isGlobPattern(src) {
			flexible = true
			matches, err := filepath.Glob(src)
			if err != nil {
				return nil, false, err
			}
			if len(matches) == 0 {
				return nil, false, fmt.Errorf("圧縮対象が見つかりません: %s", src)
			}
			paths = matches
		}
		for _, path := range paths {
			info, err := os.Stat(path)
			if err != nil {
				return nil, false, err
			}
			abs, err := filepath.Abs(path)
			if err != nil {
				return nil, false, err
			}
			abs = filepath.Clean(abs)
			if _, ok := seen[abs]; ok {
				continue
			}
			seen[abs] = struct{}{}
			items = append(items, zipEntrySource{path: abs, info: info})
		}
	}
	return items, flexible, nil
}

func hasGlobMeta(path string) bool {
	return strings.ContainsAny(path, "*?[")
}

// isGlobPattern は対象をワイルドカードとして扱うべきかを返す。
// 「report[1].txt」のようにメタ文字を含む名前のファイルが実在する場合は
// ワイルドカードではなく、そのファイル自体の指定として扱う (#563)。
func isGlobPattern(path string) bool {
	if !hasGlobMeta(path) {
		return false
	}
	if _, err := os.Stat(path); err == nil {
		return false
	}
	return true
}

func zipGlobDefaultDestination(pattern string) string {
	index := strings.IndexAny(pattern, "*?[")
	prefix := pattern[:index]
	// メタ文字がパスの要素の途中にある場合（例: dir/file*）は、その要素は
	// ファイル名の一部なので親フォルダを基準にする。区切りで終わっている
	// 場合（例: photos.2024/*）はフォルダそのものが基準になる (#563)。
	if !strings.HasSuffix(prefix, "/") && !strings.HasSuffix(prefix, string(os.PathSeparator)) {
		prefix = filepath.Dir(prefix)
	}
	prefix = strings.TrimRight(prefix, string(os.PathSeparator)+"/\\")
	if prefix == "" || prefix == "." {
		// 「*.txt」のようにフォルダ名が得られない場合は汎用の名前を使う。
		return "archive.zip"
	}
	return prefix + ".zip"
}

// isZipRootDir はパスがルートフォルダ（"/" や "C:\"）そのものかを返す。
func isZipRootDir(path string) bool {
	return filepath.Dir(path) == path
}

// zipCommonBase は各対象の親フォルダの最長共通パスを返す。
func zipCommonBase(items []zipEntrySource) string {
	if len(items) == 0 {
		return ""
	}
	bases := make([]string, len(items))
	for i, item := range items {
		bases[i] = filepath.Dir(filepath.Clean(item.path))
	}
	common := bases[0]
	for _, base := range bases[1:] {
		common = zipPathPrefix(common, base)
		if common == "" {
			return ""
		}
	}
	return common
}

// splitPathParts はパスを区切り文字で要素に分割する（空要素は除く）。
func splitPathParts(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '/' || r == os.PathSeparator
	})
	return parts
}

func zipPathPrefix(a, b string) string {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	volume := filepath.VolumeName(a)
	if !strings.EqualFold(volume, filepath.VolumeName(b)) {
		return ""
	}
	aParts := splitPathParts(a[len(volume):])
	bParts := splitPathParts(b[len(volume):])
	n := len(aParts)
	if len(bParts) < n {
		n = len(bParts)
	}
	i := 0
	for i < n && aParts[i] == bParts[i] {
		i++
	}
	root := volume + string(os.PathSeparator)
	if i == 0 {
		return root
	}
	return filepath.Join(append([]string{root}, aParts[:i]...)...)
}

// writeZip は src を ZIP として out へ書き出す。
// zip.Writer の Close (中央ディレクトリと EOCD の書き込み) と out の Close で
// 初めて表面化する書き込み失敗 (容量不足など) があるため、close の戻り値を
// 捨てず、walk のエラーと合わせてすべて返す (#330)。
// close は defer で名前付き戻り値へ合成する。実行順は登録と逆順で
// zw.Close() → out.Close() になり、walk 中に panic が起きても
// (VM は panic を回収して言語エラーにする) 両方とも必ず1回ずつ呼ばれる。
// テストから close 失敗を注入できるよう、出力先は io.WriteCloser で受ける。
func writeZip(src string, srcInfo os.FileInfo, out io.WriteCloser) (err error) {
	return writeZipEntries([]zipEntrySource{{path: src, info: srcInfo}}, out)
}

// writeZipEntries は複数の対象をZIPとしてoutへ書き出す。
func writeZipEntries(items []zipEntrySource, out io.WriteCloser) (err error) {
	zw := zip.NewWriter(out)
	defer func() {
		err = errors.Join(err, out.Close())
	}()
	defer func() {
		err = errors.Join(err, zw.Close())
	}()

	commonBase := zipCommonBase(items)
	// フォルダとその中身のように対象同士が重なると同じエントリ名が
	// 二重に登録されてしまうため、書き込み済みのエントリ名と実体パスを
	// 記録する。同じ実体の重なりは2回目以降を丸ごと飛ばし、別の実体が
	// 同じエントリ名になる場合は黙って捨てずエラーにする (#563)。
	written := make(map[string]string)
	for _, item := range items {
		item := item
		err := filepath.Walk(item.path, func(path string, fi os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !fi.IsDir() && item.skipPath != "" && resolveExisting(path) == item.skipPath {
				return nil
			}
			header, err := zip.FileInfoHeader(fi)
			if err != nil {
				return err
			}

			base := commonBase
			if base == "" {
				base = filepath.Dir(filepath.Clean(item.path))
			}
			rel, err := filepath.Rel(base, path)
			if err != nil {
				base = filepath.Dir(filepath.Clean(item.path))
				rel, err = filepath.Rel(base, path)
				if err != nil {
					return err
				}
			}
			header.Name = filepath.ToSlash(rel)
			if fi.IsDir() {
				if header.Name == "." {
					return nil
				}
				header.Name += "/"
			} else {
				header.Method = zip.Deflate
			}

			resolved := resolveExisting(path)
			if prev, ok := written[header.Name]; ok {
				if prev != resolved {
					return fmt.Errorf("エントリ名が重複しています: %s", header.Name)
				}
				if fi.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			written[header.Name] = resolved

			w, err := zw.CreateHeader(header)
			if err != nil {
				return err
			}
			if fi.IsDir() {
				return nil
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(w, file)
			closeErr := file.Close()
			return errors.Join(copyErr, closeErr)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func extractZip(src, destDir string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()

	result, err := safepath.Extract(&r.Reader, destDir, safepath.ExtractOptions{})
	if err != nil {
		return err
	}

	// 拒否されたエントリを分類して報告する（黙って飛ばすと利用者が気付けない）。
	if n := result.Rejected(); n > 0 {
		var parts []string
		if len(result.Escaped) > 0 {
			parts = append(parts, fmt.Sprintf("展開先の外へ出る%d件（%s）", len(result.Escaped), summarizeNames(result.Escaped)))
		}
		if len(result.ViaSymlink) > 0 {
			parts = append(parts, fmt.Sprintf("シンボリックリンク経由の%d件（%s）", len(result.ViaSymlink), summarizeNames(result.ViaSymlink)))
		}
		return fmt.Errorf("安全でないパスのエントリを%d件拒否しました: %s", n, strings.Join(parts, "および"))
	}
	return nil
}

// zipEntryName はZIPエントリ名を検証し、「/」区切りに正規化して返す。
// 絶対パス・ドライブ指定・「..」を含む名前は展開時にZip Slipの原因になるためエラーにする。
func zipEntryName(name string) (string, error) {
	n := strings.ReplaceAll(name, "\\", "/")
	if n == "" {
		return "", errors.New("ZIPのエントリ名が空です。")
	}
	if strings.HasPrefix(n, "/") || (len(n) >= 2 && n[1] == ':') {
		return "", fmt.Errorf("ZIPのエントリ名に絶対パスは使えません: %s", name)
	}
	for _, part := range strings.Split(n, "/") {
		if part == ".." {
			return "", fmt.Errorf("ZIPのエントリ名に「..」は使えません: %s", name)
		}
	}
	return n, nil
}

// zipList はZIPのエントリ一覧を辞書の配列で返す。
func zipList(path string) (value.Value, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return value.Undefined(), err
	}
	defer r.Close()
	items := make([]value.Value, 0, len(r.File))
	for _, f := range r.File {
		d := value.NewDict()
		d.Set("名前", value.String(f.Name))
		d.Set("サイズ", value.Number(float64(f.UncompressedSize64)))
		d.Set("圧縮後サイズ", value.Number(float64(f.CompressedSize64)))
		d.Set("更新日時", value.String(f.Modified.Format("2006-01-02 15:04:05")))
		d.Set("フォルダ", value.Bool(f.FileInfo().IsDir()))
		items = append(items, value.DictValue(d))
	}
	return value.ArrayValue(value.NewArray(items...)), nil
}

// zipEntryMaxBytes は『ZIPエントリ読』でメモリへ展開する1エントリの上限。
// 圧縮率の高いデータ(ZIP爆弾)でメモリを使い尽くさないための制限である。
const zipEntryMaxBytes = 512 << 20

// zipReadEntry はZIP内のエントリの内容を返す。
func zipReadEntry(path, name string) ([]byte, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	want := strings.ReplaceAll(name, "\\", "/")
	for _, f := range r.File {
		if f.Name != want {
			continue
		}
		if f.UncompressedSize64 > zipEntryMaxBytes {
			return nil, fmt.Errorf("エントリ『%s』の展開後サイズ(%dバイト)が上限(%dバイト)を超えています。", name, f.UncompressedSize64, zipEntryMaxBytes)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, zipEntryMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > zipEntryMaxBytes {
			return nil, fmt.Errorf("エントリ『%s』の展開後サイズが上限(%dバイト)を超えています。", name, zipEntryMaxBytes)
		}
		return data, nil
	}
	return nil, fmt.Errorf("ZIPにエントリ『%s』がありません。", name)
}

// zipAddEntry はZIPへエントリを追加する(ZIPが無ければ新規作成)。
// 既存エントリは再圧縮せずそのままコピーし、結果は一時ファイル経由で
// 原子的に置き換える。書き込みはストリーミングで行い、ZIP全体をメモリへ
// 保持しない。同じZIPへの同時追加は想定していない(後から置換した側が残る)。
func zipAddEntry(path, name string, data []byte) error {
	name, err := zipEntryName(name)
	if err != nil {
		return err
	}
	// 既存ZIPは書き込み中も読み続けるため、先に開いて重複を確認する。
	var r *zip.ReadCloser
	if rc, err := zip.OpenReader(path); err == nil {
		r = rc
		defer r.Close()
		for _, f := range r.File {
			if f.Name == name {
				return fmt.Errorf("ZIPに同名のエントリ『%s』が既にあります。", name)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeFileAtomicFunc(path, 0o644, func(w io.Writer) error {
		zw := zip.NewWriter(w)
		if r != nil {
			for _, f := range r.File {
				if err := zw.Copy(f); err != nil {
					return err
				}
			}
		}
		hw, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		if _, err := hw.Write(data); err != nil {
			return err
		}
		return zw.Close()
	})
}

// summarizeNames はエラー文言に載せる名前を先頭5件に絞り、
// 残りは件数だけ示す。悪意あるZIPが数千件を並べても文言が巨大化しないようにする。
func summarizeNames(names []string) string {
	const maxShow = 5
	if len(names) <= maxShow {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:maxShow], ", ") + fmt.Sprintf(", 他%d件", len(names)-maxShow)
}

// resolveExisting はpathを絶対パスにし、実在する最長の先祖までシンボリック
// リンクを解決してから未作成の末尾を連結した実体パスを返す。
//
// 「..」は文字列として先に畳まず、コンポーネントごとに解決しながら親へ戻す。
// filepath.Abs は Clean で「..」を字句的に畳むため、alias が src/inner を
// 指すときに alias/../new を「作業フォルダ直下の new」と誤認し、実体である
// src/new（移動元の内側）を見逃す。OS は「..」をシンボリックリンク解決後の
// 親に対して適用するので、ここでも同じ順序で辿る (#328)。
//
// 分割は os.PathSeparator で行うため、先に filepath.FromSlash で区切りを
// 正規化する。Windows のなでしこプログラムは「/」区切りでパスを書くことが
// 多く、正規化しないと「C:/work/alias/new」が1コンポーネント扱いになり、
// 未作成の末尾で EvalSymlinks が失敗して alias を解決しないまま cleaned
// path を返してしまう (#365)。Unix では no-op。
func resolveExisting(path string) string {
	path = filepath.FromSlash(path)
	abs := path
	if !filepath.IsAbs(abs) {
		wd, err := os.Getwd()
		if err != nil {
			return filepath.Clean(path)
		}
		// ドライブを持たない rooted path（\foo）は IsAbs が false になるが、
		// 作業フォルダからの相対ではなく現在のドライブのルートを指す。
		// 作業フォルダのボリュームで解決する。Unix では「/foo」が IsAbs に
		// なるためこの分岐には入らない。
		if vol := filepath.VolumeName(wd); vol != "" && isRootedPath(abs) {
			abs = vol + abs
		} else {
			abs = wd + string(os.PathSeparator) + abs
		}
	}
	vol := filepath.VolumeName(abs)
	resolved := vol + string(os.PathSeparator)
	parts := strings.Split(abs[len(vol):], string(os.PathSeparator))
	for i, comp := range parts {
		switch comp {
		case "", ".":
			continue
		case "..":
			// 解決済みの親へ戻す。シンボリックリンクの指す先が基準になる。
			resolved = filepath.Dir(resolved)
			continue
		}
		candidate := filepath.Join(resolved, comp)
		next, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			// 未作成または壊れたリンク。これ以降は解決できないため、
			// 残りをそのまま連結する（従来の契約を維持する）。
			return filepath.Join(append([]string{resolved}, parts[i:]...)...)
		}
		resolved = next
	}
	return resolved
}

// isRootedPath は区切り文字で始まるパスかを返す。Windows の「\foo」は
// ドライブを持たないため filepath.IsAbs が false になる。Unix では
// 区切り文字で始まるパスは常に絶対パスなので、この判定は使われない。
func isRootedPath(path string) bool {
	return len(path) > 0 && os.IsPathSeparator(path[0])
}

// pathInside はtargetがbaseフォルダの内側（自身を含む）にあるかを返す。
// 実体パスで比較するため、シンボリックリンク越しの表記差も拾う。
func pathInside(base, target string) bool {
	rel, err := filepath.Rel(resolveExisting(base), resolveExisting(target))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
