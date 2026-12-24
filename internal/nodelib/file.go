package nodelib

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/deskutil"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

// constants are the values nodelib defines, such as the path separator.
func constants() map[string]any {
	exe, _ := os.Executable()
	return map[string]any{
		"改行コード":          "\n",                       // @LF による改行コードを表す文字列定数です // @かいぎょうコード
		"パス区切":           string(filepath.Separator), // @OS のパス区切り文字を表す文字列定数です // @パスくぎり
		"ナデシコランタイム":      "gonako",                   // @gonako ランタイム名を表す文字列定数です // @ナデシコランタイム
		"ナデシコランタイムパス":    exe,                        // @実行中のランタイムのパスを保持する変数です // @ナデシコランタイムパス
		"母艦パス":           "",                         // @母艦プログラムのパスを保持するシステム変数です // @ぼかんパス
		"ファイルコピーデフォルト動作": "上書禁止",                     // @ファイルコピー時の既定動作を表す定数です // @ファイルコピーでふぉるとどうさ
		"AJAXオプション":      "",                         // @AJAX命令で使うオプションを保持する変数です // @AJAXオプション
		"圧縮解凍ツールパス":      "7z",                       // @圧縮・解凍に使う外部ツールのパスを表す変数です // @あっしゅくかいとうツールパス
	}
}

// commands lists every nodelib command.
func commands() map[string]stdlib.Command {
	m := map[string]stdlib.Command{}

	// --- ファイルの読み書き ---

	m["開"] = stdlib.Command{Josi: [][]string{{"を", "から"}}, Fn: readFile}
	m["読"] = m["開"]
	m["バイナリ読"] = stdlib.Command{Josi: [][]string{{"を", "から"}}, Fn: readBinaryFile}
	m["保存"] = stdlib.Command{Josi: [][]string{{"を"}, {"に", "へ"}}, ReturnNone: true, Fn: writeFile}
	m["追記"] = stdlib.Command{Josi: [][]string{{"を"}, {"に", "へ"}}, ReturnNone: true, Fn: appendFile} // @文字列Aをファイルパスの末尾に追記する // @ついき

	m["存在"] = stdlib.Command{Josi: [][]string{{"が", "の"}}, Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
		// 同梱したリソースも「存在する」ものとして数える
		if _, ok := ctx.ReadResource(str(a, 0)); ok {
			return value.Bool(true), nil
		}
		info, err := os.Stat(str(a, 0))
		return value.Bool(err == nil && !info.IsDir()), nil
	}}
	m["フォルダ存在"] = stdlib.Command{Josi: [][]string{{"が", "の"}}, Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
		info, err := os.Stat(str(a, 0))
		return value.Bool(err == nil && info.IsDir()), nil
	}}
	m["フォルダ作成"] = stdlib.Command{Josi: [][]string{{"の", "を", "に", "へ"}}, ReturnNone: true,
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			return value.Undefined(), os.MkdirAll(str(a, 0), 0o755)
		}}
	m["ファイル削除"] = stdlib.Command{Josi: [][]string{{"の", "を"}}, ReturnNone: true,
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			return value.Undefined(), os.Remove(str(a, 0))
		}}
	m["ショートカットファイル作成"] = stdlib.Command{Josi: [][]string{{"を", "から"}, {"に", "へ"}}, ReturnNone: true, // @ファイルへのショートカットファイル(.lnk)を作成する // @しょーとかっとふぁいるさくせい
		Fn: createShortcut}
	m["シンボリックリンク作成"] = stdlib.Command{Josi: [][]string{{"を", "から"}, {"に", "へ"}}, ReturnNone: true, // @ファイルへのシンボリックリンクを作成する // @しんぼりっくりんくさくせい
		Fn: createSymbolicLink}
	m["ファイル削除時"] = stdlib.Command{Josi: [][]string{{"で", "を", "の"}, {"の", "を"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			if err := os.RemoveAll(str(a, 1)); err != nil {
				return value.Undefined(), fileError("削除でき", str(a, 1), err)
			}
			if fn, ok := toFunc(ctx, stdlib.Arg(a, 0)); ok {
				return ctx.CallFunc(fn, nil)
			}
			return value.Undefined(), nil
		}}
	m["ファイル移動"] = stdlib.Command{Josi: [][]string{{"を", "から"}, {"に", "へ"}}, ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			return value.Undefined(), moveEntry(ctx, str(a, 0), str(a, 1), isOverwrite(ctx))
		}}
	m["ファイル上書移動"] = stdlib.Command{Josi: [][]string{{"を", "から"}, {"に", "へ"}}, ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			return value.Undefined(), moveEntry(ctx, str(a, 0), str(a, 1), true)
		}}
	m["ファイル移動時"] = stdlib.Command{Josi: [][]string{{"で", "を", "の"}, {"から", "を"}, {"に", "へ"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			if err := moveEntry(ctx, str(a, 1), str(a, 2), isOverwrite(ctx)); err != nil {
				return value.Undefined(), err
			}
			if fn, ok := toFunc(ctx, stdlib.Arg(a, 0)); ok {
				return ctx.CallFunc(fn, nil)
			}
			return value.Undefined(), nil
		}}
	m["ファイルコピー"] = stdlib.Command{Josi: [][]string{{"を", "から"}, {"に", "へ"}}, ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			return value.Undefined(), copyMergeWithProgress(str(a, 0), str(a, 1), isOverwrite(ctx), ctx)
		}}
	m["ファイル上書コピー"] = stdlib.Command{Josi: [][]string{{"を", "から"}, {"に", "へ"}}, ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			return value.Undefined(), copyMergeWithProgress(str(a, 0), str(a, 1), true, ctx)
		}}
	m["ファイルコピー時"] = stdlib.Command{Josi: [][]string{{"で", "を", "の"}, {"から", "を"}, {"に", "へ"}},
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			if err := copyMergeWithProgress(str(a, 1), str(a, 2), isOverwrite(ctx), ctx); err != nil {
				return value.Undefined(), err
			}
			if fn, ok := toFunc(ctx, stdlib.Arg(a, 0)); ok {
				return ctx.CallFunc(fn, nil)
			}
			return value.Undefined(), nil
		}}
	m["ファイル処理時"] = stdlib.Command{Josi: [][]string{{"を", "で", "の"}}, ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			ctx.SetCommandState("__fileProcessCallback", stdlib.Arg(a, 0))
			ctx.SetCommandState("__fileProcessStop", value.Bool(false))
			return value.Undefined(), nil
		}}
	m["ファイル処理強制停止"] = stdlib.Command{ReturnNone: true,
		Fn: func(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
			ctx.SetCommandState("__fileProcessStop", value.Bool(true))
			return value.Undefined(), nil
		}}

	m["ファイルサイズ取得"] = stdlib.Command{Josi: [][]string{{"の", "を", "から"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			info, err := os.Stat(str(a, 0))
			if err != nil {
				return value.Number(-1), nil
			}
			return value.Number(float64(info.Size())), nil
		}}

	m["ファイル情報取得"] = stdlib.Command{Josi: [][]string{{"の", "を", "から"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			info, err := os.Stat(str(a, 0))
			if err != nil {
				return value.Undefined(), fileError("情報取得でき", str(a, 0), err)
			}
			d := value.NewDict()
			d.Set("サイズ", value.Number(float64(info.Size())))
			d.Set("size", value.Number(float64(info.Size())))
			d.Set("ディレクトリ", value.Bool(info.IsDir()))
			d.Set("isDirectory", value.Bool(info.IsDir()))
			modStr := info.ModTime().Format("2006-01-02 15:04:05")
			d.Set("更新日時", value.String(modStr))
			d.Set("mtime", value.String(modStr))
			return value.DictValue(d), nil
		}}

	m["ファイル列挙"] = stdlib.Command{Josi: [][]string{{"の", "を", "で"}}, Fn: listFiles}
	m["全ファイル列挙"] = stdlib.Command{Josi: [][]string{{"の", "を", "で"}}, Fn: listAllFiles}

	// --- パス操作 ---

	m["ファイル名抽出"] = pathCommand(filepath.Base)
	m["パス抽出"] = pathCommand(filepath.Dir)
	m["拡張子抽出"] = pathCommand(filepath.Ext)
	m["絶対パス変換"] = stdlib.Command{Josi: [][]string{{"を", "の"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			abs, err := filepath.Abs(str(a, 0))
			if err != nil {
				return value.Undefined(), err
			}
			return value.String(abs), nil
		}}
	m["相対パス展開"] = stdlib.Command{Josi: [][]string{{"を"}, {"で"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			base := str(a, 0)
			rel := str(a, 1)
			abs, err := filepath.Abs(filepath.Join(base, rel))
			if err != nil {
				return value.Undefined(), err
			}
			return value.String(abs), nil
		}}
	m["パス結合"] = stdlib.Command{Josi: [][]string{{"と", "を"}}, Variadic: true, // @複数のパス断片をOS標準の区切り文字で結合して返す // @ぱすけつごう
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			parts := make([]string, 0, len(a))
			for i := range a {
				parts = append(parts, str(a, i))
			}
			return value.String(filepath.Join(parts...)), nil
		}}

	// --- 作業フォルダ ---

	m["カレントディレクトリ取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		dir, err := os.Getwd()
		if err != nil {
			return value.Undefined(), err
		}
		return value.String(dir), nil
	}}
	m["作業フォルダ取得"] = m["カレントディレクトリ取得"]

	m["カレントディレクトリ変更"] = stdlib.Command{Josi: [][]string{{"に", "へ"}}, ReturnNone: true,
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			dir := str(a, 0)
			return value.Undefined(), os.Chdir(filepath.Clean(dir))
		}}
	m["作業フォルダ変更"] = m["カレントディレクトリ変更"]

	m["テンポラリフォルダ"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		return value.String(os.TempDir()), nil
	}}
	m["一時フォルダ作成"] = stdlib.Command{Josi: [][]string{{"に", "へ"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			// 省略・空白・文字列以外が指定されたときはOSのテンポラリフォルダを使う
			dir := ""
			if a0 := stdlib.Arg(a, 0); a0.Kind() == value.KindString {
				dir = strings.TrimSpace(value.ToString(a0))
			}
			if dir == "" {
				dir = os.TempDir()
			}
			tmp, err := os.MkdirTemp(dir, "nako-")
			if err != nil {
				return value.Undefined(), fileError("作成でき", dir, err)
			}
			return value.String(tmp), nil
		}}
	m["ホームディレクトリ取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		dir, err := os.UserHomeDir()
		if err != nil {
			return value.String(""), nil
		}
		return value.String(dir), nil
	}}
	m["デスクトップ"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		return value.String(deskutil.Dir()), nil
	}}
	m["マイドキュメント"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		dir, _ := os.UserHomeDir()
		return value.String(filepath.Join(dir, "Documents")), nil
	}}
	m["母艦パス取得"] = stdlib.Command{Fn: func(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
		if v := ctx.SysVar("母艦パス"); v.Kind() == value.KindString && value.ToString(v) != "" {
			return v, nil
		}
		if cwd, err := os.Getwd(); err == nil {
			return value.String(cwd), nil
		}
		return value.String(""), nil
	}}

	osCommands(m)
	clipboardCommands(m)
	cryptoCommands(m)
	binaryCommands(m)
	netCommands(m)
	zipCommands(m)
	encodingCommands(m)
	keyCommands(m)
	windowCommands(m)
	return m
}

// pathCommand builds the commands that just transform a path string.
func pathCommand(f func(string) string) stdlib.Command {
	return stdlib.Command{Josi: [][]string{{"の", "を", "から"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			return value.String(f(str(a, 0))), nil
		}}
}

// readFile reads a file, looking in the bundled resources first.
func readFile(ctx stdlib.Context, a []value.Value) (value.Value, error) {
	name := str(a, 0)
	if data, ok := ctx.ReadResource(name); ok {
		return value.String(string(data)), nil
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return value.Undefined(), fileError("読み込め", name, err)
	}
	return value.String(string(data)), nil
}

func readBinaryFile(ctx stdlib.Context, a []value.Value) (value.Value, error) {
	name := str(a, 0)
	var data []byte
	var ok bool
	if data, ok = ctx.ReadResource(name); !ok {
		var err error
		data, err = os.ReadFile(name)
		if err != nil {
			return value.Undefined(), fileError("読み込め", name, err)
		}
	}
	items := make([]value.Value, len(data))
	for i, b := range data {
		items[i] = value.Number(float64(b))
	}
	return value.ArrayValue(value.NewArray(items...)), nil
}

func writeFile(_ stdlib.Context, a []value.Value) (value.Value, error) {
	data, err := fileData(stdlib.Arg(a, 0))
	if err != nil {
		return value.Undefined(), err
	}
	if err := writeFileAtomic(str(a, 1), data, 0o644); err != nil {
		return value.Undefined(), fileError("保存でき", str(a, 1), err)
	}
	return value.Undefined(), nil
}

// fileData は文字列をUTF-8、数値配列をバイト列として返す。
func fileData(v value.Value) ([]byte, error) {
	if arr, ok := v.Array(); ok {
		data := make([]byte, arr.Len())
		for i := 0; i < arr.Len(); i++ {
			n, ok := arr.Get(i).Number()
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > 255 {
				return nil, fmt.Errorf("保存する数値配列の%d番目は0〜255の整数で指定してください。", i+1)
			}
			data[i] = byte(n)
		}
		return data, nil
	}
	return []byte(value.ToString(v)), nil
}

func appendFile(_ stdlib.Context, a []value.Value) (value.Value, error) {
	f, err := os.OpenFile(str(a, 1), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return value.Undefined(), fileError("追記でき", str(a, 1), err)
	}
	defer f.Close()
	if _, err := f.WriteString(str(a, 0)); err != nil {
		return value.Undefined(), fileError("追記でき", str(a, 1), err)
	}
	return value.Undefined(), nil
}

func isOverwrite(ctx stdlib.Context) bool {
	mode := value.ToString(ctx.SysVar("ファイルコピーデフォルト動作"))
	return mode == "上書き" || mode == "上書" || mode == "overwrite"
}

type moveEntryInfo struct {
	src  string      // 移動元のパス
	rel  string      // 移動元からの相対パス
	mode os.FileMode // 通常ファイル・ディレクトリ・シンボリックリンクの別
}

// listEntries はroot配下の全エントリーを列挙する。filepath.WalkDir は
// シンボリックリンクを辿らずにLstat相当で種別を返すため、リンク先が
// 存在しない壊れたsymlinkもエントリーとして扱え、空ディレクトリも
// 落とさない。列挙の失敗は握りつぶさず呼び出し元へ返す。
// root自身がディレクトリへのsymlinkのとき、WalkDir はrootのリンクも
// 辿らないため、実体へ解決してから列挙する。移動元の削除は呼び出し元が
// 元のパスで行う。
func listEntries(root string) ([]moveEntryInfo, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	root = resolved
	var entries []moveEntryInfo
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil // 移動元自身は移動先のルートとして作る
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		entries = append(entries, moveEntryInfo{src: path, rel: rel, mode: info.Mode()})
		return nil
	})
	return entries, err
}

// moveEntry は『ファイル移動』系命令の共通処理。コピーしてから移動元を
// 削除する順序なので、移動先が移動元と同一実体またはその内側にあると、
// コピーしたばかりの内容まで削除に巻き込まれる。それを防ぐため、
// 実行前に checkMoveTarget で拒否する (#186, #195)。
// コピーに失敗した場合は移動元を削除しない。削除に失敗した場合も
// 成功を返さず、エラーとして報告する。
func moveEntry(ctx stdlib.Context, src, dest string, overwrite bool) error {
	if err := checkMoveTarget(src, dest); err != nil {
		return err
	}
	if err := copyMergeWithProgress(src, dest, overwrite, ctx); err != nil {
		return err
	}
	if !value.ToBool(ctx.CommandState("__fileProcessStop")) {
		if err := removeSource(src); err != nil {
			return fileError("削除でき", src, err)
		}
	}
	return nil
}

// removeSource は移動元を削除する。
//
// 移動元がカレントディレクトリ自身を指すとき (src が「.」のとき) だけ、
// ディレクトリごと削除せず中身だけを削除し、元の空ディレクトリを残す。
// 使用中のカレントディレクトリ自身は削除できず、os.RemoveAll(".") は
// invalid argument などのエラーを返す (中身を消せたとしてもディレクトリは
// 残る) ため、この分岐が無いと「.」からの移動は削除失敗になる。
// 判定は os.SameFile で実体を比べるので、"./" のような相対表記だけでなく、
// カレントディレクトリを指す絶対パス表記でも同じ扱いになる。
//
// ただし判定は os.Lstat で行い、移動元自身がシンボリックリンクのときは
// この特例に入れない。os.Stat はリンクを解決するため「カレントディレクトリを
// 指すリンク」(alias -> .) も同一実体と判定され、リンク先である
// カレントディレクトリの中身を削除してしまう。symlink はリンクとして
// 削除し、リンク先には触れない。末尾の区切り文字が付いた "alias/" も、
// 区切りを取り除いてから判定することで "alias" と同じリンクとして扱う。
//
// filepath.Clean は使わない。シンボリックリンクの後ろにある ".." は字句的
// には畳み込めない（"alias/.." は alias のリンク先の親を指す）ため、
// Clean するとコピー側が OS のパス解決で参照した実体とは別のパスを削除
// してしまう。最終要素がリンクでない場合は filepath.EvalSymlinks で
// 実体を確定し、解決済みのパスをカレントディレクトリ判定と削除の両方に
// 使うことで、コピーした実体と削除する実体を常に一致させる。
//
// それ以外の削除失敗は呼び出し元へ返し、移動の成功扱いにしない。
func removeSource(src string) error {
	// 最終要素の symlink を os.Lstat で判定できるよう、末尾の区切り文字
	// だけを取り除く。ルートを表す区切り文字は残す。
	volumeLen := len(filepath.VolumeName(src))
	for len(src) > volumeLen+1 && os.IsPathSeparator(src[len(src)-1]) {
		src = src[:len(src)-1]
	}

	srcInfo, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if srcInfo.Mode()&os.ModeSymlink != 0 {
		return os.RemoveAll(src)
	}

	resolvedSrc, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	resolvedInfo, err := os.Stat(resolvedSrc)
	if err != nil {
		return err
	}
	if cwdInfo, cwdErr := os.Stat("."); cwdErr == nil && os.SameFile(resolvedInfo, cwdInfo) {
		entries, err := os.ReadDir(resolvedSrc)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(resolvedSrc, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	return os.RemoveAll(resolvedSrc)
}

// checkMoveTarget は、移動元 src と移動先 dest の関係を調べ、移動先が
// 移動元と同一実体またはその子孫にある場合はエラーを返す。
// 移動先の実在する最長の先祖までシンボリックリンクを解決してから、
// 祖先を深い方へ順に辿り、移動元と同一の実体にぶつかったら拒否する。
// 解決せずに文字列の親を辿ると、移動先の祖先だけがシンボリックリンクで
// 末尾が未作成の場合（link/new など）に、リンクが指す実体が移動元の内側に
// あることを見落とす。os.Stat がシンボリックリンクを実体へ解決し、大小文字を
// 区別しないファイルシステムでは表記違いのパスも同一実体として返る
// ため、文字列表記の比較では捕捉できない経路も検出できる (#186, #195)。
func checkMoveTarget(src, dest string) error {
	if strings.TrimSpace(dest) == "" {
		return errors.New("ファイル移動先が指定されていません。")
	}
	srcInfo, err := os.Stat(src)
	if err != nil {
		return nil // 読み取り可否の報告は copyMergeWithProgress が行う
	}
	// 相対パスのままでは祖先走査が「.」(作業フォルダ)で止まり、その上位の
	// 実祖先や「..」の先を検査できない。resolveExisting は絶対パス化したうえで
	// 実在する最長の先祖のシンボリックリンクを解決し、未作成の末尾を連結する
	// (zip.go。圧縮先が圧縮元の内側かの判定と同じ実体パスの求め方)。
	realDest := resolveExisting(dest)
	if err := checkMoveAncestors(srcInfo, realDest, src, dest); err != nil {
		return err
	}
	// 実体解決だけでは足りない。コピーは filepath.Join(dest, rel) で書き込み先を
	// 作るため、「src/lnk/../x」のように symlink の後ろに「..」が続くと、Join が
	// 文字列上で畳んだ「src/x」(移動元の内側)に書かれる。一方、実体解決では
	// symlink の先の親になり移動元の外と判定されて、原本ごと削除してしまう。
	// 文字列で畳んだ絶対パスも同じ走査にかけ、どちらかが内側なら拒否する。
	if absDest, err := filepath.Abs(dest); err == nil {
		if err := checkMoveAncestors(srcInfo, absDest, src, dest); err != nil {
			return err
		}
	}
	return nil
}

// checkMoveAncestors は target から祖先を順に辿り、移動元 srcInfo と同一の
// 実体にぶつかったらエラーを返す。target 自身が同一なら「同じです」、
// 祖先が同一なら「内側です」とする。
func checkMoveAncestors(srcInfo os.FileInfo, target, src, dest string) error {
	for cur, first := target, true; ; first = false {
		if info, err := os.Stat(cur); err == nil && os.SameFile(srcInfo, info) {
			if first {
				return fmt.Errorf("ファイル移動元と移動先が同じです: %s → %s", src, dest)
			}
			return fmt.Errorf("ファイル移動先は移動元の内側です: %s → %s", src, dest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil
}

func copyMergeWithProgress(src, dest string, overwrite bool, ctx stdlib.Context) error {
	cbVal := ctx.CommandState("__fileProcessCallback")
	cbFn, hasCb := toFunc(ctx, cbVal)
	ctx.SetCommandState("__fileProcessStop", value.Bool(false))

	srcInfo, err := os.Stat(src)
	if err != nil {
		return fileError("読み込め", src, err)
	}

	if !overwrite {
		// 壊れたsymlinkもコピー先のエントリーとして存在するものとして扱う。
		// os.Stat ではリンク先が無いと存在しないことになり、書き込みが
		// リンクを辿ってリンク先を新規作成してしまう (#405)。
		if _, err := os.Lstat(dest); err == nil {
			return errors.New("ファイルコピー先に同名のファイルまたはフォルダが存在します: " + dest)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fileError("読み込め", dest, err)
		}
	}

	// FIFO・デバイス・ソケットなどの非通常ファイルは、内容を読みに行くと
	// 書き手が現れるまでブロックしたり無限に読み続けたりする可能性がある。
	// ディレクトリ内のエントリーと同じく、読み取り前に明示エラーにする (#406)。
	// os.Stat はシンボリックリンクを辿るため、通常ファイルへのリンクは
	// 従来どおりコピーでき、FIFO等へのリンクはリンク先の種別で弾かれる。
	if !srcInfo.IsDir() && !srcInfo.Mode().IsRegular() {
		return fmt.Errorf("移動できない形式のファイルです: %s", src)
	}

	if !srcInfo.IsDir() {
		data, err := os.ReadFile(src)
		if err != nil {
			return fileError("読み込め", src, err)
		}
		// 指定されたコピー先そのものがsymlinkなら置換する。
		// 親ディレクトリは利用者が指定したパスとして従来どおり辿る (#405)。
		if err := replaceDestSymlink(dest, overwrite); err != nil {
			return fileError("作成でき", dest, err)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return fileError("作成でき", filepath.Dir(dest), err)
		}
		if err := writeFileAtomic(dest, data, 0o644); err != nil {
			return fileError("書き込め", dest, err)
		}
		if hasCb {
			d := value.NewDict()
			d.Set("件数", value.Number(1))
			d.Set("現在", value.Number(1))
			progress := value.DictValue(d)
			ctx.SetSysVar("対象", progress)
			_, _ = ctx.CallFunc(cbFn, []value.Value{progress})
		}
		return nil
	}

	// ディレクトリのマージコピー。空ディレクトリとsymlinkを含む全エントリーを
	// 保つ。列挙やコピーの失敗は呼び出し元へ返し、移動元を削除させない。
	entries, err := listEntries(src)
	if err != nil {
		return fileError("読み込め", src, err)
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return fileError("作成でき", dest, err)
	}
	// 進捗の件数は従来どおり内容を持つエントリー(通常ファイルとsymlink)だけを数える
	total := 0
	for _, e := range entries {
		if !e.mode.IsDir() {
			total++
		}
	}

	done := 0
	for _, e := range entries {
		stopVal := ctx.CommandState("__fileProcessStop")
		if value.ToBool(stopVal) {
			break
		}
		destFile := filepath.Join(dest, e.rel)
		// dest配下の中間要素はsymlinkを辿らない。リンク先であるツリー外へ
		// 書き込んでしまうのを防ぐ (#405)。
		if err := ensureDestParents(dest, e.rel, overwrite); err != nil {
			return err
		}
		switch {
		case e.mode.IsDir():
			// ディレクトリ位置のsymlinkは実ディレクトリへ置換する。
			// 辿ったままにすると配下のファイルがリンク先へ書かれる (#405)。
			if err := replaceDestSymlink(destFile, overwrite); err != nil {
				return fileError("作成でき", destFile, err)
			}
			if err := os.MkdirAll(destFile, 0o755); err != nil {
				return fileError("作成でき", destFile, err)
			}
			continue
		case e.mode&os.ModeSymlink != 0:
			// symlinkはリンク先を辿らず、同じリンク先を持つsymlinkとして作る。
			// リンク先が存在しない壊れたsymlinkもこの経路で保存される。
			// 親ディレクトリは ensureDestParents が実ディレクトリとして準備済み。
			target, err := os.Readlink(e.src)
			if err != nil {
				return fileError("読み込め", e.src, err)
			}
			if overwrite {
				if _, err := os.Lstat(destFile); err == nil {
					if err := os.Remove(destFile); err != nil {
						return fileError("作成でき", destFile, err)
					}
				} else if !errors.Is(err, os.ErrNotExist) {
					return fileError("読み込め", destFile, err)
				}
			}
			if err := os.Symlink(target, destFile); err != nil {
				return fileError("書き込め", destFile, err)
			}
		default:
			if !e.mode.IsRegular() {
				// FIFOやデバイスは読み取りが停止しうるため、扱わないことを明示して
				// 移動元を残す
				return fmt.Errorf("移動できない形式のファイルです: %s", e.src)
			}
			data, err := os.ReadFile(e.src)
			if err != nil {
				return fileError("読み込め", e.src, err)
			}
			// 通常ファイルの上書きでも、既存symlinkはリンク先ではなく
			// コピー先エントリー自体を置換する (#405)。親ディレクトリは
			// ensureDestParents が実ディレクトリとして準備済み。
			if err := replaceDestSymlink(destFile, overwrite); err != nil {
				return fileError("作成でき", destFile, err)
			}
			if err := writeFileAtomic(destFile, data, 0o644); err != nil {
				return fileError("書き込め", destFile, err)
			}
		}
		done++

		if hasCb {
			d := value.NewDict()
			d.Set("件数", value.Number(float64(total)))
			d.Set("現在", value.Number(float64(done)))
			progress := value.DictValue(d)
			ctx.SetSysVar("対象", progress)
			_, _ = ctx.CallFunc(cbFn, []value.Value{progress})
		}
	}
	return nil
}

// replaceDestSymlink は、上書き時にコピー先leafのsymlinkを削除する。
// symlink以外のエントリーは従来の各呼び出し元の処理に委ねる。
// 上書きでないときにsymlinkが存在するのは、コピー先の衝突としてエラーにする。
func replaceDestSymlink(dest string, overwrite bool) error {
	info, err := os.Lstat(dest)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	if !overwrite {
		return errors.New("ファイルコピー先に同名のファイルまたはフォルダが存在します: " + dest)
	}
	return os.Remove(dest)
}

// ensureDestParents は、dest自体を除く中間ディレクトリを安全に準備する。
// コピー先ツリー内のsymlinkは上書き時に実ディレクトリへ置換し、
// リンク先であるツリー外へ書き込まないようにする (#405)。
// dest自体は利用者が明示したコピー先なので、symlinkであっても辿る。
func ensureDestParents(dest, rel string, overwrite bool) error {
	rel = filepath.Clean(rel)
	if rel == "." {
		return nil
	}
	if filepath.IsAbs(rel) ||
		rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("不正なコピー先相対パスです: %s", rel)
	}

	parent := filepath.Dir(rel)
	if parent == "." {
		return nil
	}

	current := dest
	for _, name := range strings.Split(parent, string(filepath.Separator)) {
		if name == "" || name == "." {
			continue
		}
		current = filepath.Join(current, name)

		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(current, 0o755); err != nil {
				return fileError("作成でき", current, err)
			}
			continue
		}
		if err != nil {
			return fileError("読み込め", current, err)
		}

		if info.Mode()&os.ModeSymlink != 0 {
			if !overwrite {
				return errors.New("ファイルコピー先に同名のファイルまたはフォルダが存在します: " + current)
			}
			if err := os.Remove(current); err != nil {
				return fileError("作成でき", current, err)
			}
			if err := os.Mkdir(current, 0o755); err != nil {
				return fileError("作成でき", current, err)
			}
			continue
		}

		if !info.IsDir() {
			return fmt.Errorf("コピー先の中間パスがディレクトリではありません: %s", current)
		}
	}
	return nil
}

func listFiles(_ stdlib.Context, a []value.Value) (value.Value, error) {
	pattern := str(a, 0)
	dir, mask := pattern, ""
	if strings.ContainsAny(filepath.Base(pattern), "*?") {
		dir, mask = filepath.Dir(pattern), filepath.Base(pattern)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return value.Undefined(), fileError("読み込め", dir, err)
	}
	var names []string
	for _, e := range entries {
		if mask != "" {
			if ok, _ := filepath.Match(mask, e.Name()); !ok {
				continue
			}
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	items := make([]value.Value, len(names))
	for i, n := range names {
		items[i] = value.String(n)
	}
	return value.ArrayValue(value.NewArray(items...)), nil
}

func listAllFiles(_ stdlib.Context, a []value.Value) (value.Value, error) {
	pattern := str(a, 0)
	basepath := pattern
	var matchRE *regexp.Regexp

	if strings.Contains(pattern, "*") {
		basepath = filepath.Dir(pattern)
		mask := filepath.Base(pattern)
		// Convert wildcards like *.jpg;*.png into regex
		maskPatterns := strings.Split(mask, ";")
		var reParts []string
		for _, mp := range maskPatterns {
			p := regexp.QuoteMeta(strings.TrimSpace(mp))
			p = strings.ReplaceAll(p, `\*`, `.*`)
			p = strings.ReplaceAll(p, `\?`, `.`)
			reParts = append(reParts, p)
		}
		reStr := "(?i)^(" + strings.Join(reParts, "|") + ")$"
		var err error
		matchRE, err = regexp.Compile(reStr)
		if err != nil {
			matchRE = nil
		}
	}

	var results []string
	err := filepath.Walk(basepath, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if fi.IsDir() {
			return nil
		}
		if matchRE != nil {
			if !matchRE.MatchString(fi.Name()) {
				return nil
			}
		}
		results = append(results, path)
		return nil
	})
	if err != nil {
		return value.Undefined(), fileError("列挙でき", basepath, err)
	}
	sort.Strings(results)

	items := make([]value.Value, len(results))
	for i, r := range results {
		items[i] = value.String(r)
	}
	return value.ArrayValue(value.NewArray(items...)), nil
}

// createShortcut は、Windowsでは.lnkショートカット、macOSではFinderエイリアス、
// それ以外ではシンボリックリンクを作成する。
func createShortcut(_ stdlib.Context, a []value.Value) (value.Value, error) {
	from := str(a, 0)
	to := str(a, 1)
	switch runtime.GOOS {
	case "windows":
		return value.Undefined(), createWindowsShortcut(from, to)
	case "darwin":
		return value.Undefined(), createMacOSAlias(from, to)
	default:
		return value.Undefined(), createSymlink(from, to)
	}
}

// createSymbolicLink はシンボリックリンクを作成する。Windowsでシンボリックリンクの
// 権限が無い場合は、命令が使えるように.lnkショートカットへフォールバックする。
func createSymbolicLink(_ stdlib.Context, a []value.Value) (value.Value, error) {
	from := str(a, 0)
	to := str(a, 1)
	if runtime.GOOS == "windows" {
		return value.Undefined(), createWindowsSymlinkOrShortcut(from, to)
	}
	return value.Undefined(), createSymlink(from, to)
}

// createSymlink は、fromを指すシンボリックリンクをtoに作成する。
// 相対パスで保存先フォルダが異なっても壊れないよう、元ファイルは絶対パスに変換する。
func createSymlink(from, to string) error {
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("シンボリックリンクの元ファイル『%s』の絶対パスを取得できません: %w", from, err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return fmt.Errorf("シンボリックリンクの作成先フォルダ『%s』を作成できません: %w", filepath.Dir(to), err)
	}
	if err := os.Symlink(absFrom, to); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("シンボリックリンクの作成先『%s』に既にファイルまたはフォルダが存在します。", to)
		}
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("シンボリックリンク『%s』を作成できません。権限がありません。", to)
		}
		return fmt.Errorf("シンボリックリンク『%s』を作成できません: %w", to, err)
	}
	return nil
}

// createMacOSAlias は、AppleScript経由でFinderエイリアスを作成する。
func createMacOSAlias(from, to string) error {
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("エイリアスの元ファイル『%s』の絶対パスを取得できません: %w", from, err)
	}
	if _, err := os.Stat(absFrom); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("エイリアスの元ファイル『%s』が見つかりません。", absFrom)
		}
		return fmt.Errorf("エイリアスの元ファイル『%s』を確認できません: %w", absFrom, err)
	}
	absTo, err := filepath.Abs(to)
	if err != nil {
		return fmt.Errorf("エイリアスの作成先『%s』の絶対パスを取得できません: %w", to, err)
	}
	destDir := filepath.Dir(absTo)
	destName := filepath.Base(absTo)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("エイリアスの作成先フォルダ『%s』を作成できません: %w", destDir, err)
	}
	// 既存のファイルを誤って消さないよう、存在する場合はエラーにする。
	if _, err := os.Lstat(absTo); err == nil {
		return fmt.Errorf("エイリアスの作成先『%s』に既にファイルまたはフォルダが存在します。", absTo)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("エイリアスの作成先『%s』を確認できません: %w", absTo, err)
	}
	script := fmt.Sprintf(`tell application "Finder"
	set src to POSIX file %s
	set dstFolder to POSIX file %s
	make new alias file at dstFolder to src with properties {name:%s}
end tell`, appleScriptString(absFrom), appleScriptString(destDir), appleScriptString(destName))
	cmd := exec.Command("osascript", "-")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("エイリアス『%s』を作成できませんでした: %w\n%s", absTo, err, string(out))
	}
	return nil
}

// appleScriptString は、sをAppleScriptの文字列リテラルとして引用符で囲んで返す。
func appleScriptString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '\\' || r == '"' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// createWindowsShortcut は、PowerShell経由でWindows Script Hostを使い.lnkを作成する。
func createWindowsShortcut(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return fmt.Errorf("ショートカットファイルの作成先フォルダ『%s』を作成できません: %w", filepath.Dir(to), err)
	}
	// 既存のファイルを誤って上書きしないよう、存在する場合はエラーにする。
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("ショートカットファイルの作成先『%s』に既にファイルまたはフォルダが存在します。", to)
	}
	// ターゲットは絶対パスにして、ショートカットが動くようにする。
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("ショートカットの元ファイル『%s』の絶対パスを取得できません: %w", from, err)
	}
	script := fmt.Sprintf(
		"$ErrorActionPreference='Stop'; $s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s'); $s.TargetPath='%s'; $s.Save()",
		escapePSSingleQuotes(to),
		escapePSSingleQuotes(absFrom),
	)
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
	if _, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ショートカットファイル『%s』を作成できませんでした: %w", to, err)
	}
	if _, err := os.Stat(to); err != nil {
		return fmt.Errorf("ショートカットファイル『%s』が作成後に見つかりません。", to)
	}
	return nil
}

// escapePSSingleQuotes は、PowerShellの単一引用符文字列用に単一引用符をエスケープする。
func escapePSSingleQuotes(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// createWindowsSymlinkOrShortcut は、Windowsで本物のシンボリックリンクを作成する。
// 権限が無い場合は、一般ユーザーでも使えるよう「to.lnk」のショートカットにフォールバックする。
func createWindowsSymlinkOrShortcut(from, to string) error {
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("シンボリックリンクの元ファイル『%s』の絶対パスを取得できません: %w", from, err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return fmt.Errorf("シンボリックリンクの作成先フォルダ『%s』を作成できません: %w", filepath.Dir(to), err)
	}
	if err := os.Symlink(absFrom, to); err != nil {
		if isWindowsSymlinkPrivilegeError(err) {
			if !strings.EqualFold(filepath.Ext(to), ".lnk") {
				to += ".lnk"
			}
			return createWindowsShortcut(from, to)
		}
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("シンボリックリンクの作成先『%s』に既にファイルまたはフォルダが存在します。", to)
		}
		return fmt.Errorf("シンボリックリンク『%s』を作成できません: %w", to, err)
	}
	return nil
}

// isWindowsSymlinkPrivilegeError は、errがWindowsの「クライアントは必要な特権を保有
// していません」エラーかどうかを返す。
func isWindowsSymlinkPrivilegeError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "privilege") || strings.Contains(msg, "特権")
}

// fileError wraps an OS error in a message that names the file.
func fileError(what, path string, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("ファイル『" + path + "』が見つかりません。")
	}
	if errors.Is(err, os.ErrPermission) {
		return errors.New("ファイル『" + path + "』を" + what + "ません。権限がありません。")
	}
	return errors.New("ファイル『" + path + "』を" + what + "ません。" + err.Error())
}

// str reads an argument as a string.
func str(args []value.Value, i int) string {
	if i < 0 || i >= len(args) {
		return ""
	}
	return value.ToString(args[i])
}

func toFunc(ctx stdlib.Context, v value.Value) (*value.Func, bool) {
	if fn, ok := v.Func(); ok {
		return fn, true
	}
	if v.Kind() == value.KindString {
		fn := ctx.FindFunc(value.ToString(v))
		return fn, fn != nil
	}
	return nil, false
}
