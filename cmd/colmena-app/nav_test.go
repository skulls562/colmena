package main

import "testing"

func TestJudgeOnlyLetsThePanelIn(t *testing.T) {
	const panel = "http://127.0.0.1:8420"
	for target, want := range map[string]verdict{
		"http://127.0.0.1:8420/":                   allow,
		"HTTP://127.0.0.1:8420/setup#codigo=A":     allow,
		"https://127.0.0.1:8420/":                  block,
		"http://127.0.0.1:8421/":                   block,
		"http://127.0.0.1:8420@evil.example/":      block,
		"http://127.0.0.1:8420.evil.example/":      block,
		"https://www.minecraft.net/eula":           outside,
		"http://usuario:clave@evil.example/":       block,
		"file:///C:/Windows/System32/calc.exe":     block,
		"ms-settings:":                             block,
		"javascript:alert(1)":                      block,
		"data:text/html,hola":                      block,
		"about:blank":                              block,
		"\\\\servidor\\carpeta":                    block,
		"search-ms:query=x&crumb=location:\\\\x\\": block,
		"": block,
	} {
		if got := judge(panel, target); got != want {
			t.Errorf("%q = %d, se esperaba %d", target, got, want)
		}
	}
}
