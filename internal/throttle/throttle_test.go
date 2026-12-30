package throttle

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestThrottleSpacesCoalescesAndResets(t *testing.T) {
	th := New(40*time.Millisecond, 120*time.Millisecond)
	defer th.Stop()

	got := make(chan int, 10)
	// La primera sale enseguida.
	t1 := time.Now()
	th.Do("k", func() { got <- 1 })
	select {
	case v := <-got:
		if v != 1 {
			t.Fatalf("primera = %d", v)
		}
	default:
		t.Fatal("la primera no salió enseguida")
	}

	// Varias seguidas mientras espera: solo sale la última, tras al menos min.
	var t2 time.Time
	th.Do("k", func() { got <- 2 })
	th.Do("k", func() { t2 = time.Now(); got <- 3 })
	select {
	case v := <-got:
		if v != 3 {
			t.Fatalf("segunda = %d; quería 3", v)
		}
		if elapsed := time.Since(t1); elapsed < 35*time.Millisecond {
			t.Fatalf("salió demasiado pronto: %v", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("no salió la segunda")
	}

	// La siguiente dobla el espacio (80 ms).
	th.Do("k", func() { got <- 4 })
	select {
	case v := <-got:
		if v != 4 {
			t.Fatalf("tercera = %d; quería 4", v)
		}
		if elapsed := time.Since(t2); elapsed < 70*time.Millisecond {
			t.Fatalf("no dobló la espera: %v", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("no salió la tercera")
	}

	// Tras estar en silencio más de 2*gap, vuelve a salir enseguida.
	time.Sleep(280 * time.Millisecond)
	th.Do("k", func() { got <- 5 })
	select {
	case v := <-got:
		if v != 5 {
			t.Fatalf("tras calma = %d", v)
		}
	default:
		t.Fatal("tras calma no salió enseguida")
	}
}

func TestThrottleStopCancelsPendingAndIgnoresLater(t *testing.T) {
	th := New(60*time.Millisecond, 200*time.Millisecond)
	var count atomic.Int32
	th.Do("k", func() { count.Add(1) })
	th.Do("k", func() { count.Add(1) })
	th.Stop()
	th.Do("k", func() { count.Add(1) })
	time.Sleep(100 * time.Millisecond)
	if n := count.Load(); n != 1 {
		t.Fatalf("llamadas = %d; quería 1", n)
	}
}

func TestThrottlePrunesIdleKeys(t *testing.T) {
	th := New(15*time.Millisecond, 50*time.Millisecond)
	defer th.Stop()

	for i := range 20 {
		th.Do(string(rune('a'+i)), func() {})
	}
	time.Sleep(45 * time.Millisecond)
	th.Do("fresh", func() {})

	th.mu.Lock()
	n := len(th.paces)
	th.mu.Unlock()
	if n != 1 {
		t.Fatalf("claves guardadas = %d; quería 1", n)
	}
}

func TestThrottleHandlesBoundsAndConcurrency(t *testing.T) {
	th := New(-time.Second, -5*time.Second)
	var n atomic.Int32
	th.Do("a", func() { n.Add(1) })
	th.Do("a", func() { n.Add(1) })
	th.Stop()
	if n.Load() != 2 {
		t.Fatalf("con min<=0: %d", n.Load())
	}

	th2 := New(10*time.Millisecond, 5*time.Millisecond)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for range 20 {
				th2.Do(string(rune('a'+i)), func() {})
			}
		}(i)
	}
	time.Sleep(5 * time.Millisecond)
	th2.Stop()
	wg.Wait()
}
