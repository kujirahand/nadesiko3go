package value

import "testing"

// 末尾より先への代入で、間が undefined で埋まり、既存の要素が残ることを確かめる。
func TestArraySetGrowFillsUndefined(t *testing.T) {
	a := NewArray(Number(1))
	for i := 1; i <= 1000; i++ {
		if !a.Set(i*2, Number(float64(i))) {
			t.Fatalf("Set(%d) failed", i*2)
		}
	}
	if a.Len() != 2001 {
		t.Fatalf("Len = %d, want 2001", a.Len())
	}
	if n, _ := a.Get(0).Number(); n != 1 {
		t.Fatalf("Get(0) = %v, want 1", a.Get(0))
	}
	for i := 1; i <= 2000; i++ {
		v := a.Get(i)
		if i%2 == 1 {
			if v.Kind() != KindUndefined {
				t.Fatalf("Get(%d) = %v, want undefined", i, v)
			}
			continue
		}
		if n, _ := v.Number(); n != float64(i/2) {
			t.Fatalf("Get(%d) = %v, want %d", i, v, i/2)
		}
	}
	// 飛び離れた添字への代入
	b := NewArray()
	b.Set(100000, String("x"))
	if b.Len() != 100001 || b.Get(99999).Kind() != KindUndefined {
		t.Fatalf("sparse set: len=%d", b.Len())
	}
	if s, _ := b.Get(100000).String(); s != "x" {
		t.Fatalf("Get(100000) = %v", b.Get(100000))
	}
	if b.Set(-1, Number(0)) {
		t.Fatal("Set(-1) should fail")
	}
}
