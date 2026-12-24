package isolate

import (
	"os"
	"strconv"
	"testing"
	"time"
)

func alive(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	_, _, ok := parseStat(string(stat)) // un zombi no cuenta
	return ok
}

func TestParseStat(t *testing.T) {
	line := "77 (raro ) x) S 1 70 70 0 -1 4 0 0 0 0 150 50 0 0 20 0 1 0 100 1000 512 18446744073709551615 0"
	pgid, m, ok := parseStat(line)
	if !ok || pgid != 70 || m.cpu != 2*time.Second || m.rssPages != 512 {
		t.Errorf("pgid=%d m=%+v ok=%v", pgid, m, ok)
	}
	for _, bad := range []string{"", "1 (x) S 1", "1 (x) Z 1 70 70 0 -1 4 0 0 0 0 1 5 0 0 20 0 1 0 100 1000 512 1 0"} {
		if _, _, ok := parseStat(bad); ok {
			t.Errorf("%q no es un proceso vivo", bad)
		}
	}
}

func TestStartClosesLeftoversOfTheSameInstance(t *testing.T) {
	old := start(t, Limits{}, "--hang")
	old.expect("Servidor listo")
	now := start(t, Limits{}) // mismo ID: como si Colmena hubiera muerto y vuelto a arrancar
	now.expect("Servidor listo")
	if alive(old.PID()) {
		t.Error("hay dos servidores de la misma instancia")
	}
	if !alive(now.PID()) {
		t.Error("cerró el proceso nuevo")
	}
	if findMarker([]byte("A=1\x00COLMENA_INSTANCE=x-1\x00")) != "COLMENA_INSTANCE=x-1" || findMarker(nil) != "" {
		t.Error("marca mal leída")
	}
}

func TestCgroupHelpers(t *testing.T) {
	if p, ok := cgroupPath("1:name=x:/a\n0::/user.slice/b\n"); !ok || p != "/user.slice/b" {
		t.Errorf("ruta %q, %v", p, ok)
	}
	if _, ok := cgroupPath("1:cpu:/a\n"); ok {
		t.Error("cgroups v1 no sirve")
	}
	if q := cpuQuota(50, 4); q != 200_000 {
		t.Errorf("cuota %d", q)
	}
	if n := statField([]byte("a 1\nusage_usec 25\n"), "usage_usec"); n != 25 {
		t.Errorf("campo %d", n)
	}
}
