package main

import (
	"fmt"
	"testing"
)

// guiPlugins が返すプラグインの集合と順序を固定する（#606）。
// getCommandList の予備経路も guiPlugins 経由になったため、
// ここからプラグインが落ちると命令一覧と実行レジストリの両方が欠ける。
func TestGUIPluginsList(t *testing.T) {
	want := []string{
		"*nodelib.Plugin", "*csvlib.Plugin", "*mathlib.Plugin", "*sqlitelib.Plugin",
		"*officelib.Plugin", "*pdflib.Plugin", "*imagelib.Plugin", "*tomllib.Plugin",
		"*inilib.Plugin", "*maillib.Plugin", "*guilib.Plugin",
	}
	plugins := guiPlugins()
	if len(plugins) != len(want) {
		t.Fatalf("プラグインの数が違います: got %d, want %d", len(plugins), len(want))
	}
	for i, p := range plugins {
		if got := fmt.Sprintf("%T", p); got != want[i] {
			t.Errorf("プラグイン[%d] が違います: got %s, want %s", i, got, want[i])
		}
	}
}
