package template

import (
	"strings"
	"testing"

	"github.com/skulls562/colmena/templates"
)

func minecraft(t *testing.T) *Template {
	t.Helper()
	c, err := LoadCatalog(templates.FS)
	if err != nil {
		t.Fatal(err)
	}
	tpl, ok := c.Get("minecraft-java")
	if !ok || !tpl.Supported() {
		t.Fatal("falta la plantilla de Minecraft o no arranca aquí")
	}
	return tpl
}

// Principios de línea que escribieron servidores de verdad de cada familia.
var minecraftPrefixes = map[string]string{
	"Vanilla y Fabric": "[00:41:44] [Server thread/INFO]: ",
	"Paper":            "[00:39:42 INFO]: ",
	"NeoForge y Forge": "[00:43:31] [Server thread/INFO] [minecraft/DedicatedServer]: ",
	"Forge antiguo":    "[24dic.2026 00:43:31.123] [Server thread/INFO] [net.minecraft.server.dedicated.DedicatedServer/]: ",
}

func TestMinecraftPatterns(t *testing.T) {
	p := minecraft(t).Patterns()
	for family, prefix := range minecraftPrefixes {
		for _, line := range []string{`Done (10.394s)! For help, type "help"`, `Done (3,646s)! For help, type "help" or "?"`} {
			if !p.Ready.MatchString(prefix + line) {
				t.Errorf("%s: no reconoce %q", family, line)
			}
		}
		for _, line := range []string{
			`Done preparing level "world" (2.265s)`, `[Server] Done (1s)! For help`, `<Ana> Done (1.0s)! For help, type "help"`, `* Ana Done (1.0s)!`,
			`[Not Secure] [Ana] Done (1.0s)! For help`,
		} {
			if p.Ready.MatchString(prefix + line) {
				t.Errorf("%s: %q no es el aviso de listo", family, line)
			}
		}
		for line, want := range map[string]string{
			"Ana_99 joined the game": "Ana_99", "System chat: Ana_99 joined the game": "Ana_99", ".Bedrock joined the game": ".Bedrock",
			"Ana (formerly known as Eva) joined the game": "Ana", "* Ana joined the game": "", "[Ana] Leo joined the game": "", "<Ana> Leo joined the game": "",
			"Ana joined the game!": "",
		} {
			got := ""
			if m := p.Join.FindStringSubmatch(prefix + line); m != nil {
				got = m[p.Join.SubexpIndex("player")]
			}
			if got != want {
				t.Errorf("%s: %q → %q", family, line, got)
			}
		}
		if m := p.Leave.FindStringSubmatch(prefix + "System chat: Ana left the game"); m == nil || m[p.Leave.SubexpIndex("player")] != "Ana" {
			t.Errorf("%s: salida %v", family, m)
		}
		for _, line := range []string{"<Ana> hola", "[Not Secure] <Ana> hola"} {
			if m := p.Chat.FindStringSubmatch(prefix + line); m == nil || m[p.Chat.SubexpIndex("player")] != "Ana" || m[p.Chat.SubexpIndex("message")] != "hola" {
				t.Errorf("%s: chat %q → %v", family, line, m)
			}
		}
		for line, want := range map[string][2]string{
			"System chat: There are 3 of a max of 20 players online: Ana, Leo, Eva": {"3", "20"}, "There are 0/20 players online:": {"0", "20"},
			"There are 1 of a max 20 players online: Ana": {"1", "20"},
		} {
			m := p.Metrics[0].FindStringSubmatch(prefix + line)
			if m == nil || m[1] != want[0] || m[2] != want[1] {
				t.Errorf("%s: %q → %v", family, line, m)
			}
		}
		for word, want := range map[string]string{"INFO": "info", "WARN": "warn", "ERROR": "error", "FATAL": "error"} {
			line := strings.Replace(prefix, "INFO", word, 1) + "algo"
			m := p.Level.FindStringSubmatch(line)
			if m == nil || p.Levels[strings.ToLower(m[1])] != want {
				t.Errorf("%s: nivel de %q → %v", family, line, m)
			}
		}
	}
}

func TestMinecraftCommands(t *testing.T) {
	tpl := minecraft(t)
	for _, c := range []struct {
		key    string
		values map[string]any
		want   string
	}{
		{"say", map[string]any{"text": "Hola ñandú"}, "say Hola ñandú"},
		{"save_all", nil, "save-all"},
		{"time", map[string]any{"value": "night"}, "time set night"},
		{"gamemode", map[string]any{"value": "creative", "player": "Ana_99"}, "gamemode creative Ana_99"},
		{"whitelist_add", map[string]any{"player": ".Bedrock"}, "whitelist add .Bedrock"},
		{"whitelist_on", nil, "whitelist on"},
		{"tp", map[string]any{"player": "Ana", "target": "Leo"}, "tp Ana Leo"},
		{"ban", map[string]any{"player": "Ana", "reason": "trampas"}, "ban Ana trampas"},
	} {
		command, ok := tpl.Command(c.key)
		if !ok {
			t.Errorf("falta %s", c.key)
			continue
		}
		if got, err := command.Render(c.values); err != nil || got != c.want {
			t.Errorf("%s: %q, %v", c.key, got, err)
		}
	}
	for _, key := range []string{"op", "deop", "kick", "ban", "pardon", "whitelist_add", "whitelist_remove"} {
		command, ok := tpl.Command(key)
		if !ok {
			t.Fatalf("falta %s", key)
		}
		for _, bad := range []string{"", "@a", "@e[type=player]", "Ana Leo", "Ana\nstop", strings.Repeat("a", 17), "../x", "Ana;stop"} {
			if got, err := command.Render(map[string]any{"player": bad}); err == nil {
				t.Errorf("%s con %q dio %q", key, bad, got)
			}
		}
	}
}

func TestMinecraftBackupWaitsForTheGame(t *testing.T) {
	hooks := minecraft(t).Backup.Before
	last := hooks[len(hooks)-1]
	for line, want := range map[string]bool{
		"[00:39:46 INFO]: System chat: Saved the game": true, "[00:41:48] [Server thread/INFO]: Saved the world": true,
		"[00:39:46 INFO]: System chat: Saving the game (this may take a moment!)": false, "[00:39:46 INFO]: System chat: Automatic saving is now disabled": false,
	} {
		if last.Confirms(line) != want {
			t.Errorf("%q → %v", line, !want)
		}
		if last.Rejects(line) {
			t.Errorf("%q no es un fallo", line)
		}
	}
	// Así contesta Folia.
	if !last.Rejects("[01:05:58 INFO]: System chat: Unknown or incomplete command. See below for error") {
		t.Error("debe dejar de esperar")
	}
}
