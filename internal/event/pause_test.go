package event_test

import (
	"testing"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/event"
	"github.com/kujirahand/nadesiko3go/internal/host"
)

// #592: Pause は時計と全タイマーの予定を同じだけ後ろへずらす。
// ずらした分は経過時間に数えないので、期限は残り時間を保ったまま遅れる。
func TestPauseShiftsClockAndTimers(t *testing.T) {
	l := event.New(start)
	var fired []host.CallbackID
	l.Post(start.Add(time.Second), 1)                     // 単発: 1秒後
	l.PostEvery(start.Add(2*time.Second), time.Second, 2) // 繰り返し: 2秒後から1秒おき

	l.Pause(3 * time.Second)
	if got, want := l.Now(), start.Add(3*time.Second); !got.Equal(want) {
		t.Fatalf("Pause後の時刻 = %v, want %v", got, want)
	}
	// ずらした直後の時刻 (開始+3秒) では、どちらもまだ期限が来ていない。
	if err := l.RunUntil(l.Now(), record(&fired)); err != nil {
		t.Fatal(err)
	}
	if len(fired) != 0 {
		t.Fatalf("Pause直後の発火 = %v, want なし", fired)
	}
	// 単発は開始+4秒、繰り返しは開始+5秒が新しい期限。
	if err := l.RunUntil(start.Add(4500*time.Millisecond), record(&fired)); err != nil {
		t.Fatal(err)
	}
	if len(fired) != 1 || fired[0] != 1 {
		t.Fatalf("発火 = %v, want [1]", fired)
	}
	if err := l.RunUntil(start.Add(5*time.Second), record(&fired)); err != nil {
		t.Fatal(err)
	}
	if len(fired) != 2 || fired[1] != 2 {
		t.Fatalf("発火 = %v, want [1 2]", fired)
	}
	if got := l.Pending(); got != 1 {
		t.Errorf("残り = %d, want 1 (繰り返しタイマー)", got)
	}
}

// #592: RunUntil の実行中 (タイマーのコールバックの中) で Pause が起きても、
// RunUntil の残りの区間は短くならない。コールバック内のダイアログで3秒
// 止まっても、3秒間の RunUntil は予定どおり最後まで進み、区間内の
// タイマーは順番に発火する。
func TestPauseDuringRunUntilKeepsRemainingInterval(t *testing.T) {
	l := event.New(start)
	var fired []host.CallbackID
	l.Post(start.Add(time.Second), 1)   // 1秒後: ここで Pause(3秒) する
	l.Post(start.Add(2*time.Second), 2) // 2秒後
	err := l.RunUntil(start.Add(3*time.Second), func(id host.CallbackID) error {
		fired = append(fired, id)
		if id == 1 {
			l.Pause(3 * time.Second)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(fired) != 2 || fired[0] != 1 || fired[1] != 2 {
		t.Fatalf("発火 = %v, want [1 2]", fired)
	}
	// 終了時刻は、元の3秒にダイアログの3秒を加えた6秒。
	if got, want := l.Now(), start.Add(6*time.Second); !got.Equal(want) {
		t.Fatalf("終了時刻 = %v, want %v", got, want)
	}
}

// Pause に0以下を渡しても何も変わらない。
func TestPauseNonPositiveIsNoop(t *testing.T) {
	l := event.New(start)
	l.Post(start.Add(time.Second), 1)
	l.Pause(0)
	l.Pause(-time.Second)
	if got := l.Now(); !got.Equal(start) {
		t.Fatalf("時刻 = %v, want %v", got, start)
	}
	var fired []host.CallbackID
	if err := l.RunUntil(start.Add(time.Second), record(&fired)); err != nil {
		t.Fatal(err)
	}
	if len(fired) != 1 {
		t.Fatalf("発火 = %v, want [1]", fired)
	}
}
