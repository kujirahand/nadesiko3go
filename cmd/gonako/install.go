package main

import (
	"github.com/kujirahand/nadesiko3go/internal/cliextra"
	"io"
	"strings"
)

// installScript はソースをコピーせず、現在のランタイムで起動するスクリプトを配置する。
func installScript(args []string, stdout, stderr io.Writer) error {
	return cliextra.InstallScript(args, stdout, stderr, cliextra.InstallOptions{
		NameHelp: "コマンド名（既定: gonako-ソース名）", RuntimeHelp: "使用するgonako（既定: 現在の実行ファイル）",
		NamePrefix: "gonako-", TempPattern: ".gonako-install-*", Script: installedScript,
	})
}

// installedScript は引用符・空白を含むパスでも引数をそのまま渡す。
func installedScript(source, runtimePath, platform string) (string, string) {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	if platform == "windows" {
		quote = func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		return "$ErrorActionPreference = 'Stop'\n" +
			"$runtime = $env:GONAKO_RUNTIME\nif (-not $runtime) { $runtime = " + quote(runtimePath) + " }\n" +
			"$previous = $env:GONAKO_DOCTEST_RUNTIME\ntry {\n" +
			"    if (-not $previous) { $env:GONAKO_DOCTEST_RUNTIME = $runtime }\n" +
			"    & $runtime " + quote(source) + " @args\n    $code = $LASTEXITCODE\n" +
			"} finally { $env:GONAKO_DOCTEST_RUNTIME = $previous }\nexit $code\n", ".ps1"
	}
	return "#!/bin/sh\n# gonako installで生成した起動用スクリプト。\nset -eu\n" +
		"runtime=${GONAKO_RUNTIME:-" + quote(runtimePath) + "}\n" +
		"export GONAKO_DOCTEST_RUNTIME=\"${GONAKO_DOCTEST_RUNTIME:-$runtime}\"\n" +
		"exec \"$runtime\" " + quote(source) + " \"$@\"\n", ""
}
