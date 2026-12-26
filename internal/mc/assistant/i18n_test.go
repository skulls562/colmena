package assistant

import (
	"context"
	"strings"
	"testing"

	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/versions"
)

func TestPromptLanguage(t *testing.T) {
	ctx := WithLang(context.Background(), "en-US")
	if got := langOf(ctx, ""); got != "en" {
		t.Fatalf("langOf(en-US) = %q, want en", got)
	}
	if got := langOf(context.Background(), ""); got != "es" {
		t.Fatalf("langOf(default) = %q, want es", got)
	}
	if !strings.Contains(chatPrompt(versions.Paper, "en"), "English") {
		t.Fatal("chatPrompt(en) should ask the model to reply in English")
	}
	if strings.Contains(chatPrompt(versions.Paper, "es"), "Answer in clear, brief English") {
		t.Fatal("chatPrompt(es) should stay in Spanish")
	}
	if !strings.Contains(planPrompt("en"), "English") {
		t.Fatal("planPrompt(en) should ask the model to reply in English")
	}
}

func TestCodedMetadata(t *testing.T) {
	for kind, byStyle := range recipes {
		for style, picks := range byStyle {
			for _, p := range picks {
				if p.code == "" {
					t.Fatalf("recipe %s/%s/%s missing code", kind, style, p.slug)
				}
			}
		}
	}
	if _, code := (saved{}).missingWithCode(); code != "missing.disabled" {
		t.Fatalf("disabled missing code = %q", code)
	}
	if _, code := (saved{Settings: Settings{Enabled: true}}).missingWithCode(); code != "missing.model" {
		t.Fatalf("model missing code = %q", code)
	}
	if _, code := (saved{Settings: Settings{Enabled: true, Provider: Anthropic, Model: "claude"}}).missingWithCode(); code != "missing.anthropic_key" {
		t.Fatalf("anthropic key missing code = %q", code)
	}
	tgt, err := content.TargetFor(versions.Paper, "1.21.4")
	if err != nil {
		t.Fatal(err)
	}
	_, code, params := doubtCode(tgt, "OtherName", ContentRef{Name: "Chunky", Downloads: 100})
	if code != "doubt.closest_and_few" || params["asked"] != "OtherName" {
		t.Fatalf("doubtCode = (%q, %v)", code, params)
	}
}
