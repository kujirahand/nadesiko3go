package guilib

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWindowRelaunchTarget は『ウィンドウ作成』の別プロセス起動先の
// 判定を確かめる (Issue #426)。特に、起動引数を解釈しない単体アプリが
// 子プロセスからさらに再起動して無限ループになるのを防ぐこと。
func TestWindowRelaunchTarget(t *testing.T) {
	dir := t.TempDir()
	guiExe := filepath.Join(dir, "gonako-gui")
	cuiExe := filepath.Join(dir, "gonako")
	otherExe := filepath.Join(dir, "myapp")
	for _, p := range []string{guiExe, cuiExe, otherExe} {
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if got := windowRelaunchTarget(guiExe, false); got != guiExe {
		t.Errorf("gonako-gui 本体 = %q, want 自分自身", got)
	}
	if got := windowRelaunchTarget(cuiExe, false); got != guiExe {
		t.Errorf("gonako の隣に gonako-gui がある場合 = %q, want %q", got, guiExe)
	}
	if got := windowRelaunchTarget(otherExe, false); got != "" {
		t.Errorf("無関係なアプリ = %q, want \"\" (別プロセス起動しない)", got)
	}
	// 子プロセスでは、名前が gonako を含んでいても再起動しない。
	if got := windowRelaunchTarget(guiExe, true); got != "" {
		t.Errorf("子プロセスでの再起動先 = %q, want \"\"", got)
	}
	if got := windowRelaunchTarget(cuiExe, true); got != "" {
		t.Errorf("子プロセスでの再起動先 = %q, want \"\"", got)
	}

	// 隣に gonako-gui が無い gonako は、自分自身が起動先 (従来の挙動)。
	loneDir := t.TempDir()
	lone := filepath.Join(loneDir, "gonako")
	if err := os.WriteFile(lone, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := windowRelaunchTarget(lone, false); got != lone {
		t.Errorf("単独の gonako = %q, want 自分自身", got)
	}
}
