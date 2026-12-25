package host

import "testing"

func TestUsage(t *testing.T) {
	var s Sampler
	u := s.Usage(t.TempDir())
	if u.CPU > 100 || u.DiskTotal <= 0 || u.DiskUsed > u.DiskTotal || u.RAMUsedMB > u.RAMTotalMB {
		t.Fatalf("lectura imposible: %+v", u)
	}
}
