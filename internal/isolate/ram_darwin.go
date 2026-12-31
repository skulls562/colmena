package isolate

import (
	"os/exec"

	"golang.org/x/sys/unix"
)

func totalRAMMB() int {
	bytes, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0
	}
	return int(bytes >> 20)
}

func freeRAMMB() int {
	out, err := exec.Command("/usr/bin/vm_stat").Output()
	if err != nil {
		return 0
	}
	return availableMB(string(out))
}
