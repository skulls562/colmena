package app

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/discord"
)

func TestResetPasswordUnlinksDiscord(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := CreateAdmin(ctx, dir, "admin", "una clave inicial larga"); err != nil {
		t.Fatal(err)
	}
	c, err := open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	u, err := c.store.UserByName(ctx, "admin")
	if err != nil {
		c.close()
		t.Fatal(err)
	}
	both := func(c *core) []*discord.Links {
		return []*discord.Links{discord.NewLinks(c.store), discord.NewSharedLinks(c.store)}
	}
	for _, links := range both(c) {
		code, _ := links.NewCode(u.ID)
		if _, err := links.Redeem(ctx, code, "dc-admin", "Admin"); err != nil {
			c.close()
			t.Fatal(err)
		}
	}
	c.close()

	if _, err := ResetPassword(ctx, dir, "admin", "otra clave distinta y larga", false); err != nil {
		t.Fatal(err)
	}
	c, err = open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	for _, links := range both(c) {
		if got, err := links.Account(ctx, "dc-admin"); err != nil || got != "" {
			t.Fatalf("el vínculo sobrevivió a ResetPassword: %q %v", got, err)
		}
	}
}

func TestRunClosedDoesNotStartDiscordAndShutsDownCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	c, err := open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	// Valor ilegible a propósito: si bot.Start llegara a ejecutarse en modo Closed, avisaría en el registro
	// y nunca intentaría salir a Internet.
	if err := c.store.SetSetting(ctx, "discord.token", "esto no es un secreto"); err != nil {
		c.close()
		t.Fatal(err)
	}
	c.close()

	var logs bytes.Buffer
	ready := false
	err = Run(ctx, Config{
		DataDir: dir,
		Listen:  "127.0.0.1:0",
		Closed:  true,
		Version: "prueba",
		Log:     slog.New(slog.NewTextHandler(&logs, nil)),
		Ready:   func(net.Addr, bool, string) { ready = true; cancel() },
	})
	if err != nil || !ready {
		t.Fatalf("Run(Closed) = %v, ready=%v", err, ready)
	}
	if strings.Contains(logs.String(), "Discord") {
		t.Fatalf("en modo Closed arrancó el bot de Discord:\n%s", logs.String())
	}
}
