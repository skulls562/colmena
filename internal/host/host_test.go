package host

import "testing"

func TestUsage(t *testing.T) {
	var s Sampler
	u := s.Usage(t.TempDir())
	if u.CPU > 100 || u.DiskTotal <= 0 || u.DiskUsed > u.DiskTotal || u.RAMUsedMB > u.RAMTotalMB {
		t.Fatalf("lectura imposible: %+v", u)
	}
}

func TestSumCPU(t *testing.T) {
	if got, ok := sumCPU("  0.0\n 12.5\nbasura\n100.0\n"); !ok || got != 112.5 {
		t.Errorf("suma: %v %v", got, ok)
	}
	if _, ok := sumCPU("\n"); ok {
		t.Error("sin datos no hay lectura")
	}
}
