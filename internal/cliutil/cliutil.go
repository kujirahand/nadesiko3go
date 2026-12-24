// Package cliutil は、gonako・gonako-cui・gonako-gui のCLIで共通する
// 実行・ファイル操作の処理をまとめたパッケージ (Issue #606)。
//
// 依存のないオプション解釈は internal/cliopt に置き、こちらには vm や
// doctest に依存する処理を置く。gonako-cui のバイナリを軽く保つため、
// ここから import するのは軽量CUIでも必要な vm・doctest・bundle 等に限る
// (gogen など重い依存を引き込まないこと)。
package cliutil

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/doctest"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

// RunFile はファイルのプログラムを実行する。ファイル名より後ろの引数は、
// すべてプログラムへの引数として渡す。ファイル名が - なら標準入力から読む。
func RunFile(args []string, stdout, stderr io.Writer, longtimeError bool) error {
	if len(args) == 0 {
		return errors.New("実行するファイルを指定してください")
	}
	host := vm.NewCUIHost(stdout, os.Stdin, args[1:])
	host.Err = stderr
	options := vm.DefaultOptions()
	options.LongtimeError = longtimeError
	if args[0] == "-" {
		code, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("標準入力を読み込めません: %w", err)
		}
		return Finish(vm.RunProgramWithOptions(string(code), "main.nako3", host, options), host)
	}
	return Finish(vm.RunFileWithOptions(args[0], host, options), host)
}

// Finish はプログラムの実行結果を報告する。0以外の終了コードを指定した
// 『終了』は、エラーを表示する代わりにその終了コードでプロセスを終える。
func Finish(err error, host *vm.CUIHost) error {
	if err != nil {
		return err
	}
	if host.Exited && host.ExitCode != 0 {
		os.Exit(host.ExitCode)
	}
	return nil
}

// DefaultOutputName はソースの拡張子を取り除いた名前を返す。梱包する
// ランタイムがWindows向け(.exe)なら .exe を付ける。
func DefaultOutputName(source, runtimePath string) string {
	name := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
	if strings.HasSuffix(runtimePath, ".exe") {
		return name + ".exe"
	}
	return name
}

// AtomicWriteFile は、同じディレクトリに一時ファイルを作って書き込み、
// 内容をディスクへ確実に反映してから、既存ファイルへリネームで置き換える。
// os.WriteFileは既存ファイルを開くときに先に切り詰めるため、ディスク容量
// 不足やプロセスの異常終了で書き込みが途中で失敗すると、元の内容を失った
// まま復元できなくなる。フォーマッターの失敗が入力ファイルそのものを
// 壊してしまうのを避けるため、書き戻しにはこちらを使う。
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // 成功時はRenameで移動済みなので、失敗時だけ消える

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// ExistingDocTestTargets は、既定のDocTest対象のうち存在するものだけを返す。
// 任意のマニュアルのシンボリックリンクが無くても、リポジトリ内のfixtureは
// 引き続き実行できるようにするため。明示的に指定された存在しないパスは、
// これを通さないので doctest.Collect がエラーとして報告する。
func ExistingDocTestTargets(targets []string) []string {
	existing := make([]string, 0, len(targets))
	for _, target := range targets {
		if _, err := os.Stat(target); err == nil || !os.IsNotExist(err) {
			existing = append(existing, target)
		}
	}
	return existing
}

// JSONFlag は --json[=FILE] のカスタムフラグ。
// --json だけなら標準出力、--json=file.json ならファイルに出力。
type JSONFlag struct {
	enabled bool
	file    string // 空文字列なら標準出力
}

// Enabled は --json が指定されたかどうかを返す。
func (f *JSONFlag) Enabled() bool { return f.enabled }

// File は出力先のファイル名を返す。空文字列なら標準出力を意味する。
func (f *JSONFlag) File() string { return f.file }

func (f *JSONFlag) String() string {
	if !f.enabled {
		return ""
	}
	return f.file
}

func (f *JSONFlag) Set(value string) error {
	f.enabled = true
	// --json だけのときは value="true" になるが、これは標準出力を意味する
	if value == "true" || value == "" {
		f.file = ""
	} else {
		f.file = value
	}
	return nil
}

func (f *JSONFlag) IsBoolFlag() bool { return true }

// WriteJSONReport はJSON形式で結果を出力する。file が空文字列なら標準出力、
// そうでなければそのファイルに保存する。tool はレポートの Tool 欄に入れる
// 名前 (gonako / gonako-cui は "gonako-doctest"、gonako-gui は
// "gonako-gui-doctest")。
func WriteJSONReport(stdout io.Writer, file string, tool string, count, passed, failed, skipped int, results []doctest.JSONResult) error {
	if results == nil {
		results = []doctest.JSONResult{}
	}
	report := doctest.JSONReport{
		Tool:    tool,
		Count:   count,
		Passed:  passed,
		Failed:  failed,
		Skipped: skipped,
		Results: results,
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON出力に失敗しました: %w", err)
	}
	if file == "" {
		// 標準出力
		fmt.Fprintln(stdout, string(data))
		return nil
	}
	// ファイルに保存
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return fmt.Errorf("JSONファイルを書き込めません: %w", err)
	}
	return nil
}
