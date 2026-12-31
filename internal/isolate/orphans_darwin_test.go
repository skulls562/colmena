package isolate

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

const sleeperEnv = "COLMENA_PRUEBA_DORMIR"

// Un /bin/sleep no vale: de los programas del sistema no se ve el entorno.
func TestSweepClosesMarkedProcesses(t *testing.T) {
	if os.Getenv(sleeperEnv) != "" {
		time.Sleep(time.Minute)
		return
	}
	mark := markerEnv + "=prueba" + t.Name() + "-"
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), sleeperEnv+"=1", mark+"1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	defer func() { _ = cmd.Process.Kill(); <-exited }()
	if !waitUntil(treeExitTimeout, func() bool { return len(marked(mark, false)) == 1 }) {
		t.Fatal("no se encontró el proceso marcado")
	}
	if found := marked(mark, true); len(found) != 0 {
		t.Fatalf("tiene padre y se dio por huérfano: %v", found)
	}
	if err := sweep(mark, false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(treeExitTimeout):
		t.Fatal("siguió vivo")
	}
}

func TestMemoryReadings(t *testing.T) {
	if total, free := TotalRAMMB(), FreeRAMMB(); free <= 0 || free > total {
		t.Fatalf("libre %d de %d MB", free, total)
	}
}
