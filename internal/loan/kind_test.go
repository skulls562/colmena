package loan

import "testing"

func TestOnlyKnownDataPasses(t *testing.T) {
	for name, want := range map[string]Kind{
		"world/region/r.0.0.mca": KindData, "world/level.dat": KindData, "world/level.dat_old": KindData, "plugins/Essentials/config.yml": KindData,
		"config/forge-common.toml": KindData, "world/datapacks/x/data/a/functions/b.mcfunction": KindData, "banned-players.json": KindData,
		"plugins/x.jar": KindProgram, "PLUGINS/X.JAR": KindProgram, "mods/lib.so": KindProgram, "plugins/LuckPerms/luckperms-h2-v2.mv.db": KindProgram,
		"kubejs/server_scripts/a.js": KindScript, "plugins/Skript/scripts/a.sk": KindScript, "scripts/a.zs": KindScript,
		"ops.json": KindControl, "Ops.JSON": KindControl, "spigot.yml": KindControl, "config/paper-global.yml": KindControl,
		"world/datapacks/x.zip": KindUnknown, "plugins/x.jar.disabled": KindUnknown, "LICENSE": KindUnknown, "plugins/x.jar ": KindUnknown,
	} {
		if got := kindOf(name, []byte("hola")); got != want {
			t.Errorf("%s: %q, quería %q", name, got, want)
		}
	}
}

func TestContentGivesAwayAProgram(t *testing.T) {
	for _, head := range []string{"PK\x03\x04", "MZ\x90", "\x7fELF", "\xca\xfe\xba\xbe", "\xcf\xfa\xed\xfe", "\xac\xed\x00\x05"} {
		for _, name := range []string{"plugins/ajustes.yml", "world/data/x.dat", "foto.png"} {
			if got := kindOf(name, []byte(head+"resto")); got != KindProgram {
				t.Errorf("%s con %q: %q", name, head, got)
			}
		}
	}
	if got := kindOf("notas.txt", []byte("#!/bin/sh")); got != KindScript {
		t.Errorf("%q", got)
	}
}

func TestUsableNames(t *testing.T) {
	for _, name := range []string{"world/level.dat", "server.properties", "plugins/a b.jar", "world/ñandú.dat", "mods/a~1.jar"} {
		if !usable(name) {
			t.Errorf("no admite %q", name)
		}
	}
	for _, name := range []string{"", ".", "..", "../x.yml", "/x.yml", "a/../b.yml", `a\b.yml`, "a//b.yml", "C:/x.yml", "x.yml:ads", "con.yml", "a./b.yml", "a ",
		".colmena/x.json", ".Colmena/x.json", "COLMEN~1/x.json", "Server.properties", "server.propertie\u017f", "ser\u200bver.properties", "\u202egpj.exe",
		"server.jar", "run.sh", "libraries/a.txt", "Libraries/a.txt", "versions/a.json", "user_jvm_args.txt", "colmena.lock.json", "eula.txt",
		"plugins/x/id_rsa", "plugins/x/a.key", "logs/latest.log"} {
		if usable(name) {
			t.Errorf("admite %q", name)
		}
	}
}
