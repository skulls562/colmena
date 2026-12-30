package instance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/store"
)

const (
	settingServers = "servers_dir"
	// trashName es la papelera de lo que está fuera de los datos de Colmena: al lado, para no cruzar de disco.
	trashName = ".colmena-papelera"
	// markerFile dice de qué instancia es una carpeta. Sin él, ninguna carpeta elegida se borra.
	markerFile = files.Private + "/instancia.txt"
)

// Places son las reglas del sistema para una carpeta que elige la dueña del equipo.
type Places interface {
	// Check rechaza las carpetas peligrosas y devuelve la ruta completa, sin enlaces. No crea nada.
	Check(dir string) (string, error)
	// Prepare crea la carpeta si falta y la cierra a las demás cuentas del equipo.
	Prepare(dir string) error
}

func (m *Manager) ownDir(id string) string { return filepath.Join(m.instancesDir(), id) }

func (m *Manager) loadServersDir(ctx context.Context) (err error) {
	if m.opts.Places != nil {
		m.servers, err = m.opts.Store.Setting(ctx, settingServers)
	}
	return err
}

// ServersDir es la carpeta de los servidores nuevos; custom indica que la eligió la dueña del equipo.
func (m *Manager) ServersDir() (dir string, custom bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.servers == "" {
		return m.instancesDir(), false
	}
	return m.servers, true
}

// CanPlace indica si en este equipo se pueden elegir carpetas.
func (m *Manager) CanPlace() bool { return m.opts.Places != nil }

// SetServersDir elige dónde van los servidores nuevos; vacía vuelve a la de siempre. Los que ya existen no se mueven.
func (m *Manager) SetServersDir(ctx context.Context, dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if dir != "" {
		var err error
		if dir, err = m.checkPlace(ctx, dir, true); err != nil {
			return err
		}
		if err := m.prepare(dir); err != nil {
			return err
		}
	}
	if err := m.opts.Store.SetSetting(ctx, settingServers, dir); err != nil {
		return err
	}
	m.servers = dir
	return nil
}

func (m *Manager) prepare(dir string) error {
	if err := m.opts.Places.Prepare(dir); err != nil {
		return invalid("dir", "esa carpeta no se puede usar: %v", err)
	}
	return nil
}

// checkPlace valida una carpeta elegida: para muchos servidores (shared) o para uno. Llamar con mu.
func (m *Manager) checkPlace(ctx context.Context, dir string, shared bool) (string, error) {
	if m.opts.Places == nil {
		return "", invalid("dir", "en este sistema los servidores van en la carpeta de datos")
	}
	dir, err := m.opts.Places.Check(dir)
	if err != nil {
		return "", err
	}
	own := []string{m.opts.DataDir, filepath.Dir(m.opts.Exe)}
	if slices.ContainsFunc(own, func(d string) bool { return overlap(d, dir) }) {
		return "", invalid("dir", "ahí están los datos o el programa de Colmena; elige una carpeta aparte")
	}
	backups, err := m.backupDirs(ctx)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(backups, func(d string) bool { return overlap(d, dir) }) {
		return "", invalid("dir", "ahí se guardan copias de seguridad; elige una carpeta aparte")
	}
	claimed := m.claimed("")
	nested := func(d string) bool {
		if shared && filepath.Dir(resolved(d)) == dir {
			return false // ya estaba ahí: se vuelve a elegir la misma
		}
		return overlap(d, dir)
	}
	if slices.ContainsFunc(claimed, nested) || (!shared && m.servers != "" && within(dir, resolved(m.servers))) {
		return "", invalid("dir", "esa carpeta ya es de otro servidor, o está dentro o alrededor de una que lo es")
	}
	items, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return dir, nil
	}
	if err != nil {
		return "", invalid("dir", "no se puede leer esa carpeta")
	}
	for _, item := range items {
		full := filepath.Join(dir, item.Name())
		ours := shared && (item.Name() == trashName || slices.ContainsFunc(claimed, func(d string) bool { return resolved(d) == full }))
		if !ours {
			return "", invalid("dir", "la carpeta no está vacía; elige una vacía o escribe el nombre de una nueva")
		}
	}
	return dir, nil
}

// overlap indica si una carpeta es la otra o está dentro de ella.
func overlap(a, b string) bool {
	a, b = resolved(a), resolved(b)
	return within(a, b) || within(b, a)
}

// claimed son las carpetas de las instancias que hay, con las de sus mudanzas a medias. Llamar con mu.
func (m *Manager) claimed(except string) []string {
	var out []string
	for id, i := range m.instances {
		if id == except {
			continue
		}
		i.mu.Lock()
		dirs := []string{i.dir, i.cfg.Move.To, i.cfg.Move.Old}
		i.mu.Unlock()
		out = append(out, slices.DeleteFunc(dirs, func(d string) bool { return d == "" })...)
	}
	return out
}

// backupDirs son las carpetas donde hay o habrá copias de seguridad fuera de los datos de Colmena.
func (m *Manager) backupDirs(ctx context.Context) ([]string, error) {
	var out []string
	for _, table := range []store.Table{store.BackupSettings, store.Backups} {
		docs, err := m.opts.Store.Docs(ctx, table, "")
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			var v struct {
				Dir string `json:"dir"`
			}
			if json.Unmarshal(d.Data, &v) == nil && v.Dir != "" && !slices.Contains(out, v.Dir) {
				out = append(out, v.Dir)
			}
		}
	}
	return out, nil
}

// newPlace dice dónde va la carpeta de una instancia: la pedida, una nueva en la de los servidores o, si no hay ninguna
// elegida, la de siempre, que se devuelve vacía. Llamar con mu.
func (m *Manager) newPlace(ctx context.Context, asked, id string) (string, error) {
	if asked != "" {
		return m.checkPlace(ctx, asked, false)
	}
	if m.servers == "" {
		return "", nil
	}
	if info, err := os.Stat(m.servers); err != nil || !info.IsDir() {
		return "", conflict("no se encuentra la carpeta de los servidores (%s); conecta su disco o elige otra en Administración", m.servers)
	}
	base, err := m.opts.Places.Check(m.servers)
	if err != nil {
		return "", err
	}
	if base != m.servers {
		return "", conflict("la carpeta de los servidores (%s) cambió o es un enlace; elige otra en Administración", m.servers)
	}
	dir := filepath.Join(base, id) // sin su nombre: en esa carpeta hay servidores de varias cuentas
	checked, err := m.opts.Places.Check(dir)
	if err != nil {
		return "", err
	}
	if checked != dir {
		return "", invalid("dir", "esa carpeta cambió o apunta a otro sitio")
	}
	return checked, nil
}

// settle comprueba que owner puede tener otra instancia, le da carpeta y la guarda. Llamar con mu.
func (m *Manager) settle(ctx context.Context, owner string, cfg Config, asked *string) (*Instance, func() error, error) {
	t, _ := m.opts.Catalog.Get(cfg.Template)
	if err := m.checkNew(ctx, owner, t, cfg, asked); err != nil {
		return nil, nil, err
	}
	id, dir := newID(), ""
	if asked != nil {
		dir = strings.TrimSpace(*asked)
	}
	dir, err := m.newPlace(ctx, dir, id)
	if err != nil {
		return nil, nil, err
	}
	cfg.Dir = dir
	now := time.Now().UTC().Truncate(time.Millisecond)
	i := m.newInstance(id, owner, cfg, now, now)
	undo, err := m.openPlace(i.dir, id)
	if err != nil {
		return nil, nil, err
	}
	if err := m.save(ctx, i, cfg, now); err != nil {
		return nil, nil, errors.Join(err, undo())
	}
	return i, undo, nil
}

// openPlace crea la carpeta de una instancia, si hace falta la cierra a otras cuentas, y la marca como suya. undo lo
// deshace mientras siga vacía.
func (m *Manager) openPlace(dir, id string) (undo func() error, err error) {
	_, err = os.Stat(dir)
	existed := err == nil
	if dir == m.ownDir(id) {
		if err := os.Mkdir(dir, dirPerm); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("crear la carpeta de la instancia: %w", err)
		}
	} else {
		if m.opts.Places == nil {
			return nil, conflict("en este sistema los servidores van en la carpeta de datos")
		}
		if checked, err := m.opts.Places.Check(dir); err != nil {
			return nil, err
		} else if checked != dir {
			return nil, invalid("dir", "esa carpeta cambió o apunta a otro sitio")
		}
		if err := m.prepare(dir); err != nil {
			return nil, err
		}
		// Otra vez, ya cerrada: hasta entonces otra cuenta del equipo podía dejar algo dentro.
		if items, err := os.ReadDir(dir); err != nil || len(items) > 0 {
			return nil, invalid("dir", "la carpeta no está vacía; elige una vacía o escribe el nombre de una nueva")
		}
	}
	undo = func() error {
		err := errors.Join(removeIfThere(filepath.Join(dir, markerFile)), removeIfThere(filepath.Join(dir, files.Private)))
		if !existed {
			err = errors.Join(err, removeIfThere(dir))
		}
		return err
	}
	err = os.Mkdir(filepath.Join(dir, files.Private), dirPerm)
	if err == nil || errors.Is(err, os.ErrExist) {
		err = os.WriteFile(filepath.Join(dir, markerFile), []byte(id+"\n"), 0o640)
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("preparar la carpeta de la instancia: %w", err), undo())
	}
	return undo, nil
}

func removeIfThere(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// InPlace indica si una carpeta es la de una instancia o está dentro de una.
func InPlace(dir string) bool {
	for {
		if markerOf(dir) != "" {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

func markerOf(dir string) string {
	data, _ := os.ReadFile(filepath.Join(dir, markerFile))
	return strings.TrimSpace(string(data))
}

// reachable comprueba que una carpeta de fuera de los datos sigue ahí: con su disco desconectado, instalar o encender
// empezaría un mundo nuevo. Llamar con mu.
func (i *Instance) reachable() error {
	if i.cfg.Dir == "" {
		return nil
	}
	info, err := os.Stat(i.dir)
	if owner := markerOf(i.dir); err != nil || !info.IsDir() || (owner != "" && owner != i.id) {
		return conflict("no se encuentra la carpeta de este servidor; conecta su disco o revisa que siga donde estaba")
	}
	return nil
}

// Lost anota que al arrancar no estaba su carpeta: hasta reiniciar Colmena no se sabe si quedó algo a medias en ella.
func (i *Instance) Lost() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.broken = "no se encontró su carpeta al arrancar; conecta su disco y reinicia Colmena"
	i.brokenCode, i.brokenParams = "instance.err.missing_dir", nil
}

// trashFor es la papelera de una instancia, en su mismo disco. Llamar con i.mu.
func (m *Manager) trashFor(i *Instance) (string, error) {
	if i.cfg.Dir == "" {
		return m.trashDir(), nil
	}
	if _, err := os.Stat(i.dir); errors.Is(err, os.ErrNotExist) {
		return m.trashDir(), nil // no hay nada que mover
	}
	if m.opts.Places == nil {
		return "", errors.New("carpeta elegida en otro sistema")
	}
	if checked, err := m.opts.Places.Check(i.dir); err != nil || checked != i.dir {
		return "", errors.New("la carpeta del servidor cambió o apunta a otro sitio")
	}
	bin := filepath.Join(filepath.Dir(i.dir), trashName)
	return bin, m.opts.Places.Prepare(bin)
}
