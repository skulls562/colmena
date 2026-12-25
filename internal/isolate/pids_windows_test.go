package isolate

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestProcessesAreCapped: el tope de procesos va siempre, también sin límites de RAM ni de CPU, y
// Windows lo aplica al Job del juego.
func TestProcessesAreCapped(t *testing.T) {
	r := start(t, Limits{})
	r.expect("Servidor listo")
	p, ok := r.Process.(*jobProcess)
	if !ok {
		t.Fatalf("%T", r.Process)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	err := p.withJob(func(job windows.Handle) error {
		return windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	basic := info.BasicLimitInformation
	if basic.LimitFlags&windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS == 0 || basic.ActiveProcessLimit != maxProcesses {
		t.Errorf("tope %d, opciones %#x", basic.ActiveProcessLimit, basic.LimitFlags)
	}
	r.child() // y uno normal sigue pudiendo lanzar otros
}
