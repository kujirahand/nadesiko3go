package event_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kujirahand/nadesiko3go/internal/event"
	"github.com/kujirahand/nadesiko3go/internal/host"
)

// TestMaxCallbacksPerRunUntil は、MaxCallbacks が RunUntil 1回あたりの上限で、
// 呼び出しをまたいで累積しないことを確かめる (#588)。
func TestMaxCallbacksPerRunUntil(t *testing.T) {
	l := event.New(start)
	l.MaxCallbacks = 5
	l.PostEvery(start.Add(time.Millisecond), time.Millisecond, 1)
	nop := func(host.CallbackID) error { return nil }

	// 1回で3回発火 ×2回。累計6回だが、1回あたりは上限内。
	for i := 1; i <= 2; i++ {
		if err := l.RunUntil(start.Add(time.Duration(3*i)*time.Millisecond), nop); err != nil {
			t.Fatalf("RunUntil #%d: err = %v, want nil", i, err)
		}
	}

	// 1回で6回以上発火させると上限を超える（現在時刻は6msなので、
	// 15msまで進めると7〜15msの9回が対象になる）。
	err := l.RunUntil(start.Add(15*time.Millisecond), nop)
	if !errors.Is(err, event.ErrTooManyCallbacks) {
		t.Errorf("err = %v, want ErrTooManyCallbacks", err)
	}
}

// TestMaxCallbacksNestedRunUntil は、コールバックの中で入れ子に
// RunUntil が呼ばれても（『秒待つ』相当）dispatched が数え直されず、
// 即時に再登録し続けるコールバックを上限で止められることを確かめる (#588)。
func TestMaxCallbacksNestedRunUntil(t *testing.T) {
	l := event.New(start)
	l.MaxCallbacks = 5
	l.Post(start.Add(time.Millisecond), 1)
	count := 0
	var dispatch event.Dispatch
	dispatch = func(host.CallbackID) error {
		count++
		if count > 20 {
			return errors.New("止まらなかった")
		}
		// コールバック内の『0秒待つ』に相当する入れ子の呼び出し。
		if err := l.RunUntil(l.Now(), dispatch); err != nil {
			return err
		}
		// 自分を現在時刻へ再登録する。
		l.Post(l.Now(), 1)
		return nil
	}
	err := l.RunUntil(start.Add(time.Hour), dispatch)
	if !errors.Is(err, event.ErrTooManyCallbacks) {
		t.Errorf("err = %v, want ErrTooManyCallbacks", err)
	}
}
