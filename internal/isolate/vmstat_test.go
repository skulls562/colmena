package isolate

import "testing"

func TestAvailableMB(t *testing.T) {
	out := "Mach Virtual Memory Statistics: (page size of 16384 bytes)\n" +
		"Pages free:                                6400.\n" +
		"Pages active:                             99999.\n" +
		"Pages inactive:                           12800.\n" +
		"Pages speculative:                         6400.\n" +
		"\"Translation faults\":                      1234.\n"
	if got := availableMB(out); got != 400 {
		t.Errorf("disponible: %d MB", got)
	}
	for _, bad := range []string{"", "page size of x bytes", "page size of 4096 bytes\nPages free: ?.\n"} {
		if got := availableMB(bad); got != 0 {
			t.Errorf("%q: %d", bad, got)
		}
	}
}
