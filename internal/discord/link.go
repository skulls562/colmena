package discord

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Vínculos entre personas de Discord y cuentas de Colmena. La persona ya está dentro de Colmena, pide un código y lo
// escribe en Discord: así demuestra las dos cosas a la vez, sin que el bot vea nunca su contraseña.

const (
	ownPrefix      = "discord."
	sharedPrefix   = "discord.shared."
	settingLinks   = "links"
	settingPanels  = "panels"
	settingKnown   = "known"
	codeTTL        = 10 * time.Minute
	codeLength     = 10 // en base32 son 50 bits
	tryWindow      = 10 * time.Minute
	maxTries       = 5
	maxCodeInput   = 64
	maxDiscordName = 64
	// maxAllTries frena a quien pruebe códigos desde muchas cuentas de Discord.
	maxAllTries = 200
	// sharedCodeLength son 80 bits: la central recibe la huella, y con 50 sacaría de ella un código que nadie escribió.
	sharedCodeLength = 16
)

// Errores de Redeem, que se pueden enseñar tal cual.
var (
	ErrCode  = errors.New("ese código no vale o ya caducó; pide otro en Colmena")
	ErrTries = errors.New("demasiados intentos; espera unos minutos")
)

// Settings es donde se guardan los vínculos. Lo cumple *store.Store.
type Settings interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Link es la persona de Discord unida a una cuenta.
type Link struct {
	DiscordID   string    `json:"-"`
	AccountID   string    `json:"account_id"`
	DiscordName string    `json:"discord_name"`
	LinkedAt    time.Time `json:"linked_at"`
	// Alerts: quiere avisos por mensaje directo. Apagado hasta que lo pide.
	Alerts bool `json:"alerts,omitempty"`
	// Lang es el último idioma visto en su Discord, para escribirle sin que haya pulsado nada; vacío es español.
	Lang lang `json:"lang,omitempty"`
}

type pending struct {
	account string
	expires time.Time
}

// Links une cada persona de Discord con una sola cuenta y al revés. Los códigos viven solo en memoria.
type Links struct {
	store  Settings
	prefix string // de los ajustes: los del bot propio y los del compartido no se mezclan nunca
	length int    // de los códigos
	now    func() time.Time
	// wake avisa a quien conecta con la central de que cambió algo; solo lo escucha Shared.
	wake chan struct{}

	mu    sync.Mutex
	codes map[[sha256.Size]byte]pending
	tries map[string][]time.Time
}

// NewLinks usa store para recordar los vínculos del bot propio.
func NewLinks(store Settings) *Links { return newLinks(store, ownPrefix, codeLength) }

// NewSharedLinks son los del bot compartido, aparte: la central no puede usar los del bot propio, ni al revés.
func NewSharedLinks(store Settings) *Links { return newLinks(store, sharedPrefix, sharedCodeLength) }

func newLinks(store Settings, prefix string, length int) *Links {
	return &Links{store: store, prefix: prefix, length: length, now: time.Now, wake: make(chan struct{}, 1),
		codes: map[[sha256.Size]byte]pending{}, tries: map[string][]time.Time{}}
}

// UnlinkAll separa una cuenta de los dos bots, sin contar con que ninguno esté en marcha. Hay que llamarlo al quitarla
// y al cambiar su contraseña.
func UnlinkAll(ctx context.Context, store Settings, accountID string) error {
	return errors.Join(NewLinks(store).Unlink(ctx, accountID), NewSharedLinks(store).Unlink(ctx, accountID))
}

func (l *Links) poke() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func normalize(code string) [sha256.Size]byte {
	return sha256.Sum256([]byte(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))))
}

// NewCode da el código de un solo uso de una cuenta y anula el anterior. Quien lo llame ya comprobó la sesión.
func (l *Links) NewCode(accountID string) (string, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dropCodes(accountID)
	code := rand.Text()[:l.length]
	expires := l.now().Add(codeTTL)
	l.codes[normalize(code)] = pending{accountID, expires}
	l.poke()
	return code[:l.length/2] + "-" + code[l.length/2:], expires
}

// dropCodes quita los códigos de una cuenta y los caducados.
func (l *Links) dropCodes(accountID string) {
	now := l.now()
	maps.DeleteFunc(l.codes, func(_ [sha256.Size]byte, p pending) bool { return p.account == accountID || !now.Before(p.expires) })
}

// allowTry cuenta un intento. Acertar no lo devuelve: nadie necesita tantos.
func (l *Links) allowTry(discordID string) bool {
	now, all := l.now(), 0
	for id, list := range l.tries {
		for len(list) > 0 && now.Sub(list[0]) > tryWindow {
			list = list[1:]
		}
		if len(list) == 0 {
			delete(l.tries, id)
			continue
		}
		l.tries[id], all = list, all+len(list)
	}
	if len(l.tries[discordID]) >= maxTries || all >= maxAllTries {
		return false
	}
	l.tries[discordID] = append(l.tries[discordID], now)
	return true
}

// Redeem gasta un código y une a esa persona de Discord con la cuenta que lo pidió.
func (l *Links) Redeem(ctx context.Context, code, discordID, discordName string) (string, error) {
	if discordID == "" {
		return "", ErrCode
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.allowTry(discordID) {
		return "", ErrTries
	}
	if len(code) > maxCodeInput {
		return "", ErrCode
	}
	key := normalize(code)
	p, ok := l.codes[key]
	if !ok || !l.now().Before(p.expires) {
		if ok {
			delete(l.codes, key)
		}
		return "", ErrCode
	}
	all, err := l.load(ctx)
	if err != nil {
		return "", err
	}
	cleanName := clip(strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(discordName)), maxDiscordName)
	maps.DeleteFunc(all, func(_ string, x Link) bool { return x.AccountID == p.account })
	all[discordID] = Link{AccountID: p.account, DiscordName: cleanName, LinkedAt: l.now().UTC()}
	if err := l.save(ctx, all); err != nil {
		return "", err
	}
	delete(l.codes, key)
	return p.account, nil
}

func (l *Links) load(ctx context.Context) (map[string]Link, error) {
	text, err := l.store.Setting(ctx, l.prefix+settingLinks)
	if err != nil {
		return nil, fmt.Errorf("leer los vínculos de Discord: %w", err)
	}
	all := map[string]Link{}
	if text != "" {
		if err := json.Unmarshal([]byte(text), &all); err != nil {
			return nil, fmt.Errorf("los vínculos de Discord están dañados: %w", err)
		}
	}
	return all, nil
}

func (l *Links) save(ctx context.Context, all map[string]Link) error {
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if err := l.store.SetSetting(ctx, l.prefix+settingLinks, string(data)); err != nil {
		return fmt.Errorf("guardar los vínculos de Discord: %w", err)
	}
	l.poke()
	return nil
}

// Account devuelve la cuenta unida a una persona de Discord; vacía si no tiene.
func (l *Links) Account(ctx context.Context, discordID string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	return all[discordID].AccountID, err
}

// Of devuelve con quién está unida una cuenta, para enseñarlo en la web.
func (l *Links) Of(ctx context.Context, accountID string) (Link, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	for id, x := range all {
		if x.AccountID == accountID {
			x.DiscordID = id
			return x, true, nil
		}
	}
	return Link{}, false, err
}

// Unlink separa una cuenta y anula su código pendiente. Hay que llamarlo al quitarla y al cambiar su contraseña.
func (l *Links) Unlink(ctx context.Context, accountID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dropCodes(accountID)
	return l.remove(ctx, func(_ string, x Link) bool { return x.AccountID == accountID })
}

// UnlinkDiscord separa a una persona de Discord.
func (l *Links) UnlinkDiscord(ctx context.Context, discordID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.remove(ctx, func(id string, _ Link) bool { return id == discordID })
}

func (l *Links) remove(ctx context.Context, match func(string, Link) bool) error {
	all, err := l.load(ctx)
	if err != nil {
		return err
	}
	before := len(all)
	maps.DeleteFunc(all, match)
	if len(all) == before {
		return nil
	}
	return l.save(ctx, all)
}

// SetAlerts activa o quita los avisos de una persona de Discord ya vinculada.
func (l *Links) SetAlerts(ctx context.Context, discordID string, on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	if err != nil {
		return err
	}
	x, ok := all[discordID]
	if !ok {
		return errNotLinked
	}
	x.Alerts = on
	all[discordID] = x
	return l.save(ctx, all)
}

// rememberLang guarda el idioma de una persona ya vinculada, solo si cambió.
func (l *Links) rememberLang(ctx context.Context, discordID string, to lang) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	if err != nil {
		return err
	}
	x, ok := all[discordID]
	if !ok || x.Lang == to || (x.Lang == "" && to == spanish) {
		return nil
	}
	x.Lang = to
	all[discordID] = x
	return l.save(ctx, all)
}

// langFor es el idioma recordado de una persona.
func (l *Links) langFor(ctx context.Context, discordID string) lang {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	if err != nil || all[discordID].Lang == "" {
		return spanish
	}
	return all[discordID].Lang
}

// AlertsOn dice si esa persona tiene los avisos activados.
func (l *Links) AlertsOn(ctx context.Context, discordID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	return err == nil && all[discordID].Alerts
}

// Subscribers son las personas con los avisos activados.
func (l *Links) Subscribers(ctx context.Context) ([]Link, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	var out []Link
	for id, x := range all {
		if x.Alerts {
			x.DiscordID = id
			out = append(out, x)
		}
	}
	return out, err
}

// stillLinked comprueba si esa persona de Discord sigue unida exactamente al mismo vínculo.
func (l *Links) stillLinked(ctx context.Context, discordID, accountID string, linkedAt time.Time) bool {
	if discordID == "" || accountID == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	if err != nil {
		return false
	}
	x, ok := all[discordID]
	return ok && x.AccountID == accountID && (linkedAt.IsZero() || x.LinkedAt.Equal(linkedAt))
}

// stillSubscribed comprueba si esa persona de Discord sigue unida a esa cuenta y con los avisos activados.
func (l *Links) stillSubscribed(ctx context.Context, discordID, accountID string) bool {
	if discordID == "" || accountID == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	if err != nil {
		return false
	}
	x, ok := all[discordID]
	return ok && x.AccountID == accountID && x.Alerts
}

// ---- lo que hace falta para el bot compartido ----

// people son las personas de Discord vinculadas.
func (l *Links) people(ctx context.Context) (map[string]bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.load(ctx)
	out := make(map[string]bool, len(all))
	for id := range all {
		out[id] = true
	}
	return out, err
}

// keepOnly quita los vínculos de quien no esté en list.
func (l *Links) keepOnly(ctx context.Context, list []string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.remove(ctx, func(id string, _ Link) bool { return !slices.Contains(list, id) })
}

// pendingCodes son las huellas de los códigos que aún valen y hasta cuándo.
func (l *Links) pendingCodes() map[string]time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	now, out := l.now(), map[string]time.Time{}
	for hash, p := range l.codes {
		if now.Before(p.expires) {
			out[hex.EncodeToString(hash[:])] = p.expires
		}
	}
	return out
}

// DropCode anula el código pendiente de una cuenta sin tocar su vínculo.
func (l *Links) DropCode(accountID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.dropCodes(accountID)
	l.poke()
}

// known dice si la central puede recordar a alguien de esta Colmena. Se guarda aparte de los vínculos: quitar el último
// sin conexión (o con Colmena cerrada) no quita el que tiene ella, y hay que volver a conectar para decírselo.
func (l *Links) known(ctx context.Context) (bool, error) {
	text, err := l.store.Setting(ctx, l.prefix+settingKnown)
	return text != "", err
}

func (l *Links) setKnown(ctx context.Context, yes bool) error {
	text := ""
	if yes {
		text = "1"
	}
	return l.store.SetSetting(ctx, l.prefix+settingKnown, text)
}

// Clear olvida todos los vínculos y códigos, para empezar con otra central.
func (l *Links) Clear(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	clear(l.codes)
	for _, key := range []string{settingLinks, settingPanels, settingKnown} {
		if err := l.store.SetSetting(ctx, l.prefix+key, ""); err != nil {
			return fmt.Errorf("olvidar los vínculos de Discord: %w", err)
		}
	}
	return nil
}

// ---- paneles fijados ----

const maxPinned = 50

// pinned es quién dejó un panel en un canal y con qué vínculo. Se guarda aquí porque lo que vuelve de Discord no es de fiar.
type pinned struct {
	Owner    string    `json:"owner"`             // id de Discord
	Account  string    `json:"account,omitempty"` // cuenta de Colmena con la que se fijó
	LinkedAt time.Time `json:"linked_at,omitempty"`
	At       time.Time `json:"at"`
	Lang     lang      `json:"lang,omitempty"` // el panel lo lee todo el canal: el de quien lo fijó
}

func (l *Links) panels(ctx context.Context) (map[string]pinned, error) {
	text, err := l.store.Setting(ctx, l.prefix+settingPanels)
	if err != nil {
		return nil, fmt.Errorf("leer los paneles de Discord: %w", err)
	}
	all := map[string]pinned{}
	if text != "" {
		if err := json.Unmarshal([]byte(text), &all); err != nil {
			return nil, fmt.Errorf("los paneles de Discord están dañados: %w", err)
		}
	}
	return all, nil
}

// AddPanel recuerda un panel fijado; al pasar de maxPinned se olvida el más viejo.
func (l *Links) AddPanel(ctx context.Context, messageID, discordID string) error {
	return l.addPanel(ctx, messageID, discordID, "", spanish)
}

func (l *Links) addPanel(ctx context.Context, messageID, discordID, accountID string, in lang) error {
	if !safeID(messageID) || !safeID(discordID) {
		return errOldPanel
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	links, err := l.load(ctx)
	if err != nil {
		return err
	}
	link, ok := links[discordID]
	if !ok || link.AccountID == "" || (accountID != "" && link.AccountID != accountID) {
		return errNotLinked
	}
	all, err := l.panels(ctx)
	if err != nil {
		return err
	}
	all[messageID] = pinned{Owner: discordID, Account: link.AccountID, LinkedAt: link.LinkedAt, At: l.now().UTC(), Lang: in}
	for len(all) > maxPinned {
		oldest := slices.MinFunc(slices.Collect(maps.Keys(all)), func(a, b string) int { return all[a].At.Compare(all[b].At) })
		delete(all, oldest)
	}
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return l.store.SetSetting(ctx, l.prefix+settingPanels, string(data))
}

func (l *Links) panel(ctx context.Context, messageID string) (pinned, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	all, err := l.panels(ctx)
	return all[messageID], err
}

// PanelOwner dice quién fijó ese mensaje; vacío si no es un panel fijado.
func (l *Links) PanelOwner(ctx context.Context, messageID string) (string, error) {
	p, err := l.panel(ctx, messageID)
	return p.Owner, err
}
