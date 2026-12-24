package cliextra

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kujirahand/nadesiko3go/internal/cliopt"
)

// InstallOptions はCLIごとのランチャー内容・命名・ヘルプ文言を保持する。
type InstallOptions struct {
	NameHelp, RuntimeHelp, NamePrefix, TempPattern string
	Script                                         func(source, runtimePath, platform string) (string, string)
}

// InstallScript は起動用スクリプトを安全に配置する。
func InstallScript(args []string, stdout, stderr io.Writer, opts InstallOptions) error {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	flags.SetOutput(stderr)
	binDir := flags.String("bin", "bin", "起動用スクリプトの配置先")
	name := flags.String("name", "", opts.NameHelp)
	runtimePath := flags.String("runtime", "", opts.RuntimeHelp)
	force := flags.Bool("force", false, "既存ファイルを置き換える")
	source, rest := cliopt.SplitSource(args, "bin", "name", "runtime")
	if err := flags.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if source == "" || len(flags.Args()) != 0 {
		return errors.New("installにはソースファイルを1つ指定してください")
	}
	ext := filepath.Ext(source)
	if ext != ".nako3" && ext != ".nako" {
		return errors.New("installの対象は.nako3または.nakoファイルです")
	}
	source, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("installの対象は通常のファイルです")
	}
	if *name == "" {
		*name = opts.NamePrefix + strings.TrimSuffix(filepath.Base(source), ext)
	}
	if *name == "." || *name == ".." || strings.ContainsAny(*name, "/\\\r\n\x00") {
		return errors.New("コマンド名にはパスや改行を指定できません")
	}
	if *runtimePath == "" {
		*runtimePath, err = os.Executable()
		if err != nil {
			return err
		}
	}
	*runtimePath, err = filepath.Abs(*runtimePath)
	if err != nil {
		return err
	}
	info, err = os.Stat(*runtimePath)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("ランタイム『%s』が見つかりません", *runtimePath)
	}
	// go runの一時ランタイムなどを明示指定する場合も、その絶対パスを使う。
	script, suffix := opts.Script(source, *runtimePath, runtime.GOOS)
	if err := os.MkdirAll(*binDir, 0755); err != nil {
		return err
	}
	output := filepath.Join(*binDir, *name+suffix)
	if !*force {
		file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
		if err != nil {
			return fmt.Errorf("起動用ファイルを作成できません（上書きは--force）: %w", err)
		}
		_, writeErr := io.WriteString(file, script)
		// --force 経路と揃え、umask に依らず実行権限を意図どおり 0755 にする (#385)
		modeErr := file.Chmod(0755)
		closeErr := file.Close()
		if err := errors.Join(writeErr, modeErr, closeErr); err != nil {
			os.Remove(output)
			return err
		}
	} else {
		// 一時ファイルから置き換え、書込み途中の状態やリンク先への上書きを避ける。
		file, err := os.CreateTemp(*binDir, opts.TempPattern)
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		_, writeErr := io.WriteString(file, script)
		modeErr := file.Chmod(0755)
		closeErr := file.Close()
		if err := errors.Join(writeErr, modeErr, closeErr); err != nil {
			return err
		}
		if err := os.Rename(file.Name(), output); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "起動用ファイルを配置しました: %s\n", output)
	return nil
}
