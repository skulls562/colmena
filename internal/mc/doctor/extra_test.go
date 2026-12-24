package doctor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/console"
)

// Un Paper 1.20.6 al que se le dio un mundo de 1.21.11, tal como lo dejó la consola.
func TestRealWorldFromANewerVersion(t *testing.T) {
	w, inst := direct(t)
	for _, l := range loadTSV(t, "paper-1.20.6-world-newer.tsv") {
		w.ingest(inst, l.Text)
	}
	got := w.snapshot()
	if len(got) != 1 || got[0].Rule != "world_newer" || got[0].Severity != Bad || got[0].Count < 3 {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got[0].Examples[0], "Server attempted to load chunk saved with newer version of minecraft! 4671 > 3839") {
		t.Errorf("%q", got[0].Examples)
	}
}

// La salida de un Paper 1.21.11 con eula=false, con la consola de verdad.
func TestRealEULA(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "paper-1.21.11-eula.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, inst := direct(t)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		w.ingest(inst, strings.TrimRight(line, "\r"))
	}
	got := w.snapshot()
	if len(got) != 1 || got[0].Rule != "eula" || got[0].Fixes[0].Action != "accept_eula" || !got[0].Fixes[0].Danger {
		t.Fatalf("%+v", got)
	}
}

// A una línea a la que le falta el principio (muy larga) no se le hace caso: podría ser texto de un jugador.
func TestPartialLinesAreIgnored(t *testing.T) {
	w, inst := direct(t)
	sink := &sink{}
	w.d.opts.Sinks = []Sink{sink}
	for _, text := range []string{
		"[10:00:00 INFO]: Amigo joined the game",
		"[10:00:00 WARN]: **** FAILED TO BIND TO PORT!",
		"java.lang.OutOfMemoryError: Java heap space",
	} {
		w.onLine(console.Line{TS: time.Now().UnixMilli(), Level: inst.parser.Parse(text, true).Level, Text: text, Whole: false})
	}
	if len(w.snapshot()) != 0 || len(sink.joins) != 0 {
		t.Errorf("incidentes %v, entradas %v", incidentRules(w), sink.joins)
	}
	// Con la línea entera, sí.
	w.ingest(inst, "[10:00:00 INFO]: Amigo joined the game")
	if !slices.Equal(sink.joins, []string{"Amigo"}) {
		t.Errorf("%v", sink.joins)
	}
}

// El chat nunca llega al historial de jugadores, ni siquiera con el texto de una entrada.
func TestChatNeverFeedsThePlayerHistory(t *testing.T) {
	w, inst := direct(t)
	sink := &sink{}
	w.d.opts.Sinks = []Sink{sink}
	w.ingest(inst, "[10:00:00 INFO]: <Amigo> Otro joined the game")
	w.ingest(inst, "[10:00:00 INFO]: <Amigo> Otro left the game")
	w.onLine(console.Line{TS: 1, Level: console.LevelCommand, Text: "[10:00:00 INFO]: Otro joined the game", Whole: true})
	w.onLine(console.Line{TS: 1, Level: console.LevelChat, Text: "[10:00:00 INFO]: Otro joined the game", Whole: true})
	if len(sink.joins)+len(sink.leaves) != 0 {
		t.Errorf("%v %v", sink.joins, sink.leaves)
	}
}

// Las reglas que miran la salida de Java sin cabecera no valen para una línea con la cabecera del servidor
// que solo la contiene en medio, ni para un texto que solo la menciona.
func TestTraceRulesAreAnchored(t *testing.T) {
	for _, text := range []string{
		"hola java.lang.UnsupportedClassVersionError: x has been compiled by a more recent version of the Java Runtime (class file version 65.0), this version of the Java Runtime only recognizes class file versions up to 61.0",
		"un mensaje con java.lang.NoClassDefFoundError: net/minecraft/client/Minecraft en medio",
		"yo digo org.spongepowered.asm.mixin.throwables.MixinApplyError: x",
		"Amigo: Cannot load class net.minecraft.client.X in environment type SERVER",
		"Amigo says Server attempted to load chunk saved with newer version of minecraft! 5 > 4",
		"[10:00:00 ERROR]: yo digo InvalidInjectionException",
	} {
		w, inst := direct(t)
		w.ingest(inst, text)
		for _, in := range w.snapshot() {
			if in.Rule != "error" {
				t.Errorf("%q creó %s", text, in.Rule)
			}
		}
	}
	// Envuelta en otras excepciones, sí vale.
	for text, rule := range map[string]string{
		"org.bukkit.plugin.InvalidPluginException: java.lang.UnsupportedClassVersionError: x/Y has been compiled by a more recent version of the Java Runtime (class file version 65.0), this version of the Java Runtime only recognizes class file versions up to 61.0": "java_version",
		"Caused by: java.lang.NoClassDefFoundError: net/minecraft/client/gui/Screen":                                           "client_mod",
		"Caused by: org.spongepowered.asm.mixin.injection.throwables.InvalidInjectionException: Critical injection failure: x": "mixin",
	} {
		w, inst := direct(t)
		w.ingest(inst, text)
		if got := incidentRules(w); !slices.Equal(got, []string{rule}) {
			t.Errorf("%q dio %v; quería %s", text, got, rule)
		}
	}
}

func TestCrashReportDetailsHideIPs(t *testing.T) {
	w, inst := direct(t)
	dir := filepath.Join(inst.dir, "crash-reports")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	report := "Description: Fallo de red con 203.0.113.9:25565\n\njava.net.ConnectException: Connection refused: /198.51.100.7:25565\n"
	if err := os.WriteFile(filepath.Join(dir, "crash-2026-12-24_10.00.00-server.txt"), []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	w.poll()
	in := w.snapshot()[0]
	if strings.Contains(in.Detail, "203.0.113.9") || strings.Contains(in.Detail, "198.51.100.7") || !strings.Contains(in.Detail, "[ip]") {
		t.Errorf("%q", in.Detail)
	}
}

func TestCrashReportsFolderMustBeAFolderAndFutureDatesAreIgnored(t *testing.T) {
	w, inst := direct(t)
	dir := filepath.Join(inst.dir, "crash-reports")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "crash-2099-01-01_00.00.00-server.txt")
	if err := os.WriteFile(name, []byte("Description: del futuro\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(48 * time.Hour)
	if err := os.Chtimes(name, future, future); err != nil {
		t.Fatal(err)
	}
	w.poll()
	if len(w.snapshot()) != 0 {
		t.Error("una fecha del futuro no vale")
	}
	// Un archivo en lugar de la carpeta.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.poll()
	if len(w.snapshot()) != 0 {
		t.Error("nada que ver")
	}
}

func TestSeenReportsAreBounded(t *testing.T) {
	w, _ := direct(t)
	for i := range maxSeen + 10 {
		w.seenReports[string(rune('a'+i%26))+strings.Repeat("x", i)] = true
	}
	w.poll()
	if len(w.seenReports) > maxSeen {
		t.Errorf("%d", len(w.seenReports))
	}
}

// Un Fabric y un NeoForge de verdad, arrancando y respondiendo a unas órdenes: sus cabeceras son
// distintas de las de Paper y no deben dar ni un incidente.
func TestRealFabricAndNeoForgeStartupAreQuiet(t *testing.T) {
	for _, name := range []string{"fabric-1.21.11-console.tsv", "neoforge-1.21.1-console.tsv"} {
		w, inst := direct(t)
		lines := loadTSV(t, name)
		if len(lines) < 40 {
			t.Fatalf("%s: solo %d líneas", name, len(lines))
		}
		framed := 0
		for _, l := range lines {
			if l.Level == console.LevelCommand || l.Level == console.LevelSystem {
				continue
			}
			w.ingest(inst, l.Text)
			if line, ok := classify(inst.parser.Parse(l.Text, true).Level, l.Text); ok && line.Framed {
				framed++
			}
		}
		if got := incidentRules(w); len(got) != 0 {
			t.Errorf("%s: un arranque normal no da incidentes: %v", name, got)
		}
		if framed < 20 {
			t.Errorf("%s: la cabecera real no se reconoció (%d líneas)", name, framed)
		}
	}
}
