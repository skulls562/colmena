package doctor

import (
	"strconv"
	"strings"

	"github.com/skulls562/colmena/internal/mc/players"
)

// FixEnv es la situación de la instancia que hace falta para proponer arreglos con números buenos.
type FixEnv struct {
	// Phase es la fase de la instancia (players.PhaseRunning…).
	Phase string
	// RAMMB es la memoria del juego y HostRAMMB la de todo el equipo; 0 si no se sabe.
	RAMMB, HostRAMMB int
	Port             int
	// ViewDistance es la actual de server.properties, 0 si no se sabe.
	ViewDistance int
	OfflineMode  bool
}

// Fix es un arreglo propuesto: una acción del catálogo cerrado con sus datos. El doctor nunca lo
// aplica; la persona lo hace con POST …/minecraft/actions/run, mandando Command tal cual.
type Fix struct {
	Action string            `json:"action"`
	Code   string            `json:"code,omitempty"`
	Title  string            `json:"title"`
	Detail string            `json:"detail,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	// Command es el texto exacto de lo que se haría; vacío si faltan datos (ver Needs).
	Command string `json:"command,omitempty"`
	Danger  bool   `json:"danger"`
	Admin   bool   `json:"admin_only"`
	// Needs son los datos que la persona debe poner antes de poder aplicarlo.
	Needs     []string `json:"needs,omitempty"`
	Available bool     `json:"available"`
	WhyNot    string   `json:"why_not,omitempty"`
	Warning   string   `json:"warning,omitempty"`
}

// WithCode devuelve una copia del arreglo con su identificador de texto para traducción.
func (f Fix) WithCode(code string) Fix {
	f.Code = code
	return f
}

// propose arma un arreglo comprobándolo con el mismo catálogo que ejecuta las acciones.
func propose(env FixEnv, action, title, detail string, params map[string]string) Fix {
	a, _ := players.Lookup(action)
	f := Fix{Action: action, Title: title, Detail: detail, Params: params, Admin: a.Admin}
	f.Available, f.WhyNot = players.Availability(a, env.Phase)
	p, err := players.Prepare(action, params, players.Env{Phase: env.Phase, OfflineMode: env.OfflineMode})
	if err != nil {
		for _, param := range a.Params {
			if _, given := params[param.Key]; !given && !param.Optional {
				f.Needs = append(f.Needs, param.Key)
			}
		}
		return f
	}
	f.Command, f.Danger, f.Warning = p.Command, p.Danger, p.Warning
	return f
}

const ramStep = 256

func roundDown(n int) int { return n / ramStep * ramStep }

// moreRAM propone subir la memoria sin pasarse de tres cuartos de la del equipo.
func moreRAM(env FixEnv) (int, bool) {
	if env.RAMMB <= 0 {
		return 0, false
	}
	limit := 16384
	if env.HostRAMMB > 0 {
		limit = roundDown(env.HostRAMMB * 3 / 4)
	}
	next := min(roundDown(env.RAMMB*3/2), limit)
	return next, next >= env.RAMMB+ramStep
}

// lessRAM propone bajar la memoria a la mitad, sin pasar de la mitad de la del equipo.
func lessRAM(env FixEnv) (int, bool) {
	if env.RAMMB <= 0 {
		return 0, false
	}
	next := env.RAMMB / 2
	if env.HostRAMMB > 0 {
		next = min(next, env.HostRAMMB/2)
	}
	next = max(512, roundDown(next))
	return next, next < env.RAMMB
}

func lowerView(env FixEnv) (Fix, bool) {
	if env.ViewDistance != 0 && env.ViewDistance <= 8 {
		return Fix{}, false
	}
	return propose(env, "view_distance", "Bajar la distancia de vista a 8", "Con menos chunks por jugador el servidor va más ligero. Se nota al reiniciar.",
		map[string]string{"n": "8"}).WithCode("lower_view"), true
}

// fixesFor propone los arreglos de un incidente con la situación de la instancia.
func fixesFor(r *record, env FixEnv) []Fix {
	fixes := []Fix{}
	switch r.rule {
	case "oom":
		fixes = append(fixes, memoryFixes(env)...)
	case "crash_report":
		if strings.Contains(r.vars["exception"], "OutOfMemoryError") {
			fixes = append(fixes, memoryFixes(env)...)
		}
	case "jvm_memory":
		if mb, ok := lessRAM(env); ok {
			fixes = append(fixes, propose(env, "set_ram", "Bajar la memoria del juego a "+strconv.Itoa(mb)+" MB",
				"Java no pudo reservar tanta memoria en este equipo.", map[string]string{"mb": strconv.Itoa(mb)}).WithCode("ram_lower_jvm"))
		}
	case "eula":
		fixes = append(fixes, propose(env, "accept_eula", "Aceptar el EULA de Minecraft",
			"Solo si has leído https://aka.ms/MinecraftEULA y estás de acuerdo.", nil).WithCode("accept_eula"))
	case "port":
		if env.Port > 0 && env.Port < 65535 {
			next := strconv.Itoa(env.Port + 1)
			fixes = append(fixes, propose(env, "set_port", "Usar el puerto "+next, "Es una sugerencia: elige uno que sepas que está libre.",
				map[string]string{"port": next}).WithCode("port_suggest"))
		}
	case "java_version":
		fixes = append(fixes, propose(env, "reinstall", "Reinstalar el servidor",
			"Colmena vuelve a elegir el Java que pide esta versión. El mundo no se toca.", nil).WithCode("reinstall_java"))
	case "crashed", "gave_up":
		fixes = append(fixes, propose(env, "start", "Encender de nuevo", "", nil).WithCode("start_again"))
	case "watchdog":
		fixes = append(fixes, propose(env, "restart", "Reiniciar", "Suele destrabar un servidor colgado.", nil).WithCode("restart_unstick"))
	case "lag":
		if f, ok := lowerView(env); ok {
			fixes = append(fixes, f)
		}
	case "whitelist_empty":
		fixes = append(fixes,
			propose(env, "whitelist_add", "Añadir a alguien a la lista blanca", "Escribe el nombre de quien debe entrar.", nil).WithCode("whitelist_add"),
			propose(env, "whitelist_toggle", "Apagar la lista blanca", "Cualquiera que conozca la dirección podrá entrar.", map[string]string{"state": "off"}).WithCode("whitelist_off"))
	}
	return fixes
}

func memoryFixes(env FixEnv) []Fix {
	var fixes []Fix
	if mb, ok := moreRAM(env); ok {
		fixes = append(fixes, propose(env, "set_ram", "Subir la memoria del juego a "+strconv.Itoa(mb)+" MB",
			"Es lo que cabe en este equipo sin ahogarlo.", map[string]string{"mb": strconv.Itoa(mb)}).WithCode("ram_raise"))
	}
	if f, ok := lowerView(env); ok {
		fixes = append(fixes, f)
	}
	return fixes
}
