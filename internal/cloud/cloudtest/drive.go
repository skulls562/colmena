// Package cloudtest es una nube de mentira para las pruebas de sincronización. Hace lo que hace Drive y molesta: admite
// nombres repetidos, tarda en enseñar lo que subió otro equipo, se corta a media subida, se llena, pide ir más
// despacio y pone la fecha con su propio reloj, no con el de los equipos.
package cloudtest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
)

// ErrOffline es lo que da un equipo sin Internet.
var ErrOffline = errors.New("dial tcp: no such host")

type file struct {
	path string
	data []byte
	at   time.Time
	by   *Computer
}

// Drive es una nube compartida por varios equipos.
type Drive struct {
	mu    sync.Mutex
	now   time.Time
	files []file
	// Trash es lo que se borró con papelera.
	trash []string

	// Lag es lo que tarda un equipo en ver lo que subió otro. Lo propio se ve enseguida.
	Lag time.Duration
	// Hide deja fuera de las listas lo que diga: Drive también tarda a veces en enseñar lo de uno mismo.
	Hide func(name string) bool
	// NoDates hace que la nube no diga cuándo se guardó nada.
	NoDates bool
	// Limit es el espacio total; 0, sin tope.
	Limit int64
}

// New crea una nube vacía con su reloj en una fecha fija.
func New() *Drive { return &Drive{now: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)} }

// Advance adelanta el reloj de la nube.
func (d *Drive) Advance(by time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.now = d.now.Add(by)
}

// Now es la hora de la nube.
func (d *Drive) Now() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.now
}

// Set cambia cómo se porta la nube.
func (d *Drive) Set(change func(*Drive)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change(d)
}

// Names son los archivos que hay, con repetidos, en orden.
func (d *Drive) Names(prefix string) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []string{}
	for _, f := range d.files {
		if strings.HasPrefix(f.path, prefix) {
			out = append(out, f.path)
		}
	}
	slices.Sort(out)
	return out
}

// Trashed son los que se borraron con papelera.
func (d *Drive) Trashed() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.trash)
}

// Edit cambia a mano el contenido de los archivos de la nube; si da nil, lo quita.
func (d *Drive) Edit(change func(name string, data []byte) []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	kept := []file{}
	for _, f := range d.files {
		if f.data = change(f.path, f.data); f.data != nil {
			kept = append(kept, f)
		}
	}
	d.files = kept
}

// Computer es la conexión de un equipo con la nube.
type Computer struct {
	Drive *Drive

	mu   sync.Mutex
	fail func(op, name string) (err error, stored bool)
}

// Computer conecta otro equipo.
func (d *Drive) Computer() *Computer { return &Computer{Drive: d} }

// Fail decide qué operaciones fallan: put, get, list, delete y free. Con stored, lo subido queda guardado aunque el equipo
// crea que no: es lo que pasa cuando se pierde la respuesta. nil deja de fallar.
func (c *Computer) Fail(fn func(op, name string) (err error, stored bool)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fail = fn
}

// Offline deja al equipo sin Internet, o se lo devuelve.
func (c *Computer) Offline(off bool) {
	if !off {
		c.Fail(nil)
		return
	}
	c.Fail(func(string, string) (error, bool) { return ErrOffline, false })
}

func (c *Computer) check(ctx context.Context, op, name string) (error, bool) {
	if ctx.Err() != nil {
		return ctx.Err(), false
	}
	c.mu.Lock()
	fail := c.fail
	c.mu.Unlock()
	if fail == nil {
		return nil, true
	}
	err, stored := fail(op, name)
	return err, err == nil || stored
}

// List da todo lo que hay.
func (c *Computer) List(ctx context.Context) ([]cloud.Entry, error) { return c.Folder(ctx, "") }

// Stored cuenta lo guardado.
func (c *Computer) Stored(ctx context.Context) (int, error) {
	list, err := c.Folder(ctx, "")
	return len(list), err
}

// Folder da lo que hay en una carpeta y ya se ve desde este equipo.
func (c *Computer) Folder(ctx context.Context, dir string) ([]cloud.Entry, error) {
	if err, _ := c.check(ctx, "list", dir); err != nil {
		return nil, err
	}
	d := c.Drive
	d.mu.Lock()
	defer d.mu.Unlock()
	if dir != "" {
		dir += "/"
	}
	out := []cloud.Entry{}
	for _, f := range d.files {
		rel, ok := strings.CutPrefix(f.path, dir)
		if !ok || (f.by != c && d.now.Sub(f.at) < d.Lag) || (d.Hide != nil && d.Hide(f.path)) {
			continue
		}
		e := cloud.Entry{Path: rel, Size: int64(len(f.data)), At: f.at}
		if d.NoDates {
			e.At = time.Time{}
		}
		out = append(out, e)
	}
	return out, nil
}

// Put guarda un archivo. Si ya hay otro con ese nombre, quedan los dos.
func (c *Computer) Put(ctx context.Context, from, name string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return c.PutBytes(ctx, name, data)
}

// PutBytes guarda datos desde memoria sin archivo temporal. Si ya hay otro con ese nombre, quedan los dos.
func (c *Computer) PutBytes(ctx context.Context, name string, data []byte) error {
	err, store := c.check(ctx, "put", name)
	if !store {
		return err
	}
	d := c.Drive
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.Limit > 0 && d.used()+int64(len(data)) > d.Limit {
		return cloud.ErrFull
	}
	d.now = d.now.Add(time.Millisecond) // dos subidas nunca son del mismo instante
	d.files = append(d.files, file{name, bytes.Clone(data), d.now, c})
	return err
}

func (d *Drive) used() (n int64) {
	for _, f := range d.files {
		n += int64(len(f.data))
	}
	return n
}

// Send es Put: aquí no hay velocidad.
func (c *Computer) Send(ctx context.Context, from, name string, _ int64) error {
	return c.Put(ctx, from, name)
}

// Get lee un archivo.
func (c *Computer) Get(ctx context.Context, name string, w io.Writer) error {
	if err, _ := c.check(ctx, "get", name); err != nil {
		return err
	}
	d := c.Drive
	d.mu.Lock()
	i := slices.IndexFunc(d.files, func(f file) bool { return f.path == name })
	var data []byte
	if i >= 0 {
		data = bytes.Clone(d.files[i].data)
	}
	d.mu.Unlock()
	if i < 0 {
		return errors.New("directory not found")
	}
	_, err := w.Write(data)
	return err
}

// Delete borra por nombre, también los repetidos.
func (c *Computer) Delete(ctx context.Context, names []string, trash bool) error {
	for _, n := range names {
		if err, _ := c.check(ctx, "delete", n); err != nil {
			return err
		}
	}
	d := c.Drive
	d.mu.Lock()
	defer d.mu.Unlock()
	if trash {
		d.trash = append(d.trash, names...)
	}
	d.files = slices.DeleteFunc(d.files, func(f file) bool { return slices.Contains(names, f.path) })
	return nil
}

// Free es el espacio que queda.
func (c *Computer) Free(ctx context.Context) (int64, bool, error) {
	if err, _ := c.check(ctx, "free", ""); err != nil {
		return 0, false, err
	}
	d := c.Drive
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Limit - d.used(), d.Limit > 0, nil
}

var (
	_ cloud.Remote      = (*Computer)(nil)
	_ cloud.BytesPutter = (*Computer)(nil)
)
