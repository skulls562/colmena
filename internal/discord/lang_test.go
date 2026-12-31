package discord

import (
	"testing"
)

func TestLangOf(t *testing.T) {
	for locale, want := range map[string]lang{"": "es", "es-ES": "es", "es-419": "es", "en-US": "en", "en-GB": "en", "fr": "en"} {
		if got := langOf(locale); got != want {
			t.Errorf("%q = %q", locale, got)
		}
	}
}

func TestAnswersInTheLanguageOfWhoAsks(t *testing.T) {
	s, _, links := panelSession(t)
	s.locale = "en-US"
	has(t, s.command("d1", "estado", nil), "running", "2 players", "stopped")
	has(t, s.command("d1", "jugadores", map[string]string{"servidor": "Creativo"}), "offline")
	has(t, s.command("d9", "estado", nil), "not linked", "/vincular")
	has(t, s.command("d9", "vincular", map[string]string{"codigo": "nada"}), "expired")
	v := s.panel("d1")
	has(t, v.raw, `"label":"Start"`, `"label":"Stop"`, "For your friends", "On your network", "2 / 20 online")
	lacks(t, v.raw, "Encender", "Para tus amigos", "conectados")
	v = s.press("d1", "p:stop:s1", private)
	has(t, v.raw, "Are you sure", "2 players")
	has(t, s.press("d1", v.button(t, "y:stop:s1:").ID, private).raw, "Stopping")
	s.locale = "es-ES"
	has(t, s.command("d1", "estado", nil), "encendido")
	if got := links.langFor(t.Context(), "d1"); got != "es" {
		t.Errorf("idioma recordado = %q", got)
	}
}

func TestAlertsUseTheRememberedLanguage(t *testing.T) {
	s, _, _ := panelSession(t)
	dmReplies(s.f)
	for user, locale := range map[string]string{"d1": "en-GB", "d2": "es-ES"} {
		s.locale = locale
		s.click(user, "p:alerts:s1", private)
		s.admitted()
		s.dms(1)
		s.followup()
		s.edited()
	}
	s.bot.Observe(Event{Server: "s1", Kind: EventCrashed})
	got := s.dms(2)
	has(t, got["d1"].raw, "crashed", "Open panel", "Start again")
	has(t, got["d2"].raw, "fallo", "Abrir panel")
}

func TestPinnedPanelKeepsTheLanguageOfWhoPinnedIt(t *testing.T) {
	s, _, _ := panelSession(t)
	shared := pin(t, s)
	s.locale = "en-US"
	has(t, s.press("d2", "p:refresh:s1", shared).raw, "Encender", "Para tus amigos")
	has(t, s.reply("d2", "p:start:s1", shared).raw, "permiso") // la negativa de la API llega tal cual
}
