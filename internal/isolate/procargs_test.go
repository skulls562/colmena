package isolate

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestEnvValueReadsOnlyTheEnvironment(t *testing.T) {
	data := binary.LittleEndian.AppendUint32(nil, 2)
	data = append(data, "/usr/bin/java\x00\x00\x00java\x00MARCA=argumento\x00A=1\x00MARCA=uno-2\x00\x00ptr_munge=\x00"...)
	if got := envValue(data, "MARCA="); got != "MARCA=uno-2" {
		t.Errorf("marca: %q", got)
	}
	if got := envValue(data, "OTRA="); got != "" {
		t.Errorf("no estaba: %q", got)
	}
	for _, bad := range []string{"", "abc", "\x01\x00\x00\x00sin final", "\xff\xff\xff\xff/x\x00MARCA=1\x00", "\x09\x00\x00\x00/x\x00" + strings.Repeat("a\x00", 2)} {
		if got := envValue([]byte(bad), "MARCA="); got != "" {
			t.Errorf("%q: %q", bad, got)
		}
	}
}
