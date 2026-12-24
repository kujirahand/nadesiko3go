package main

import (
	"bufio"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/bundle"
	"github.com/kujirahand/nadesiko3go/internal/guilib"
	"github.com/kujirahand/nadesiko3go/internal/vm"
)

type guiHost struct {
	mu     sync.Mutex
	out    strings.Builder
	in     *bufio.Reader
	args   []string
	bundle *bundle.Bundle
	screen *guilib.Screen
	render bool
	dialog func(kind, message string) (string, bool, error)

	exitCode int
	exited   bool
}

func newGUIHost(screen *guilib.Screen, render bool, args []string, packed *bundle.Bundle) *guiHost {
	return &guiHost{
		in: bufio.NewReader(strings.NewReader("")), args: args,
		bundle: packed, screen: screen, render: render,
	}
}

func (h *guiHost) Print(text string) {
	h.mu.Lock()
	h.out.WriteString(text)
	h.out.WriteByte('\n')
	h.mu.Unlock()
	if h.render {
		h.screen.DisplayText(text)
	}
}

func (h *guiHost) Write(text string) {
	h.mu.Lock()
	h.out.WriteString(text)
	h.mu.Unlock()
	if h.render {
		h.screen.DisplayText(text)
	}
}

func (h *guiHost) ReadLine() (string, error) {
	line, err := h.in.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (h *guiHost) ShowDialog(kind, message string) (string, bool, bool, error) {
	if h.dialog == nil {
		return "", false, false, nil
	}
	answer, accepted, err := h.dialog(kind, message)
	return answer, accepted, true, err
}

// RequestGUI は既存の要求・応答経路で画面処理の完了を待つ。ユーザー用ダイアログは開かない。
func (h *guiHost) RequestGUI(kind, message string) (string, error) {
	if !h.render || h.dialog == nil {
		return "", errors.New("この命令はgonako-guiのウィンドウモードで実行してください。")
	}
	answer, accepted, err := h.dialog(kind, message)
	if err != nil {
		return "", err
	}
	if !accepted {
		return "", errors.New(answer)
	}
	return answer, nil
}

func (h *guiHost) Exit(code int)  { h.exitCode, h.exited = code, true }
func (h *guiHost) Args() []string { return append([]string(nil), h.args...) }
func (h *guiHost) ReadResource(name string) ([]byte, bool) {
	if h.bundle == nil {
		return nil, false
	}
	return h.bundle.ReadResource(name)
}
func (h *guiHost) Now() time.Time { return time.Now() }

func (h *guiHost) drainOutput() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	text := h.out.String()
	h.out.Reset()
	return text
}

// Compile-time assertion for accidental Host API drift.
var _ vm.Host = (*guiHost)(nil)
