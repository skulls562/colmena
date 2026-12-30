package main

import (
	"net/netip"
	"net/url"
	"strings"
)

// googlePath es el pase hacia Google del panel (auth.BrowserStartPath).
const googlePath = "/api/google/go"

type verdict int

const (
	block verdict = iota
	allow
	outside // se abre en el navegador de siempre
)

// judge decide qué hacer con una dirección a la que quiere ir la ventana: dentro solo entra el panel. Una página de
// fuera, aquí y sin barra de direcciones, podría hacerse pasar por él.
func judge(panel, target string) verdict {
	home, err := url.Parse(panel)
	if err != nil {
		return block
	}
	to, err := url.Parse(target)
	if err != nil || to.User != nil || to.Host == "" {
		return block
	}
	if strings.EqualFold(to.Scheme, home.Scheme) && strings.EqualFold(to.Host, home.Host) {
		if to.Path == googlePath {
			return outside // Google no admite ventanas incrustadas y la cuenta ya abierta está en el navegador
		}
		return allow
	}
	// Otro programa de este equipo no es una página de internet: no hay nada suyo que abrir desde el panel.
	if (to.Scheme == "https" || to.Scheme == "http") && !isLocalHost(to.Hostname(), home.Hostname()) {
		return outside
	}
	return block
}

// isGoogleStep: la dirección es el pase hacia Google de este panel, solo con su parámetro k alfanumérico.
func isGoogleStep(panel, target string) bool {
	to, err := url.Parse(target)
	if err != nil || to.RawPath != "" || to.Path != googlePath || to.Fragment != "" || judge(panel, target) != outside {
		return false
	}
	if !strings.HasPrefix(strings.ToLower(target), strings.ToLower(panel)+"/") {
		return false
	}
	key, ok := strings.CutPrefix(to.RawQuery, "k=")
	if !ok || len(key) == 0 || len(key) > 64 {
		return false
	}
	for i := range len(key) {
		c := key[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func isLocalHost(host, home string) bool {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if h == "" || strings.EqualFold(h, strings.TrimSuffix(home, ".")) || h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
	}
	return false
}
