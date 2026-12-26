package api

import (
	"context"
	"net/http"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/template"
)

// Firewall es la regla que deja entrar a los jugadores de la red local.
type Firewall interface {
	Allowed(ctx context.Context, games []int) (bool, error)
	Allow(ctx context.Context, games []int) error
}

// firewallAsked recuerda que ya se pidió permiso una vez: la segunda la decide la persona.
const firewallAsked = "firewall.asked"

type firewallView struct {
	Supported bool `json:"supported"`
	Allowed   bool `json:"allowed"`
	Asked     bool `json:"asked"`
	// Local indica que se pide desde el equipo de Colmena, el único donde sale el aviso de Windows.
	Local bool `json:"local"`
}

// gamePorts son los puertos TCP de los servidores que hay.
func (s *Server) gamePorts() []int {
	var out []int
	for _, inst := range s.Manager.List() {
		for _, p := range inst.Ports {
			if p.Protocol != template.ProtocolUDP {
				out = append(out, p.Port)
			}
		}
	}
	return out
}

func (s *Server) getFirewall(w http.ResponseWriter, r *http.Request) error {
	v := firewallView{Supported: s.Firewall != nil, Local: sameDesk(r)}
	if v.Supported {
		asked, err := s.Store.Setting(r.Context(), firewallAsked)
		if err != nil {
			return err
		}
		v.Asked = asked != ""
		if v.Allowed, err = s.Firewall.Allowed(r.Context(), s.gamePorts()); err != nil {
			return err
		}
	}
	s.writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) allowFirewall(w http.ResponseWriter, r *http.Request) error {
	if s.Firewall == nil || !sameDesk(r) {
		return fault.Conflict("el permiso solo se puede dar desde el mismo equipo Windows donde está Colmena")
	}
	if err := s.Store.SetSetting(r.Context(), firewallAsked, "1"); err != nil {
		return err
	}
	err := s.Firewall.Allow(r.Context(), s.gamePorts())
	s.audited(r, "firewall.allow", "", "", err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}
