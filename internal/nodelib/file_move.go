package nodelib

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
)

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
		return copySingleFile(src, dest, overwrite, ctx, cbFn, hasCb)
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
		copied, err := copyEntry(e, destFile, overwrite)
		if err != nil {
			return err
		}
		if !copied {
			continue
		}
		done++

		if hasCb {
			reportProgress(ctx, cbFn, total, done)
		}
	}
	return nil
}

// reportProgress はファイルコピー処理の進捗を通知する。進捗の辞書を
// システム変数『対象』へ設定し、コールバック cbFn へも同じ辞書を渡す。
func reportProgress(ctx stdlib.Context, cbFn *value.Func, total, done int) {
	d := value.NewDict()
	d.Set("件数", value.Number(float64(total)))
	d.Set("現在", value.Number(float64(done)))
	progress := value.DictValue(d)
	ctx.SetSysVar("対象", progress)
	_, _ = ctx.CallFunc(cbFn, []value.Value{progress})
}

// copySingleFile は通常ファイル1件を dest へコピーし、進捗を1件中1件で通知する。
func copySingleFile(src, dest string, overwrite bool, ctx stdlib.Context, cbFn *value.Func, hasCb bool) error {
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
		reportProgress(ctx, cbFn, 1, 1)
	}
	return nil
}

// copyEntry はディレクトリコピーの1エントリーを destFile へコピーする。
// 戻り値 copied は進捗の件数に数えるエントリーだったかどうかで、
// ディレクトリは数えない（従来のループで continue していた経路）。
func copyEntry(e moveEntryInfo, destFile string, overwrite bool) (copied bool, err error) {
	switch {
	case e.mode.IsDir():
		// ディレクトリ位置のsymlinkは実ディレクトリへ置換する。
		// 辿ったままにすると配下のファイルがリンク先へ書かれる (#405)。
		if err := replaceDestSymlink(destFile, overwrite); err != nil {
			return false, fileError("作成でき", destFile, err)
		}
		if err := os.MkdirAll(destFile, 0o755); err != nil {
			return false, fileError("作成でき", destFile, err)
		}
		return false, nil
	case e.mode&os.ModeSymlink != 0:
		// symlinkはリンク先を辿らず、同じリンク先を持つsymlinkとして作る。
		// リンク先が存在しない壊れたsymlinkもこの経路で保存される。
		// 親ディレクトリは ensureDestParents が実ディレクトリとして準備済み。
		target, err := os.Readlink(e.src)
		if err != nil {
			return false, fileError("読み込め", e.src, err)
		}
		if overwrite {
			if _, err := os.Lstat(destFile); err == nil {
				if err := os.Remove(destFile); err != nil {
					return false, fileError("作成でき", destFile, err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return false, fileError("読み込め", destFile, err)
			}
		}
		if err := os.Symlink(target, destFile); err != nil {
			return false, fileError("書き込め", destFile, err)
		}
		return true, nil
	default:
		if !e.mode.IsRegular() {
			// FIFOやデバイスは読み取りが停止しうるため、扱わないことを明示して
			// 移動元を残す
			return false, fmt.Errorf("移動できない形式のファイルです: %s", e.src)
		}
		data, err := os.ReadFile(e.src)
		if err != nil {
			return false, fileError("読み込め", e.src, err)
		}
		// 通常ファイルの上書きでも、既存symlinkはリンク先ではなく
		// コピー先エントリー自体を置換する (#405)。親ディレクトリは
		// ensureDestParents が実ディレクトリとして準備済み。
		if err := replaceDestSymlink(destFile, overwrite); err != nil {
			return false, fileError("作成でき", destFile, err)
		}
		if err := writeFileAtomic(destFile, data, 0o644); err != nil {
			return false, fileError("書き込め", destFile, err)
		}
		return true, nil
	}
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
