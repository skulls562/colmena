// Package playit enlaza una instancia con Playit.gg: pide la aprobación en la cuenta del usuario, baja el
// agente oficial, lo mantiene en marcha como a un juego (aislado) y recoge la dirección del túnel.
//
// La clave se guarda cifrada en la base de datos. En disco solo está mientras el agente corre, en una
// carpeta que ningún juego puede leer. La salida del agente se descarta: nada de ella llega a los registros.
package playit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/netguard"
)

// AddressSetting más el id de la instancia es el ajuste donde queda su dirección de Playit.
const AddressSetting = "minecraft.playit."

const (
	secretSetting = "playit.secret."
	apiTimeout    = 20 * time.Second
)

// Estados de un enlace.
const (
	StatusOff         = "off"
	StatusWaiting     = "waiting"     // falta aprobarlo en la web de Playit
	StatusDownloading = "downloading" // bajando el agente
	StatusNoTunnel    = "no_tunnel"   // agente en marcha, sin túnel creado en la cuenta
	StatusOnline      = "online"
	StatusError       = "error"
)

// Motivos de un StatusError.
const (
	ErrorRejected = "rejected"
	ErrorExpired  = "expired"
	ErrorDownload = "download"
	ErrorStart    = "start"
	ErrorRevoked  = "revoked"
	ErrorAPI      = "api"
)

// State es lo que se enseña de un enlace. No lleva la clave.
type State struct {
	Supported bool   `json:"supported"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	ClaimURL  string `json:"claim_url,omitempty"`
	Address   string `json:"address,omitempty"`
	// LocalPort es el puerto de este equipo al que apunta el túnel, si la cuenta lo dice.
	LocalPort string `json:"local_port,omitempty"`
}

// Store guarda ajustes; lo cumple store.Store.
type Store interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Sealer cifra la clave; lo cumple auth.Service.
type Sealer interface {
	SealSecret(name, secret string) string
	OpenSecret(name, sealed string) (string, error)
}

// Fetcher descarga y comprueba la huella; lo cumple install.Installer.
type Fetcher interface {
	Fetch(ctx context.Context, root *os.Root, f install.File) error
}

// Options son las piezas que necesita.
type Options struct {
	Store    Store
	Sealer   Sealer
	Fetcher  Fetcher
	Isolator isolate.Isolator
	// Dir es donde cada instancia tiene su carpeta del agente.
	Dir       string
	UserAgent string
	Log       *slog.Logger
	// Client y API solo se cambian en las pruebas.
	Client *http.Client
	API    string
	// ClaimPoll, RunPoll y ClaimTimeout también.
	ClaimPoll, RunPoll, ClaimTimeout time.Duration
}

// Manager lleva los enlaces de todas las instancias.
type Manager struct {
	o    Options
	mu   sync.Mutex
	link map[string]*link
}

type link struct {
	cancel context.CancelFunc
	done   chan struct{}
	state  State
}

// New prepara el gestor; no arranca nada.
func New(o Options) *Manager {
	if o.API == "" {
		o.API = apiBase
	}
	if o.Client == nil {
		o.Client = defaultClient()
	}
	if o.ClaimPoll == 0 {
		o.ClaimPoll = 2 * time.Second
	}
	if o.RunPoll == 0 {
		o.RunPoll = 10 * time.Second
	}
	if o.ClaimTimeout == 0 {
		o.ClaimTimeout = 15 * time.Minute
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Manager{o: o, link: map[string]*link{}}
}

// defaultClient usa netguard (solo HTTPS y sin acceso a este equipo ni a redes privadas)
// y rechaza redirecciones a otro servidor.
func defaultClient() *http.Client {
	client := netguard.Policy{HTTPSOnly: true}.Client(apiTimeout)
	base := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if base != nil {
			if err := base(req, via); err != nil {
				return err
			}
		}
		if len(via) == 0 || !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
			return errors.New("redirección a otro servidor rechazada")
		}
		return nil
	}
	return client
}

var instanceID = regexp.MustCompile(`^[a-z0-9]+$`)

// State dice cómo está el enlace de una instancia.
func (m *Manager) State(id string) State {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.link[id]; l != nil {
		return l.state
	}
	return State{Supported: Supported(), Status: StatusOff}
}

// Connect empieza el enlace. Si ya está en marcha no hace nada; tras un error, lo reintenta.
func (m *Manager) Connect(ctx context.Context, id string) error {
	if !Supported() {
		return errors.New("no hay agente de Playit para este sistema")
	}
	if !instanceID.MatchString(id) {
		return errors.New("instancia no válida")
	}
	secret, err := m.secret(ctx, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	old := m.link[id]
	if old != nil && old.state.Status != StatusError {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	m.stop(id)
	m.start(id, secret)
	return nil
}

// Resume vuelve a poner en marcha los enlaces ya aprobados. Se llama al arrancar Colmena.
func (m *Manager) Resume(ctx context.Context, ids []string) {
	for _, id := range ids {
		secret, err := m.secret(ctx, id)
		if err != nil {
			m.o.Log.Warn("playit: no se pudo abrir la clave guardada", "instance", id, "error", err)
			continue
		}
		if secret != "" && Supported() {
			m.start(id, secret)
		}
	}
}

// Disconnect para el agente y olvida la clave y la dirección que puso.
func (m *Manager) Disconnect(ctx context.Context, id string) error {
	m.stop(id)
	sealed, err := m.o.Store.Setting(ctx, secretSetting+id)
	if err != nil || sealed == "" {
		return err
	}
	err = errors.Join(m.o.Store.SetSetting(ctx, secretSetting+id, ""), m.o.Store.SetSetting(ctx, AddressSetting+id, ""))
	if instanceID.MatchString(id) {
		err = errors.Join(err, os.RemoveAll(filepath.Join(m.o.Dir, id)))
	}
	return err
}

// Shutdown para todos los agentes; los enlaces se conservan para el próximo arranque.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.link))
	for id := range m.link {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.stop(id)
	}
}

func (m *Manager) secret(ctx context.Context, id string) (string, error) {
	sealed, err := m.o.Store.Setting(ctx, secretSetting+id)
	if err != nil || sealed == "" {
		return "", err
	}
	return m.o.Sealer.OpenSecret(secretSetting+id, sealed)
}

func (m *Manager) start(id, secret string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.link[id] != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &link{cancel: cancel, done: make(chan struct{}), state: State{Supported: true, Status: StatusDownloading}}
	if secret == "" {
		l.state.Status = StatusWaiting
		code := make([]byte, 5)
		_, _ = rand.Read(code) // no falla desde Go 1.24
		l.state.ClaimURL = "https://playit.gg/claim/" + hex.EncodeToString(code)
	}
	m.link[id] = l
	claim := l.state.ClaimURL
	go func() {
		defer close(l.done)
		if secret == "" {
			key, reason := m.claim(ctx, id, claim[len(claim)-10:])
			if key == "" {
				if ctx.Err() == nil {
					m.set(l, State{Status: StatusError, Error: reason})
				}
				return
			}
			secret = key
		}
		m.serve(ctx, l, id, secret)
	}()
}

func (m *Manager) stop(id string) {
	m.mu.Lock()
	l := m.link[id]
	m.mu.Unlock()
	if l == nil {
		return
	}
	l.cancel()
	<-l.done
	m.mu.Lock()
	if m.link[id] == l {
		delete(m.link, id)
	}
	m.mu.Unlock()
}

func (m *Manager) set(l *link, s State) {
	s.Supported = true
	m.mu.Lock()
	l.state = s
	m.mu.Unlock()
}

func wait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// claim espera a que el usuario apruebe el código y devuelve la clave, o el motivo de no tenerla.
func (m *Manager) claim(ctx context.Context, id, code string) (secret, reason string) {
	deadline, cancel := context.WithTimeout(ctx, m.o.ClaimTimeout)
	defer cancel()
	setup := map[string]string{"code": code, "agent_type": "assignable", "version": "playit " + Version}
	reason = ErrorExpired
	for {
		var step string
		err := m.call(deadline, "/claim/setup", "", setup, &step)
		switch {
		case err != nil:
			m.o.Log.Debug("playit: aprobación", "instance", id, "error", err)
		case step == "UserRejected":
			return "", ErrorRejected
		case step == "UserAccepted":
			var key struct {
				SecretKey string `json:"secret_key"`
			}
			if err := m.call(deadline, "/claim/exchange", "", map[string]string{"code": code}, &key); err == nil && secretForm.MatchString(key.SecretKey) {
				if err := m.o.Store.SetSetting(ctx, secretSetting+id, m.o.Sealer.SealSecret(secretSetting+id, key.SecretKey)); err != nil {
					m.o.Log.Error("playit: guardar la clave", "instance", id, "error", err)
					return "", ErrorAPI
				}
				return key.SecretKey, ""
			}
		}
		if !wait(deadline, m.o.ClaimPoll) {
			return "", reason
		}
	}
}

// secretForm evita que una respuesta rara acabe escrita en el archivo de la clave.
var secretForm = regexp.MustCompile(`^[0-9a-fA-F]{16,128}$`)

// serve mantiene el agente en marcha y vigila los túneles hasta que se cancela ctx.
func (m *Manager) serve(ctx context.Context, l *link, id, secret string) {
	pause := m.o.ClaimPoll
	for ctx.Err() == nil {
		reason, err := m.run(ctx, l, id, secret)
		if ctx.Err() != nil {
			return
		}
		m.o.Log.Warn("playit: el agente se detuvo", "instance", id, "reason", reason, "error", err)
		m.set(l, State{Status: StatusError, Error: reason})
		if reason == ErrorRevoked {
			return
		}
		if !wait(ctx, pause) {
			return
		}
		pause = min(pause*2, 5*time.Minute)
	}
}

func (m *Manager) run(ctx context.Context, l *link, id, secret string) (reason string, err error) {
	dir := filepath.Join(m.o.Dir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ErrorStart, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ErrorStart, err
	}
	defer root.Close()
	m.set(l, State{Status: StatusDownloading})
	name, err := download(ctx, m.o.Fetcher, root)
	if err != nil {
		return ErrorDownload, err
	}
	const keyFile = "playit.toml"
	_ = root.Remove(keyFile)
	if err := root.WriteFile(keyFile, []byte("secret_key = \""+secret+"\"\n"), 0o600); err != nil {
		return ErrorStart, err
	}
	defer root.Remove(keyFile) //nolint:errcheck // se reescribe en el siguiente arranque
	// Con --ipc stdio no abre ningún socket y se cierra solo si Colmena suelta su entrada.
	proc, err := m.o.Isolator.Start(isolate.Spec{
		ID: "playit" + id, Command: filepath.Join(dir, name), Args: []string{"--secret-path", filepath.Join(dir, keyFile), "--ipc", "stdio"},
		Env: isolate.BaseEnv(), Dir: dir, Root: dir,
	})
	if err != nil {
		return ErrorStart, err
	}
	exited := make(chan struct{})
	go func() {
		defer proc.Output().Close()
		_, _ = io.Copy(io.Discard, proc.Output())
	}()
	go func() {
		proc.Wait()
		close(exited)
	}()
	defer func() {
		_ = proc.Kill()
		<-exited
		_ = proc.Close()
	}()
	m.set(l, State{Status: StatusNoTunnel})
	saved := ""
	for {
		var data struct {
			Tunnels []tunnel `json:"tunnels"`
		}
		switch err := m.call(ctx, "/v1/agents/rundata", secret, struct{}{}, &data); {
		case revoked(err):
			return ErrorRevoked, err
		case err != nil:
			m.o.Log.Debug("playit: leer los túneles", "instance", id, "error", err)
		default:
			t, ok := pick(data.Tunnels)
			state := State{Status: StatusNoTunnel}
			if ok {
				state = State{Status: StatusOnline, Address: t.DisplayAddress, LocalPort: t.localPort()}
			}
			if state.Address != saved {
				if err := m.o.Store.SetSetting(ctx, AddressSetting+id, state.Address); err != nil {
					return ErrorAPI, err
				}
				saved = state.Address
			}
			m.set(l, state)
		}
		pause := m.o.RunPoll
		if saved != "" {
			pause *= 6
		}
		select {
		case <-ctx.Done():
			return "", nil
		case <-exited:
			return ErrorStart, errors.New("el agente terminó solo")
		case <-time.After(pause):
		}
	}
}
