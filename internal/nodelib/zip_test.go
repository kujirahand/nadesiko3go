package nodelib

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"testing"
)

// writeTestZip はテスト用に任意のエントリ名を持つZIPを作る。
func writeTestZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// Issue #194: 宛先を省略（既定値"."）しても全エントリを展開する。
func TestExtractZipDestDot(t *testing.T) {
	dir := t.TempDir()
	writeTestZip(t, filepath.Join(dir, "f.zip"), map[string]string{
		"a.txt":     "hello",
		"sub/b.txt": "world",
	})
	t.Chdir(dir)

	if err := extractZip("f.zip", "."); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", filepath.Join("sub", "b.txt")} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s が展開されていません: %v", name, err)
		}
	}
}

// Zip Slip対策が維持されていること（".."を含むエントリは拒否し、
// 安全なエントリだけを展開した上でエラーを返す）。
func TestExtractZipZipSlip(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	writeTestZip(t, filepath.Join(dir, "f.zip"), map[string]string{
		"../evil.txt":         "evil",
		"sub/../../evil2.txt": "evil2",
		"ok/good.txt":         "good",
	})

	if err := extractZip(filepath.Join(dir, "f.zip"), dest); err == nil {
		t.Error("範囲外エントリを含むのにエラーになりませんでした")
	} else {
		// リンク経由ではないので、理由の分類が「外へ出る」側になっていること
		if !strings.Contains(err.Error(), "展開先の外へ出る") {
			t.Errorf("エラー文言に「展開先の外へ出る」が含まれません: %v", err)
		}
		if strings.Contains(err.Error(), "シンボリックリンク経由") {
			t.Errorf("リンク経由でないのにエラー文言に分類が含まれます: %v", err)
		}
	}
	for _, name := range []string{"evil.txt", "evil2.txt"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("展開先の外に書き込まれました: %s", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "ok", "good.txt")); err != nil {
		t.Errorf("通常エントリが展開されていません: %v", err)
	}
}

// Issue #185: 展開先の既存シンボリックリンク経由で外へ書き込ませない。
func TestExtractZipSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シンボリックリンクの作成に権限が必要なため")
	}
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	dest := filepath.Join(dir, "dest")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 展開先の外を指す既存リンクと、既存ファイルを指すリンクを置く
	if err := os.Symlink(outside, filepath.Join(dest, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "keep.txt"), filepath.Join(dest, "victim.txt")); err != nil {
		t.Fatal(err)
	}
	// 存在しないファイルを指す壊れたリンク（dangling）も置く。
	// StatではなくLstatで検査しているので、リンク先が無くても拒否できる。
	if err := os.Symlink(filepath.Join(outside, "nonexistent.txt"), filepath.Join(dest, "broken.txt")); err != nil {
		t.Fatal(err)
	}
	writeTestZip(t, filepath.Join(dir, "f.zip"), map[string]string{
		"link/pwn.txt": "pwn",
		"link/sub/":    "", // ディレクトリエントリが既存リンクに当たるケース
		"victim.txt":   "overwritten",
		"broken.txt":   "dangling",
		"ok.txt":       "ok",
	})

	if err := extractZip(filepath.Join(dir, "f.zip"), dest); err == nil {
		t.Error("リンク経由エントリを含むのにエラーになりませんでした")
	} else {
		// 「外へ出る」ではなく「リンク経由」として分類されていること
		if !strings.Contains(err.Error(), "シンボリックリンク経由") {
			t.Errorf("エラー文言に「シンボリックリンク経由」が含まれません: %v", err)
		}
	}
	if _, err := os.Lstat(filepath.Join(outside, "pwn.txt")); !os.IsNotExist(err) {
		t.Error("シンボリックリンク経由で展開先の外に書き込まれました")
	}
	if _, err := os.Lstat(filepath.Join(outside, "sub")); !os.IsNotExist(err) {
		t.Error("シンボリックリンク経由で展開先の外にフォルダが作られました")
	}
	if _, err := os.Lstat(filepath.Join(outside, "nonexistent.txt")); !os.IsNotExist(err) {
		t.Error("壊れたリンクの先に書き込まれました")
	}
	if body, err := os.ReadFile(filepath.Join(outside, "keep.txt")); err != nil || string(body) != "keep" {
		t.Errorf("リンク先の既存ファイルが上書きされました: %q err=%v", body, err)
	}
	if body, err := os.ReadFile(filepath.Join(dest, "ok.txt")); err != nil || string(body) != "ok" {
		t.Errorf("通常エントリが展開されていません: %q err=%v", body, err)
	}
}

// 展開先自身がシンボリックリンクでも、リンク先の内側へ正しく展開する。
func TestExtractZipDestSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シンボリックリンクの作成に権限が必要なため")
	}
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	link := filepath.Join(dir, "destlink")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	writeTestZip(t, filepath.Join(dir, "f.zip"), map[string]string{"a.txt": "hello"})

	if err := extractZip(filepath.Join(dir, "f.zip"), link); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(filepath.Join(real, "a.txt")); err != nil || string(body) != "hello" {
		t.Errorf("リンク先へ展開されていません: %q err=%v", body, err)
	}
}

// 展開先の**内側**を指す無害なシンボリックリンクは os.Root により
// 透過的に辿れる（Issue #261 の os.Root 移行による改善）。
func TestExtractZipInsideSymlinkFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シンボリックリンクの作成に権限が必要なため")
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	if err := os.MkdirAll(filepath.Join(dest, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	// dest/inlink -> inside （内側を指す無害な相対リンク）
	// os.Root は絶対パスを指すシンボリックリンクを拒否するため、相対パスで張る
	if err := os.Symlink("inside", filepath.Join(dest, "inlink")); err != nil {
		t.Fatal(err)
	}
	writeTestZip(t, filepath.Join(dir, "f.zip"), map[string]string{
		"inlink/a.txt": "hello",
		"ok.txt":       "ok",
	})

	err := extractZip(filepath.Join(dir, "f.zip"), dest)
	if err != nil {
		t.Fatalf("内側を指すリンク経由のエントリが拒否された: %v", err)
	}
	// inlink/a.txt は dest/inside/a.txt に展開されるはず
	if body, err := os.ReadFile(filepath.Join(dest, "inside", "a.txt")); err != nil || string(body) != "hello" {
		t.Errorf("リンク経由で展開されませんでした: %q err=%v", body, err)
	}
	if body, err := os.ReadFile(filepath.Join(dest, "ok.txt")); err != nil || string(body) != "ok" {
		t.Errorf("通常エントリが展開されていません: %q err=%v", body, err)
	}
}

// 大量の不正エントリを持つZIPでもエラー文言が巨大化しないこと
// （表示は先頭5件し、残りは「他N件」にまとめる）。
func TestExtractZipManyRejectedLimited(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	entries := make(map[string]string)
	for i := 0; i < 8; i++ {
		entries[fmt.Sprintf("../evil%02d.txt", i)] = "evil"
	}
	writeTestZip(t, filepath.Join(dir, "f.zip"), entries)

	err := extractZip(filepath.Join(dir, "f.zip"), dest)
	if err == nil {
		t.Fatal("範囲外エントリを含むのにエラーになりませんでした")
	}
	msg := err.Error()
	if !strings.Contains(msg, "8件") {
		t.Errorf("拒否件数が8件として報告されません: %v", err)
	}
	if !strings.Contains(msg, "他3件") {
		t.Errorf("先頭5件を超えた分が「他N件」に集約されません: %v", err)
	}
	// 表示は先頭5件のはず（mapの列挙順に依存しない検証として
	// 名前中出现数を数える）
	if n := strings.Count(msg, "evil"); n != 5 {
		t.Errorf("表示されるエントリ名が5件ではありません(出現%d件): %v", n, err)
	}
}

// Issue #189: 圧縮の入出力が同じ実体なら拒否し、元データを残す。
func TestCreateZipSameFile(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("zip payload")
	src := filepath.Join(dir, "f.zip")
	if err := os.WriteFile(src, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := createZip(src, src); err == nil {
		t.Error("入出力が同じファイルでもエラーになりませんでした")
	}
	if got, err := os.ReadFile(src); err != nil || string(got) != string(payload) {
		t.Errorf("元データが失われました: %q err=%v", got, err)
	}

	// 表記違いの同一実体を拒否する検査。filepath.Joinは内部でCleanするため、
	// 「dir/sub/../f.zip」は「dir/f.zip」に正規化され意味がない。
	// カレントを移動し、Cleanされない生の文字列「./f.zip」で渡す。
	t.Chdir(dir)
	if err := createZip(src, "./f.zip"); err == nil {
		t.Error("表記違い（./f.zip）の同一ファイルでもエラーになりませんでした")
	}
	if got, err := os.ReadFile(src); err != nil || string(got) != string(payload) {
		t.Errorf("元データが失われました: %q err=%v", got, err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link.zip")
		if err := os.Symlink(src, link); err != nil {
			t.Fatal(err)
		}
		if err := createZip(src, link); err == nil {
			t.Error("シンボリックリンク経由の同一実体でもエラーになりませんでした")
		}
	}
}

// 出力が入力フォルダの内側にあると、作成中のZIP自身を梱包するため拒否する。
func TestCreateZipDestInsideSrc(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "zsrc")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := createZip(srcDir, filepath.Join(srcDir, "x.zip")); err == nil {
		t.Error("圧縮先が圧縮元フォルダの内側でもエラーになりませんでした")
	}
}

// closeErrorOutput は書き込みをバッファへ溜め、Close が指定エラーを返す
// フェイク出力先 (Issue #330 の最終 close 失敗の注入用)。
type closeErrorOutput struct {
	bytes.Buffer
	closeErr error
	closeN   int
}

func (out *closeErrorOutput) Close() error {
	out.closeN++
	return out.closeErr
}

// centralDirectoryErrorOutput は中央ディレクトリのシグネチャ
// (PK\x01\x02) を含む書き込みだけを失敗させるフェイク出力先。
// archive/zip は出力先を bufio で包むため、書き込みの区切りは一定でない。
// 先頭一致ではなく含むかどうかで判定し、区切りに依存しないようにする。
//
// 失敗が zw.Close() 由来になる前提: テスト入力は小さな1ファイルで、
// ZIP 全体が bufio のバッファ (4096バイト) に収まる。そのため基底への
// 書き込みは zw.Close() の flush による1回だけで、中央ディレクトリも
// その中に含まれる (書き込み回数もテストで固定する)。
// 入力を大きく変える場合は、この前提が崩れていないか再確認すること。
type centralDirectoryErrorOutput struct {
	bytes.Buffer
	err    error
	closeN int
	writeN int
}

func (out *centralDirectoryErrorOutput) Write(p []byte) (int, error) {
	out.writeN++
	if bytes.Contains(p, []byte("PK\x01\x02")) {
		return 0, out.err
	}
	return out.Buffer.Write(p)
}

func (out *centralDirectoryErrorOutput) Close() error {
	out.closeN++
	return nil
}

// makeZipInput は圧縮元になる小さなファイルを1つ作り、そのパスを返す。
func makeZipInput(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "input.txt")
	if err := os.WriteFile(src, []byte("ZIPのテスト内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	return src
}

// Issue #330: /dev/full への圧縮は、最終書き込みの失敗を成功と報告しない。
func TestCreateZipDevFullReturnsError(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/dev/full を利用する Linux 固有のテスト")
	}
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skipf("/dev/full がないためスキップ: %v", err)
	}
	err := createZip(makeZipInput(t), "/dev/full")
	if err == nil {
		t.Fatal("createZip(/dev/full) が成功を返しました")
	}
	// os.Create 自体の失敗など別原因のエラーで合格しないよう、
	// 書き込みの容量不足 (ENOSPC) が含まれることまで確認する。
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("エラーに ENOSPC が含まれません: %v", err)
	}
	// 特殊ファイルは削除も置換もしない (#424)。
	info, err := os.Lstat("/dev/full")
	if err != nil {
		t.Fatalf("/dev/full が消えました: %v", err)
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		t.Fatalf("/dev/full がキャラクタデバイスではなくなりました: %v", info.Mode())
	}
}

// Issue #424: シンボリックリンク経由の /dev/full も直接書き込みで ENOSPC になり、
// リンクもデバイスも残り、リンクの隣に一時ファイルの残骸がない。
func TestCreateZipSymlinkToDevFull(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/dev/full を利用する Linux 固有のテスト")
	}
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skipf("/dev/full がないためスキップ: %v", err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "full.zip")
	if err := os.Symlink("/dev/full", link); err != nil {
		t.Fatal(err)
	}
	err := createZip(makeZipInput(t), link)
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("ENOSPC が返りません: %v", err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("リンクが残っていません: %v %v", info, err)
	}
	if info, err := os.Stat("/dev/full"); err != nil || info.Mode()&os.ModeCharDevice == 0 {
		t.Fatalf("/dev/full がキャラクタデバイスではありません: %v %v", info, err)
	}
	assertDirNames(t, dir, []string{"full.zip"})
}

// assertDirNames はディレクトリ直下の名前一覧 (残骸の有無) を検証する。
func assertDirNames(t *testing.T, dir string, want []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(entries))
	for _, e := range entries {
		got = append(got, e.Name())
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("ディレクトリの内容が想定と違います: got=%v want=%v", got, want)
	}
}

// makeFailingZipSrc は圧縮が途中で失敗するフォルダを作る。
// 壊れたシンボリックリンクを置くと Walk 中の os.Open が ErrNotExist で失敗し、
// root でも確実に、途中まで書いた状態を再現できる。
func makeFailingZipSrc(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("シンボリックリンクの作成に権限が必要なため")
	}
	srcDir := filepath.Join(t.TempDir(), "zsrc")
	writeTextFile(t, filepath.Join(srcDir, "a.txt"), "hello")
	if err := os.Symlink(filepath.Join(srcDir, "nonexistent.txt"), filepath.Join(srcDir, "z-broken.txt")); err != nil {
		t.Fatal(err)
	}
	return srcDir
}

// makeOkZipSrc は圧縮に成功する小さなフォルダを作る。
func makeOkZipSrc(t *testing.T) string {
	t.Helper()
	srcDir := filepath.Join(t.TempDir(), "zsrc")
	writeTextFile(t, filepath.Join(srcDir, "a.txt"), "new content")
	return srcDir
}

// readZipEntry はZIPから指定エントリの内容を読む。
func readZipEntry(t *testing.T, zipPath, name string) string {
	t.Helper()
	data, err := zipReadEntry(zipPath, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Issue #424: 失敗しても dst は作られず、一時ファイルも残らない。
func TestCreateZipFailureLeavesNothing(t *testing.T) {
	srcDir := makeFailingZipSrc(t)
	outDir := t.TempDir()
	dst := filepath.Join(outDir, "out.zip")
	err := createZip(srcDir, dst)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("壊れたリンクの失敗が返りません: %v", err)
	}
	assertDirNames(t, outDir, nil)
}

// Issue #424: 失敗しても既存の正常な ZIP は無傷で、残骸もない。
func TestCreateZipFailureKeepsExistingZip(t *testing.T) {
	srcDir := makeFailingZipSrc(t)
	outDir := t.TempDir()
	dst := filepath.Join(outDir, "out.zip")
	writeTestZip(t, dst, map[string]string{"old.txt": "old"})
	before, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := createZip(srcDir, dst); err == nil {
		t.Fatal("失敗するはずの圧縮が成功しました")
	}
	after, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("既存の ZIP が変わりました: err=%v", err)
	}
	assertDirNames(t, outDir, []string{"out.zip"})
}

// Issue #424: 失敗時に symlink→通常ファイルのリンクも実体も無傷。
func TestCreateZipFailureKeepsSymlinkAndTarget(t *testing.T) {
	srcDir := makeFailingZipSrc(t)
	outDir := t.TempDir()
	real := filepath.Join(outDir, "real.zip")
	link := filepath.Join(outDir, "link.zip")
	writeTestZip(t, real, map[string]string{"old.txt": "old"})
	if err := os.Symlink("real.zip", link); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	if err := createZip(srcDir, link); err == nil {
		t.Fatal("失敗するはずの圧縮が成功しました")
	}
	after, err := os.ReadFile(real)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("リンク先の実体が変わりました: err=%v", err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("リンクが失われました: %v %v", info, err)
	}
	assertDirNames(t, outDir, []string{"link.zip", "real.zip"})
}

// Issue #424: 新規作成の成功。中身が読め、モードは os.Create と同じ (umask 非依存)。
func TestCreateZipNewFileMode(t *testing.T) {
	srcDir := makeOkZipSrc(t)
	outDir := t.TempDir()
	dst := filepath.Join(outDir, "out.zip")
	if err := createZip(srcDir, dst); err != nil {
		t.Fatal(err)
	}
	if got := readZipEntry(t, dst, "zsrc/a.txt"); got != "new content" {
		t.Fatalf("中身 = %q", got)
	}
	control := filepath.Join(outDir, "control")
	f, err := os.Create(control)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	want, err := os.Stat(control)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode() != want.Mode() {
		t.Errorf("モード = %v, want %v", got.Mode(), want.Mode())
	}
	assertDirNames(t, outDir, []string{"out.zip", "control"})
}

// Issue #424: 既存ファイルの上書きは内容が新しくなり、モードを保つ。
func TestCreateZipOverwriteKeepsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ではパーミッションビットが一致しないため")
	}
	srcDir := makeOkZipSrc(t)
	outDir := t.TempDir()
	dst := filepath.Join(outDir, "out.zip")
	writeTestZip(t, dst, map[string]string{"old.txt": "old"})
	if err := os.Chmod(dst, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := createZip(srcDir, dst); err != nil {
		t.Fatal(err)
	}
	assertZipEntries(t, dst, []string{"zsrc/", "zsrc/a.txt"})
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Errorf("モード = %v, want 0640", info.Mode().Perm())
	}
	assertDirNames(t, outDir, []string{"out.zip"})
}

// Issue #424: dst がシンボリックリンクならリンクを維持し、実体を更新する。
func TestCreateZipSymlinkDestFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シンボリックリンクの作成に権限が必要なため")
	}
	srcDir := makeOkZipSrc(t)
	outDir := t.TempDir()
	real := filepath.Join(outDir, "real.zip")
	link := filepath.Join(outDir, "link.zip")
	writeTestZip(t, real, map[string]string{"old.txt": "old"})
	if err := os.Symlink("real.zip", link); err != nil {
		t.Fatal(err)
	}
	if err := createZip(srcDir, link); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("リンクが維持されていません: %v %v", info, err)
	}
	assertZipEntries(t, real, []string{"zsrc/", "zsrc/a.txt"})
	assertDirNames(t, outDir, []string{"link.zip", "real.zip"})
}

// Issue #424: 圧縮元の内側に置いた「外部の実体」へのリンクを出力先にしても成功し、
// リンクは維持され、一時ファイルがエントリに入らない。
func TestCreateZipSymlinkInsideSrcToOutside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シンボリックリンクの作成に権限が必要なため")
	}
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	outside := filepath.Join(t.TempDir(), "real.zip")
	writeTextFile(t, filepath.Join(srcDir, "a.txt"), "A")
	writeTestZip(t, outside, map[string]string{"old.txt": "old"})
	link := filepath.Join(srcDir, "link.zip")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := createZip(srcDir, link); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("リンクが維持されていません: %v %v", info, err)
	}
	for _, name := range zipEntryNames(t, outside) {
		if strings.Contains(name, ".gonako-zip-") {
			t.Errorf("一時ファイルがエントリに入っています: %s", name)
		}
	}
	assertZipEntries(t, outside, []string{"src/", "src/a.txt"})
}

// Issue #424: 兄弟に出力しても一時ファイルがエントリに入らない。
func TestCreateZipSiblingOutputNoTempEntry(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	writeTextFile(t, filepath.Join(srcDir, "a.txt"), "A")
	dst := filepath.Join(root, "out.zip")
	if err := createZip(srcDir, dst); err != nil {
		t.Fatal(err)
	}
	for _, name := range zipEntryNames(t, dst) {
		if strings.Contains(name, ".gonako-zip-") {
			t.Errorf("一時ファイルがエントリに入っています: %s", name)
		}
	}
	assertZipEntries(t, dst, []string{"src/", "src/a.txt"})
	assertDirNames(t, root, []string{"src", "out.zip"})
}

// Issue #424: 壊れたシンボリックリンクはリンク自体が通常ファイルに置き換わる。
func TestCreateZipBrokenSymlinkDestReplaced(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シンボリックリンクの作成に権限が必要なため")
	}
	srcDir := makeOkZipSrc(t)
	outDir := t.TempDir()
	link := filepath.Join(outDir, "link.zip")
	missing := filepath.Join(outDir, "missing.zip")
	if err := os.Symlink(missing, link); err != nil {
		t.Fatal(err)
	}
	if err := createZip(srcDir, link); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("通常ファイルになっていません: %v %v", info, err)
	}
	if _, err := os.Lstat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("リンク先が作られました: %v", err)
	}
	assertZipEntries(t, link, []string{"zsrc/", "zsrc/a.txt"})
	assertDirNames(t, outDir, []string{"link.zip"})
}

// Issue #424: 書き込み不可の既存ファイルはエラーで無傷 (現行の os.Create と同じ結果)。
func TestCreateZipReadOnlyDestRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ではパーミッションの扱いが異なるため")
	}
	if os.Geteuid() == 0 {
		t.Skip("root は書き込み不可ファイルにも書けるため")
	}
	srcDir := makeOkZipSrc(t)
	outDir := t.TempDir()
	dst := filepath.Join(outDir, "out.zip")
	writeTestZip(t, dst, map[string]string{"old.txt": "old"})
	if err := os.Chmod(dst, 0o444); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := createZip(srcDir, dst); err == nil {
		t.Fatal("読み取り専用ファイルへの圧縮が成功しました")
	}
	after, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("既存の ZIP が変わりました: err=%v", err)
	}
	assertDirNames(t, outDir, []string{"out.zip"})
}

// Issue #424: dst がディレクトリ (symlink→ディレクトリを含む) ならエラーで何も作らない。
func TestCreateZipDestDirectoryRejected(t *testing.T) {
	srcDir := makeOkZipSrc(t)
	outDir := t.TempDir()
	dir := filepath.Join(outDir, "dir")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := []string{"dir"}
	if err := createZip(srcDir, dir); err == nil || !strings.Contains(err.Error(), "圧縮先がフォルダです") {
		t.Fatalf("フォルダ指定のエラーが想定と違います: %v", err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(outDir, "dirlink")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		want = append(want, "dirlink")
		if err := createZip(srcDir, link); err == nil || !strings.Contains(err.Error(), "圧縮先がフォルダです") {
			t.Fatalf("フォルダへのリンクのエラーが想定と違います: %v", err)
		}
	}
	assertDirNames(t, outDir, want)
	assertDirNames(t, dir, nil)
}

// Issue #424: dst の親が存在しなければ ErrNotExist で、文面に dst を含む。
func TestCreateZipDestParentMissing(t *testing.T) {
	srcDir := makeOkZipSrc(t)
	dst := filepath.Join(t.TempDir(), "nope", "out.zip")
	err := createZip(srcDir, dst)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ErrNotExist が返りません: %v", err)
	}
	if !strings.Contains(err.Error(), dst) {
		t.Errorf("エラー文面に圧縮先が含まれません: %v", err)
	}
}

// Issue #330: 出力先の Close 失敗が writeZip のエラーとして返る。
func TestWriteZipReturnsOutputCloseError(t *testing.T) {
	src := makeZipInput(t)
	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	want := errors.New("出力 close 失敗")
	out := &closeErrorOutput{closeErr: want}

	err = writeZip(src, srcInfo, out)
	if !errors.Is(err, want) {
		t.Fatalf("Close エラーが返りません: %v", err)
	}
	if out.closeN != 1 {
		t.Fatalf("Close 呼出回数 = %d, want 1", out.closeN)
	}
}

// Issue #330: zip.Writer の Close (中央ディレクトリ書き込み) の失敗が返る。
func TestWriteZipReturnsZipWriterCloseError(t *testing.T) {
	src := makeZipInput(t)
	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	want := errors.New("中央ディレクトリ書込み失敗")
	out := &centralDirectoryErrorOutput{err: want}

	err = writeZip(src, srcInfo, out)
	if !errors.Is(err, want) {
		t.Fatalf("zip.Writer.Close のエラーが返りません: %v", err)
	}
	if out.closeN != 1 {
		t.Fatalf("Close 呼出回数 = %d, want 1", out.closeN)
	}
	// 基底への書き込みが flush の1回だけであること (フェイクの前提) も固定する。
	if out.writeN != 1 {
		t.Fatalf("Write 呼出回数 = %d, want 1", out.writeN)
	}
}

// Issue #330: walk の失敗と出力 Close の失敗が同時に起きても、
// 両方のエラーが返り、Close は必ず呼ばれる。
func TestWriteZipJoinsWalkAndCloseErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("シンボリックリンクの作成に権限が必要なため")
	}
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "zsrc")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 壊れたシンボリックリンクを置くと、Walk 中の os.Open が失敗する。
	if err := os.Symlink(filepath.Join(dir, "nonexistent.txt"), filepath.Join(srcDir, "broken.txt")); err != nil {
		t.Fatal(err)
	}
	srcInfo, err := os.Stat(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	want := errors.New("出力 close 失敗")
	out := &closeErrorOutput{closeErr: want}

	err = writeZip(srcDir, srcInfo, out)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("walk のエラー (存在しないファイル) が返りません: %v", err)
	}
	if !errors.Is(err, want) {
		t.Fatalf("Close エラーが返りません: %v", err)
	}
	if out.closeN != 1 {
		t.Fatalf("Close 呼出回数 = %d, want 1", out.closeN)
	}
}

// Issue #330: フォルダ圧縮 (baseDir 経由) でも出力 Close の失敗が返る。
func TestWriteZipDirReturnsOutputCloseError(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "zsrc")
	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "sub", "b.txt"), []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcInfo, err := os.Stat(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	want := errors.New("出力 close 失敗")
	out := &closeErrorOutput{closeErr: want}

	err = writeZip(srcDir, srcInfo, out)
	if !errors.Is(err, want) {
		t.Fatalf("Close エラーが返りません: %v", err)
	}
	if out.closeN != 1 {
		t.Fatalf("Close 呼出回数 = %d, want 1", out.closeN)
	}
}

// writeZip の正常系: 書き出した ZIP を読み戻して内容が一致する。
func TestWriteZipRoundTrip(t *testing.T) {
	src := makeZipInput(t)
	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	out := &closeErrorOutput{}
	if err := writeZip(src, srcInfo, out); err != nil {
		t.Fatal(err)
	}
	if out.closeN != 1 {
		t.Fatalf("Close 呼出回数 = %d, want 1", out.closeN)
	}
	r, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.File) != 1 || r.File[0].Name != "input.txt" {
		t.Fatalf("エントリが想定と違います: %v", r.File)
	}
	rc, err := r.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	body, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ZIPのテスト内容" {
		t.Errorf("読み戻した内容 = %q, want %q", body, "ZIPのテスト内容")
	}
}

// 通常の圧縮→解凍の往復が維持されていること。
func TestZipRoundTrip(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "zsrc")
	dest := filepath.Join(dir, "dest")
	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "sub", "b.txt"), []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(dir, "out.zip")
	if err := createZip(srcDir, zipPath); err != nil {
		t.Fatal(err)
	}
	if err := extractZip(zipPath, dest); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		filepath.Join("zsrc", "a.txt"):        "hello",
		filepath.Join("zsrc", "sub", "b.txt"): "world",
	} {
		if got, err := os.ReadFile(filepath.Join(dest, name)); err != nil || string(got) != want {
			t.Errorf("%s = %q, want %q (err=%v)", name, got, want, err)
		}
	}
}

// zipEntryNames はZIP内のエントリ名一覧を返す。
func zipEntryNames(t *testing.T, path string) []string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	names := make([]string, 0, len(r.File))
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	sort.Strings(names)
	return names
}

func writeTextFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertZipEntries(t *testing.T, zipPath string, want []string) {
	t.Helper()
	got := zipEntryNames(t, zipPath)
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatalf("エントリ数が違います: got=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("エントリが違います: got=%v want=%v", got, want)
		}
	}
}

// Issue #563: ワイルドカードでマッチしたファイルとフォルダ（再帰）を圧縮できる。
func TestCreateZipWildcard(t *testing.T) {
	dir := t.TempDir()
	writeTextFile(t, filepath.Join(dir, "a.txt"), "A")
	writeTextFile(t, filepath.Join(dir, "b.log"), "B")
	writeTextFile(t, filepath.Join(dir, "sub", "c.txt"), "C")
	dst := filepath.Join(t.TempDir(), "out.zip")

	if err := createZipFromSources([]string{filepath.Join(dir, "*")}, dst); err != nil {
		t.Fatal(err)
	}
	assertZipEntries(t, dst, []string{"a.txt", "b.log", "sub/", "sub/c.txt"})
}

// Issue #563: ワイルドカードにマッチしなければエラーにする。
func TestCreateZipWildcardNoMatch(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(t.TempDir(), "out.zip")
	err := createZipFromSources([]string{filepath.Join(dir, "*.xyz")}, dst)
	if err == nil {
		t.Fatal("マッチなしで成功を返しました")
	}
	if !strings.Contains(err.Error(), "*.xyz") {
		t.Fatalf("エラーに対象パターンが含まれていません: %v", err)
	}
}

// Issue #563: 複数ファイルの配列は共通フォルダからの相対パスで格納する。
func TestCreateZipArrayCommonBase(t *testing.T) {
	root := t.TempDir()
	f1 := filepath.Join(root, "b", "f1.txt")
	f2 := filepath.Join(root, "c", "f2.txt")
	writeTextFile(t, f1, "1")
	writeTextFile(t, f2, "2")
	dst := filepath.Join(t.TempDir(), "out.zip")

	if err := createZipFromSources([]string{f1, f2}, dst); err != nil {
		t.Fatal(err)
	}
	assertZipEntries(t, dst, []string{"b/f1.txt", "c/f2.txt"})
}

// Issue #563: 配列にフォルダとファイルを混ぜられる（フォルダは再帰）。
func TestCreateZipArrayDirAndFile(t *testing.T) {
	root := t.TempDir()
	writeTextFile(t, filepath.Join(root, "d", "in.txt"), "in")
	writeTextFile(t, filepath.Join(root, "top.txt"), "top")
	dst := filepath.Join(t.TempDir(), "out.zip")

	if err := createZipFromSources([]string{filepath.Join(root, "d"), filepath.Join(root, "top.txt")}, dst); err != nil {
		t.Fatal(err)
	}
	assertZipEntries(t, dst, []string{"d/", "d/in.txt", "top.txt"})
}

// Issue #563: ワイルドカードにマッチした既存の出力ZIP自身は黙って除外する。
func TestCreateZipWildcardExcludesDestination(t *testing.T) {
	dir := t.TempDir()
	writeTextFile(t, filepath.Join(dir, "a.txt"), "A")
	dst := filepath.Join(dir, "backup.zip")
	// 1回目で dst が作られ、2回目のワイルドカードに dst 自身がマッチする状況を作る。
	if err := createZipFromSources([]string{filepath.Join(dir, "*")}, dst); err != nil {
		t.Fatal(err)
	}
	if err := createZipFromSources([]string{filepath.Join(dir, "*")}, dst); err != nil {
		t.Fatal(err)
	}
	assertZipEntries(t, dst, []string{"a.txt"})
}

// Issue #563: 重複した対象は1回だけ格納する。
func TestCreateZipDuplicateSources(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	writeTextFile(t, f, "A")
	dst := filepath.Join(t.TempDir(), "out.zip")
	if err := createZipFromSources([]string{f, f}, dst); err != nil {
		t.Fatal(err)
	}
	assertZipEntries(t, dst, []string{"a.txt"})
}

// Issue #563: 配列でも圧縮先が対象フォルダの内側ならエラーにする。
func TestCreateZipArrayDestInsideDir(t *testing.T) {
	root := t.TempDir()
	writeTextFile(t, filepath.Join(root, "d", "in.txt"), "in")
	writeTextFile(t, filepath.Join(root, "top.txt"), "top")
	dst := filepath.Join(root, "d", "out.zip")
	if err := createZipFromSources([]string{filepath.Join(root, "d"), filepath.Join(root, "top.txt")}, dst); err == nil {
		t.Fatal("対象フォルダ内側への圧縮が成功を返しました")
	}
}

// Issue #563: フォルダとその中身が重なって指定されてもエントリは二重登録しない。
func TestCreateZipOverlappingSources(t *testing.T) {
	root := t.TempDir()
	writeTextFile(t, filepath.Join(root, "d", "in.txt"), "in")
	dst := filepath.Join(t.TempDir(), "out.zip")
	if err := createZipFromSources([]string{filepath.Join(root, "d"), filepath.Join(root, "d", "in.txt")}, dst); err != nil {
		t.Fatal(err)
	}
	assertZipEntries(t, dst, []string{"d/", "d/in.txt"})
}

// Issue #563: メタ文字を含む名前の実在ファイルはワイルドカードではなく単一ファイルとして扱う。
func TestCreateZipLiteralMetaFilename(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "report[1].txt")
	writeTextFile(t, f, "data")
	if err := createZip(f, ""); err != nil {
		t.Fatal(err)
	}
	assertZipEntries(t, f+".zip", []string{"report[1].txt"})
}

// Issue #563: ワイルドカード指定時の既定の出力名。
func TestZipGlobDefaultDestination(t *testing.T) {
	cases := map[string]string{
		"photos.2024/*": "photos.2024.zip",
		"dir/file*":     "dir.zip",
		"dir/*.txt":     "dir.zip",
		"*.txt":         "archive.zip",
	}
	for pattern, want := range cases {
		if got := zipGlobDefaultDestination(pattern); got != want {
			t.Errorf("zipGlobDefaultDestination(%q) = %q, want %q", pattern, got, want)
		}
	}
}

// Issue #563: 配列の共通フォルダがルートのときは既定の出力先を決めずエラーにする。
func TestCreateZipArrayRootCommonNeedsDest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("パスの前提がUnix系のため")
	}
	f1 := filepath.Join(t.TempDir(), "a.txt")
	writeTextFile(t, f1, "1")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	f2 := filepath.Join(home, "zip563-root-test.txt")
	writeTextFile(t, f2, "2")
	defer os.Remove(f2)
	err = createZipFromSources([]string{f1, f2}, "")
	if err == nil || !strings.Contains(err.Error(), "圧縮先を指定してください") {
		t.Fatalf("共通フォルダがルートの場合のエラーが想定と違います: %v", err)
	}
}
