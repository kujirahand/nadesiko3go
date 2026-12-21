// Package runtimegui は、gogenが生成したGoソースがGUI命令
// （『ウィンドウ作成』など）を使うときだけ import する公開ファサードです。
//
// pkg/runtime と同じ位置づけですが、あえて別パッケージに分けています。
// GUIプラグイン (internal/guilib) はcgo/WebViewに依存するため、これを
// pkg/runtime に入れると、GUIを使わないものを含む全ての生成プログラムが
// cgo/WebView依存になり、Cコンパイラ無しではビルドできなくなります。
// GUIアプリとしてビルドするときだけ、生成コードがこのパッケージを
// import します（→ docs/gogen.md）。
package runtimegui

import (
	"github.com/kujirahand/nadesiko3go/internal/guilib"
	"github.com/kujirahand/nadesiko3go/internal/stdlib"
)

// GUILib は GUI命令（ウィンドウ作成など）のプラグインを返す。
func GUILib() stdlib.Plugin { return guilib.New() }
