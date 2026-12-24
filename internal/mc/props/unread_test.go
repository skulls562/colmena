package props

import "testing"

func TestUnread(t *testing.T) {
	f := Parse([]byte("# nota\npvp=true\nallow-nether=true\nmotd=hola\nde-un-mod=1\npvp=false\nsimulation-distance=5\n"))
	keys := func(mc string) string {
		out := ""
		for _, s := range Unread(mc, f) {
			out += s.Key + " "
		}
		return out
	}
	if got := keys("1.21.11"); got != "pvp allow-nether " {
		t.Error(got)
	}
	if got := keys("1.16.5"); got != "simulation-distance " {
		t.Error(got)
	}
	if got := keys("1.20.1"); got != "" {
		t.Error(got)
	}
	if got := string(f.Without("pvp", "allow-nether", "no-está").Bytes()); got != "# nota\nmotd=hola\nde-un-mod=1\nsimulation-distance=5\n" {
		t.Errorf("%q", got)
	}
	if _, ok := f.Without("motd").Get("motd"); ok {
		t.Error("sigue ahí")
	}
}
