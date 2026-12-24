package cliutil

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/kujirahand/nadesiko3go/internal/bundle"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

// RunInline は引数上のプログラムを実行する。
func RunInline(args []string, stdout, stderr io.Writer, longtimeError bool) error {
	if len(args) == 0 {
		return errors.New("実行するプログラムを指定してください")
	}
	host := vm.NewCUIHost(stdout, os.Stdin, args[1:])
	host.Err = stderr
	options := vm.DefaultOptions()
	options.LongtimeError = longtimeError
	return Finish(vm.RunProgramWithOptions(args[0], "main.nako3", host, options), host)
}

// RunBundled は自身に同梱されたプログラムを実行する。
func RunBundled() (ran bool, err error) {
	self, err := os.Executable()
	if err != nil {
		return false, nil
	}
	packed, err := bundle.Open(self)
	if err != nil {
		return false, nil // 同梱されていない普通のgonako
	}
	defer packed.Close()

	// HTML種バンドルはGUI専用なのでCUIでは実行できない
	if packed.Kind == bundle.KindHTML {
		return true, fmt.Errorf("この実行ファイルはGUI用です（HTML種バンドル）。gonako-guiで実行してください")
	}

	// 梱包版でも先頭引数の --longtime-error だけはオプションとして解釈する。
	// ただし梱包版では残りの全引数がプログラムへの引数になるため、
	// プログラム自身が先頭引数として "--longtime-error" を受け取りたい
	// 場合はこのフラグと衝突する（仕様、#453）。
	args := os.Args[1:]
	longtimeError := false
	if len(args) > 0 && args[0] == "--longtime-error" {
		args = args[1:]
		longtimeError = true
	}
	host := vm.NewCUIHost(os.Stdout, os.Stdin, args)
	host.Err = os.Stderr
	host.Bundle = packed
	options := vm.DefaultOptions()
	options.LongtimeError = longtimeError
	return true, Finish(vm.RunCompiledWithOptions(packed.Program, host, options), host)
}
