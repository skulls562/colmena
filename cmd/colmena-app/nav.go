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

// isGoogleStep: la dirección es el pase hacia Google de este panel.
func isGoogleStep(panel, target string) bool {
	to, err := url.Parse(target)
	return err == nil && to.Path == googlePath && judge(panel, target) == outside && strings.HasPrefix(strings.ToLower(target), strings.ToLower(panel)+"/")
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
