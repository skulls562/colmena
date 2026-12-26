package api

import (
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/gate"
)

// defaultPort es el que Minecraft supone si la dirección no lleva ninguno.
const defaultPort = ":25565"

// Desde dónde sirve la dirección de una ficha.
const (
	scopeInternet  = "internet"
	scopeLocal     = "local"
	scopePlayit    = "playit"
	scopeTailscale = "tailscale"
)

type codeView struct {
	inviteView
	// Code solo se ve al crearla. Ya va dentro de la dirección.
	Code string `json:"code"`
}

// inviteCard es la ficha «cómo conectarse», para enseñar, copiar o convertir en un QR.
type inviteCard struct {
	Name    string `json:"name"`
	Edition string `json:"edition"`
	// Software y MCVersion son lo instalado, vacíos si aún no se sabe.
	Software  string `json:"software"`
	MCVersion string `json:"mc_version"`
	// Address es la que hay que compartir y Scope, desde dónde sirve.
	Address string `json:"address"`
	Scope   string `json:"scope"`
	// LocalAddress es la de la red de casa, que siempre está.
	LocalAddress string `json:"local_address"`
	Mode         string `json:"mode"`
	OfflineMode  bool   `json:"offline_mode"`
	// Mods es el cargador que tienen que instalar los jugadores, vacío si no hace falta ninguno.
	Mods string `json:"mods,omitempty"`
	// Invite es el código recién creado; null al pedir la ficha sin crear ninguno.
	Invite *codeView `json:"invite"`
	// Steps son las instrucciones para el amigo y Text, lo mismo listo para pegar en un chat.
	Steps     []string `json:"steps"`
	StepCodes []string `json:"step_codes,omitempty"`
	Text      string   `json:"text"`
	// Warnings son para quien invita, no para compartir.
	Warnings     []string `json:"warnings"`
	WarningCodes []string `json:"warning_codes,omitempty"`
}

func (s *Server) getInvite(w http.ResponseWriter, r *http.Request) error {
	card, err := s.inviteCard(r)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, card.written())
	return nil
}

// makeInvite crea un código de la portería y devuelve la ficha con él dentro de la dirección.
func (s *Server) makeInvite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Label string `json:"label"`
		Hours *int   `json:"hours"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	card, err := s.inviteCard(r)
	if err != nil {
		return err
	}
	switch {
	case card.Mode != modeGate:
		return fault.Conflict("los códigos solo sirven con la portería; sin ella, comparte la ficha tal cual")
	case card.Scope != scopeInternet:
		return fault.Conflict("el código viaja en la dirección del túnel y este servidor no está publicado; comparte la ficha tal cual y aprueba la solicitud cuando llegue")
	}
	lasts := gate.DefaultInvite
	if in.Hours != nil {
		lasts = time.Duration(min(*in.Hours, 1<<16)) * time.Hour
	}
	id := r.PathValue("id")
	code, v, err := s.Access.Gate.Invite(r.Context(), id, in.Label, currentUser(r).Username, lasts)
	s.audited(r, "access.invite", id, shorten(in.Label), err)
	if err != nil {
		return err
	}
	card.Address = code + "." + card.Address
	card.Invite = &codeView{inviteView{v.ID, v.Label, v.ExpiresAt}, code}
	s.writeJSON(w, http.StatusCreated, card.written())
	return nil
}

func (s *Server) inviteCard(r *http.Request) (inviteCard, error) {
	inst, now, err := s.minecraft(r)
	if err != nil {
		return inviteCard{}, err
	}
	access, err := s.viewAccess(r)
	if err != nil {
		return inviteCard{}, err
	}
	sum, err := s.Minecraft.Inspector.Summary(r.Context(), now)
	if err != nil {
		return inviteCard{}, err
	}
	c := inviteCard{Name: inst.View().Name, Edition: "java", Software: sum.Installed.Software, MCVersion: sum.Installed.MCVersion,
		LocalAddress: strings.TrimSuffix(sum.Address, defaultPort), Scope: scopeLocal, Mode: access.Mode, OfflineMode: access.OfflineMode,
		Warnings: append([]string{}, access.Warnings...), WarningCodes: append([]string{}, access.WarningCodes...)}
	addWarn := func(text, code string) {
		c.Warnings = append(c.Warnings, text)
		c.WarningCodes = append(c.WarningCodes, code)
	}
	if loader, ok := isModded(c.Software); ok {
		c.Mods = loader
	}
	c.Address = c.LocalAddress
	if access.Tunnel.Enabled && access.Tunnel.Address != nil {
		c.Address, c.Scope = *access.Tunnel.Address, scopeInternet
		if !access.Tunnel.Open {
			addWarn("El túnel no está abierto ahora mismo: la dirección funcionará cuando el servidor esté encendido y el túnel, conectado.", "invite.tunnel_closed")
		}
	} else {
		// Sin túnel propio, la que sirve desde fuera: primero la de Playit (no pide instalar nada) y luego la de Tailscale.
		tailscale, playit, err := s.outsideAddresses(r.Context(), inst.ID(), now.Port)
		if err != nil {
			return inviteCard{}, err
		}
		switch {
		case playit != "":
			c.Address, c.Scope = playit, scopePlayit
			addWarn("La dirección de Playit solo funciona con el programa de Playit abierto en este equipo.", "invite.playit")
		case tailscale != "":
			c.Address, c.Scope = tailscale, scopeTailscale
			addWarn("La dirección de Tailscale solo les sirve a quienes compartas este equipo desde Tailscale.", "invite.tailscale")
		default:
			text, code := localWarning(sum.Address)
			addWarn(text, code)
		}
	}
	if access.RestartRequired {
		addWarn("Cambiaste quién puede entrar: vale desde el próximo reinicio.", "invite.restart_required")
	}
	return c, nil
}

func localWarning(address string) (string, string) {
	if a, err := netip.ParseAddrPort(address); err != nil || a.Addr().IsLoopback() {
		return "Esa dirección solo sirve en este equipo.", "invite.loopback"
	}
	return "Esa dirección solo sirve en tu misma red (la wifi de casa). Para amigos de fuera, publica el servidor con el túnel o reenvía el puerto en tu router y dales tu dirección pública.", "invite.local"
}

// written redacta las instrucciones. Salen de aquí y de los datos de la ficha: nada de lo que escriba un
// jugador acaba en ellas.
func (c inviteCard) written() inviteCard {
	game := "Abre Minecraft Java Edition"
	if c.MCVersion != "" {
		game += " " + c.MCVersion
	}
	c.Steps, c.StepCodes = []string{}, []string{}
	addStep := func(text, code string) {
		c.Steps = append(c.Steps, text)
		c.StepCodes = append(c.StepCodes, code)
	}
	if c.Mods != "" {
		addStep("Instala "+c.Mods+" y los mismos mods que el servidor: pídemelos.", "mods")
	}
	if c.Scope == scopeTailscale {
		addStep("Instala Tailscale, entra con tu cuenta y acepta la invitación que te mande.", "tailscale")
	}
	addStep(game+" y entra en Multijugador.", "open_game")
	addStep("Pulsa «Añadir servidor» y pon esta dirección: "+c.Address, "add_server")
	switch c.Mode {
	case modeGate:
		addStep("La primera vez saldrá «Servidor privado»: es normal. Avísame, te doy paso y vuelve a entrar.", "gate")
	case modeWhitelist:
		addStep("Dime antes tu nombre exacto de Minecraft para añadirte a la lista.", "whitelist")
	}
	if !c.OfflineMode {
		addStep("Hace falta una cuenta comprada de Minecraft Java.", "purchased_account")
	}
	var b strings.Builder
	b.WriteString("Te invito a mi servidor de Minecraft «" + c.Name + "».\n")
	for i, step := range c.Steps {
		b.WriteString("\n" + string(rune('1'+i)) + ". " + step)
	}
	if c.Scope == scopeLocal {
		b.WriteString("\n\nTienes que estar en la misma red que yo.")
	}
	if c.Invite != nil {
		b.WriteString("\n\nLa dirección es solo para ti y vale hasta el " + c.Invite.ExpiresAt.UTC().Format("02/01/2006 15:04") + " (UTC).")
	}
	c.Text = b.String()
	return c
}
