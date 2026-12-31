package discord

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCodesAreSingleUseExpireAndArePerAccount(t *testing.T) {
	ctx, store := context.Background(), memSettings{}
	l := NewLinks(store)
	now := time.Now()
	l.now = func() time.Time { return now }

	code, expires := l.NewCode("ana")
	if len(strings.ReplaceAll(code, "-", "")) < 10 || expires.Sub(now) != codeTTL {
		t.Fatalf("código %q hasta %v", code, expires)
	}
	if id, err := l.Redeem(ctx, code, "d1", "Ana"); err != nil || id != "ana" {
		t.Fatal(id, err)
	}
	if _, err := l.Redeem(ctx, code, "d2", "Otro"); !errors.Is(err, ErrCode) {
		t.Fatal("el código sirvió dos veces")
	}
	old, _ := l.NewCode("beto")
	fresh, _ := l.NewCode("beto")
	if _, err := l.Redeem(ctx, old, "d2", "b"); !errors.Is(err, ErrCode) {
		t.Fatal("el código anterior seguía valiendo")
	}
	now = now.Add(codeTTL + time.Second)
	if _, err := l.Redeem(ctx, fresh, "d2", "b"); !errors.Is(err, ErrCode) {
		t.Fatal("valió caducado")
	}
	for k, v := range store {
		if strings.Contains(v, strings.ReplaceAll(code, "-", "")) || k != ownPrefix+settingLinks {
			t.Fatalf("guardado %s = %s", k, v)
		}
	}
}

// La central recibe la huella del código antes que nadie lo escriba. Con 50 bits se podría sacar el código de ella (basta
// una tabla hecha antes); con 80, no.
func TestSharedCodesCannotBeGuessedFromTheirHash(t *testing.T) {
	ctx, l := context.Background(), NewSharedLinks(memSettings{})
	code, _ := l.NewCode("ana")
	if n := len(strings.ReplaceAll(code, "-", "")); n < 16 || len(code) > maxCodeInput {
		t.Fatalf("el código compartido tiene %d letras", n)
	}
	if id, err := l.Redeem(ctx, strings.ToLower(code), "d1", "Ana"); err != nil || id != "ana" {
		t.Fatal(id, err)
	}
}

func TestLinksSurviveRestartsAndStayOneToOne(t *testing.T) {
	ctx, store := context.Background(), memSettings{}
	l := NewLinks(store)
	link(t, l, "ana", "d1")
	link(t, l, "ana", "d2") // la cuenta cambia de persona
	link(t, l, "beto", "d2")
	link(t, l, "beto", "d3")
	link(t, l, "ana", "d3") // y la persona, de cuenta
	l = NewLinks(store)
	for user, want := range map[string]string{"d1": "", "d2": "", "d3": "ana"} {
		if got, err := l.Account(ctx, user); err != nil || got != want {
			t.Errorf("%s = %q %v", user, got, err)
		}
	}
	if got, ok, err := l.Of(ctx, "ana"); err != nil || !ok || got.DiscordID != "d3" || got.DiscordName != "d3" {
		t.Fatal(got, ok, err)
	}
	code, _ := l.NewCode("ana")
	if err := l.Unlink(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.Account(ctx, "d3"); got != "" {
		t.Fatal("seguía vinculado")
	}
	if _, err := l.Redeem(ctx, code, "d3", "x"); !errors.Is(err, ErrCode) {
		t.Fatal("el código pendiente seguía valiendo al desvincular")
	}
}

func TestGuessingCodesIsLimited(t *testing.T) {
	ctx := context.Background()
	l := NewLinks(memSettings{})
	now := time.Now()
	l.now = func() time.Time { return now }
	for range maxTries {
		if _, err := l.Redeem(ctx, "AAAAAAAAAA", "d1", "x"); !errors.Is(err, ErrCode) {
			t.Fatal(err)
		}
	}
	code, _ := l.NewCode("ana")
	if _, err := l.Redeem(ctx, code, "d1", "x"); !errors.Is(err, ErrTries) {
		t.Fatal("se puede seguir probando:", err)
	}
	now = now.Add(tryWindow + time.Second)
	code, _ = l.NewCode("ana")
	if _, err := l.Redeem(ctx, code, "d1", "x"); err != nil {
		t.Fatal(err)
	}
}

func TestRedeemRejectsOversizedCodeEmptyIDAndSanitizesName(t *testing.T) {
	ctx, store := context.Background(), memSettings{}
	l := NewLinks(store)
	if _, err := l.Redeem(ctx, "ABCDE-FGHIJ", "", "nadie"); !errors.Is(err, ErrCode) {
		t.Fatalf("discordID vacío: %v", err)
	}
	huge := strings.Repeat("A", 10000)
	for range maxTries {
		if _, err := l.Redeem(ctx, huge, "d1", "x"); !errors.Is(err, ErrCode) {
			t.Fatalf("código enorme: %v", err)
		}
	}
	if _, err := l.Redeem(ctx, huge, "d1", "x"); !errors.Is(err, ErrTries) {
		t.Fatalf("código enorme no contó en el límite: %v", err)
	}
	code, _ := l.NewCode("ana")
	dirty := strings.Repeat("ñ", 100) + "\r\nadmin"
	if _, err := l.Redeem(ctx, code, "d2", dirty); err != nil {
		t.Fatal(err)
	}
	got, ok, err := l.Of(ctx, "ana")
	if err != nil || !ok {
		t.Fatal(got, ok, err)
	}
	if len([]rune(got.DiscordName)) > maxDiscordName || strings.ContainsAny(got.DiscordName, "\r\n") {
		t.Fatalf("nombre sin sanear: %q", got.DiscordName)
	}
}
