package nodelib

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/stdlib"
	"github.com/kujirahand/nadesiko3go/internal/value"
	"golang.org/x/text/encoding/japanese"
)

// osCommands adds the commands that talk to the operating system and to the
// person running the program.
func osCommands(m map[string]stdlib.Command) {
	// --- 標準入出力 ---

	m["尋"] = stdlib.Command{Josi: [][]string{{"と", "を"}}, Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
		if dialogs, ok := ctx.(stdlib.DialogContext); ok {
			answer, accepted, supported, err := dialogs.ShowDialog("prompt", str(a, 0))
			if err != nil {
				return value.Undefined(), err
			}
			if supported {
				if !accepted {
					return promptCancelValue(ctx), nil
				}
				return promptValue(answer), nil
			}
		}
		// プロンプトは改行しない。入力が同じ行に続くため。
		if prompt := str(a, 0); prompt != "" {
			ctx.Write(prompt)
		}
		line, err := ctx.ReadLine()
		if err != nil {
			return value.Undefined(), errors.New("『尋』命令で標準入力が読めません。")
		}
		return promptValue(line), nil
	}}

	m["文字尋"] = stdlib.Command{Josi: [][]string{{"と", "を"}}, Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
		if dialogs, ok := ctx.(stdlib.DialogContext); ok {
			answer, accepted, supported, err := dialogs.ShowDialog("prompt", str(a, 0))
			if err != nil {
				return value.Undefined(), err
			}
			if supported {
				if !accepted {
					return value.String(value.ToString(promptCancelValue(ctx))), nil
				}
				return value.String(answer), nil
			}
		}
		if prompt := str(a, 0); prompt != "" {
			ctx.Write(prompt)
		}
		line, err := ctx.ReadLine()
		if err != nil {
			return value.Undefined(), errors.New("『文字尋』命令で標準入力が読めません。")
		}
		return value.String(line), nil
	}}

	m["標準入力全取得"] = stdlib.Command{Fn: func(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
		var sb strings.Builder
		for {
			line, err := ctx.ReadLine()
			if err != nil {
				if line != "" {
					sb.WriteString(line)
				}
				break
			}
			sb.WriteString(line)
			sb.WriteString("\n")
		}
		return value.String(sb.String()), nil
	}}

	m["標準入力取得時"] = stdlib.Command{Josi: [][]string{{"を", "の", "で"}}, Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
		line, err := ctx.ReadLine()
		if err != nil {
			return value.Undefined(), errors.New("『標準入力取得時』命令で標準入力が取得できません。")
		}
		ctx.SetSysVar("対象", value.String(line))
		if fn, ok := toFunc(ctx, stdlib.Arg(a, 0)); ok {
			return ctx.CallFunc(fn, []value.Value{value.String(line)})
		}
		return value.Undefined(), nil
	}}

	m["コンソールクリア"] = stdlib.Command{ReturnNone: true, Fn: func(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
		ctx.Write("\x1b[2J\x1b[H")
		return value.Undefined(), nil
	}}

	// --- プロセス ---

	m["終了"] = stdlib.Command{ReturnNone: true, Fn: func(ctx stdlib.Context, _ []value.Value) (value.Value, error) {
		ctx.Exit(0)
		return value.Undefined(), nil
	}}
	m["終"] = m["終了"]

	m["強制終了"] = stdlib.Command{Josi: [][]string{{"で", "の"}}, ReturnNone: true, // @指定した終了コードで即座にプロセスを終了する // @きょうせいしゅうりょう
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			ctx.Exit(int(value.ToNumber(stdlib.Arg(a, 0))))
			return value.Undefined(), nil
		}}
	m["プロセス終"] = m["強制終了"]

	m["強制終了時"] = stdlib.Command{Josi: [][]string{{"を", "の", "で"}}, ReturnNone: true,
		Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
			fn, ok := toFunc(ctx, stdlib.Arg(a, 0))
			if !ok {
				return value.Undefined(), nil
			}
			events, ok := ctx.(stdlib.ExternalEventContext)
			if !ok {
				return value.Undefined(), errors.New("『強制終了時』には外部イベントに対応した実行環境が必要です。")
			}
			c := make(chan os.Signal, 1)
			signal.Notify(c, os.Interrupt)
			// シグナル受信だけをチャネルに任せ、VMの操作は実行スレッドで行う。
			events.PostExternalEvent(func() bool {
				select {
				case <-c:
					return true
				default:
					return false
				}
			}, func() error {
				// 単発ハンドラの完了後は、次のCtrl+Cを標準の終了動作に戻す。
				defer signal.Stop(c)
				res, _ := ctx.CallFunc(fn, nil)
				if value.ToBool(res) || res.Kind() == value.KindUndefined {
					ctx.Exit(0)
				}
				return nil
			}, func() { signal.Stop(c) })
			return value.Undefined(), nil
		}}

	m["コマンドライン"] = stdlib.Command{Fn: func(ctx stdlib.Context, _ []value.Value) (value.Value, error) { // @コマンドライン引数を配列で返す // @こまんどらいん
		args := ctx.Args()
		items := make([]value.Value, len(args))
		for i, s := range args {
			items[i] = value.String(s)
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}}

	m["環境変数取得"] = stdlib.Command{Josi: [][]string{{"の", "を"}},
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			return value.String(os.Getenv(str(a, 0))), nil
		}}
	m["環境変数一覧取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		d := value.NewDict()
		for _, kv := range os.Environ() {
			if name, v, ok := strings.Cut(kv, "="); ok {
				d.Set(name, value.String(v))
			}
		}
		return value.DictValue(d), nil
	}}

	m["OS取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		return value.String(runtime.GOOS), nil
	}}
	m["OSアーキテクチャ取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) {
		return value.String(runtime.GOARCH), nil
	}}

	m["CPU使用率取得"] = stdlib.Command{Fn: func(_ stdlib.Context, _ []value.Value) (value.Value, error) { // @CPUの使用率を取得する // @CPUしようりつしゅとく
		usage, err := getCPUUsagePercent()
		if err != nil {
			return value.Undefined(), err
		}
		items := make([]value.Value, len(usage))
		for i, u := range usage {
			items[i] = value.Number(u)
		}
		return value.ArrayValue(value.NewArray(items...)), nil
	}}

	// --- 外部コマンド ---

	m["コマンド実行待機"] = stdlib.Command{Josi: [][]string{{"を", "の"}}, Fn: runCommand}
	m["起動待機"] = m["コマンド実行待機"]

	m["起動"] = stdlib.Command{Josi: [][]string{{"を", "の"}}, ReturnNone: true, Fn: runCommandAsync}
	m["コマンド実行"] = m["起動"]
	m["起動時"] = stdlib.Command{Josi: [][]string{{"で", "の"}, {"を", "の"}}, Fn: func(ctx stdlib.Context, a []value.Value) (value.Value, error) {
		out, err := runCommand(ctx, a[1:])
		if err != nil {
			return value.Undefined(), err
		}
		ctx.SetSysVar("対象", out)
		if fn, ok := toFunc(ctx, stdlib.Arg(a, 0)); ok {
			return ctx.CallFunc(fn, []value.Value{out})
		}
		return out, nil
	}}

	m["ブラウザ起動"] = stdlib.Command{Josi: [][]string{{"を", "で", "の"}}, ReturnNone: true, Fn: openBrowser}
	m["エクスプローラー起動"] = stdlib.Command{Josi: [][]string{{"を", "で", "の"}}, ReturnNone: true, Fn: openBrowser}

	// --- テスト・アサーション ---

	m["ASSERT等"] = stdlib.Command{Josi: [][]string{{"と"}, {"が"}}, ReturnNone: true,
		Fn: func(_ stdlib.Context, a []value.Value) (value.Value, error) {
			v1 := stdlib.Arg(a, 0)
			v2 := stdlib.Arg(a, 1)
			if !value.LooseEquals(v1, v2) {
				return value.Undefined(), fmt.Errorf("ASSERT失敗: 『%s』と『%s』が一致しません。", value.ToString(v1), value.ToString(v2))
			}
			return value.Undefined(), nil
		}}
}

// promptCancelValue はダイアログをキャンセルしたときの設定値を返す。
// 未設定（undefined）のときは空文字列を返す。
func promptCancelValue(ctx stdlib.Context) value.Value {
	v := ctx.SysVar("ダイアログキャンセル値")
	if v.Kind() == value.KindUndefined {
		return value.String("")
	}
	return v
}

func promptValue(input string) value.Value {
	// 公式Node.js版と同じく、空入力・空白だけの入力も数値0に変換する。
	if n := value.ToNumber(value.String(input)); !isNaN(n) {
		return value.Number(n)
	}
	return value.String(input)
}

// runCommand runs a shell command and returns what it printed.
func runCommand(_ stdlib.Context, a []value.Value) (value.Value, error) {
	if options, ok := stdlib.Arg(a, 0).Dict(); ok {
		return runCommandOptions(options)
	}
	line := str(a, 0)
	if line == "" {
		return value.String(""), nil
	}
	cmd := shellCommand(line)
	out, err := cmd.CombinedOutput()
	text := decodeCommandOutput(out)
	if err != nil {
		return value.String(text), errors.New("コマンド『" + line + "』の実行に失敗しました。" + err.Error())
	}
	return value.String(text), nil
}

// decodeCommandOutput は外部コマンドの標準出力をUTF-8文字列に変換する。
// Windowsのcmd.exeは既定でコンソールのコードページ（多くの場合Shift-JIS/CP932）
// で出力するため、そのままUTF-8として扱うと日本語が文字化けする。
func decodeCommandOutput(out []byte) string {
	if runtime.GOOS != "windows" {
		return string(out)
	}
	if decoded, err := decodeBytes(out, japanese.ShiftJIS); err == nil {
		return decoded
	}
	return string(out)
}

func runCommandAsync(_ stdlib.Context, a []value.Value) (value.Value, error) {
	line := str(a, 0)
	if line == "" {
		return value.Undefined(), nil
	}
	cmd := shellCommand(line)
	if err := cmd.Start(); err != nil {
		return value.Undefined(), errors.New("コマンド『" + line + "』の起動に失敗しました。" + err.Error())
	}
	return value.Undefined(), nil
}

func openBrowser(_ stdlib.Context, a []value.Value) (value.Value, error) {
	target := str(a, 0)
	if target == "" {
		return value.Undefined(), nil
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = shellCommand(windowsStartLine(target))
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return value.Undefined(), fmt.Errorf("起動に失敗しました: %w", err)
	}
	return value.Undefined(), nil
}

// windowsStartLine は cmd.exe の start に渡すコマンド行を組み立てる。
// start は最初の引用符付き引数をウィンドウタイトルと解釈するため空の
// タイトルを明示し、対象に空白や & が含まれてもコマンド区切りや
// タイトル扱いにならないよう必ず引用符で囲む。対象中の引用符は囲みを
// 壊せないよう取り除く（WindowsのパスやURLに生の " は現れない）。
// また、cmd.exe は "%VAR%" 形式の環境変数展開を引用符内でも行うため、
// URLのパーセントエンコーディングなどに含まれる "%" を "%%" に
// エスケープする（#262）。
func windowsStartLine(target string) string {
	// エスケープの順序は独立しているため、先に "%" を処理してから
	// 引用符を取り除いても結果は変わらない。
	target = strings.ReplaceAll(target, "%", "%%")
	target = strings.ReplaceAll(target, `"`, "")
	return `start "" "` + target + `"`
}

func isNaN(f float64) bool { return f != f }

var _ = io.EOF

// runCommandOptions はシェルを介さず引数を渡し、出力と終了状態を返す。
func runCommandOptions(options *value.Dict) (value.Value, error) {
	bin, _ := options.Get("実行ファイル")
	if bin.Kind() != value.KindString || value.ToString(bin) == "" {
		return value.Undefined(), errors.New("実行ファイルを指定してください")
	}
	var args []string
	if v, ok := options.Get("引数"); ok {
		items, ok := v.Array()
		if !ok {
			return value.Undefined(), errors.New("引数は配列で指定してください")
		}
		for _, item := range items.Values() {
			args = append(args, value.ToString(item))
		}
	}
	seconds := 10.0
	if v, ok := options.Get("秒"); ok {
		seconds = value.ToNumber(v)
	}
	if !(seconds > 0 && seconds <= 3600) {
		return value.Undefined(), errors.New("秒は0より大きく3600以下で指定してください")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds*float64(time.Second)))
	defer cancel()
	cmd := exec.CommandContext(ctx, value.ToString(bin), args...)
	// 子プロセスが出力パイプを保持し続けても待機時間を制限する。
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := value.NewDict()
	result.Set("標準出力", value.String(stdout.String()))
	result.Set("標準エラー", value.String(stderr.String()))
	code := 0
	if err != nil {
		code = -1
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
	}
	result.Set("終了コード", value.Number(float64(code)))
	result.Set("時間切れ", value.Bool(errors.Is(ctx.Err(), context.DeadlineExceeded)))
	message := ""
	if err != nil {
		message = err.Error()
	}
	result.Set("エラー", value.String(message))
	return value.DictValue(result), nil
}
