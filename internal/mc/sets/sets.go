// Package sets guarda los conjuntos de mods y plugins de cada cuenta: listas con nombre que mezclan tiendas y se ponen
// en los servidores que esa cuenta pueda tocar. Un conjunto solo lo ve su dueño.
//
// No confundir con el perfil de una cuenta (store.Profile).
package sets

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// Topes por cuenta.
const (
	MaxSets  = 50
	MaxItems = 300
	maxName  = 60
)

// Set es un conjunto.
type Set struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Software  string            `json:"software"`
	MCVersion string            `json:"mc_version"`
	Items     []content.SetItem `json:"items"`
	Rev       int64             `json:"rev"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// Order es lo que hay que pasarle a content para ponerlo.
func (s Set) Order(replace, removeManual bool) content.SetOrder {
	return content.SetOrder{Software: s.Software, MCVersion: s.MCVersion, Items: s.Items, Replace: replace, RemoveManual: removeManual}
}

// Patch es un cambio. Lo que va a nil se queda igual; Items es la lista entera en su orden nuevo.
type Patch struct {
	Name, Software, MCVersion *string
	Items                     []content.SetItem
}

// Store guarda los conjuntos. Es store.Store.
type Store interface {
	ModSets(ctx context.Context, userID string) ([]store.ModSet, error)
	ModSet(ctx context.Context, userID, id string) (store.ModSet, error)
	CreateModSet(ctx context.Context, userID string, m store.ModSet, limit int) error
	UpdateModSet(ctx context.Context, userID string, m store.ModSet) (int64, error)
	DeleteModSet(ctx context.Context, userID, id string) error
}

// Service gestiona los conjuntos.
type Service struct {
	store   Store
	content *content.Service
	now     func() time.Time
}

// New crea un Service.
func New(s Store, c *content.Service) *Service { return &Service{s, c, time.Now} }

// List son los conjuntos de una cuenta, el tocado más tarde primero.
func (s *Service) List(ctx context.Context, user string) ([]Set, error) {
	rows, err := s.store.ModSets(ctx, user)
	if err != nil {
		return nil, err
	}
	out := []Set{}
	for _, m := range rows {
		set, err := read(m)
		if err != nil {
			return nil, err
		}
		out = append(out, set)
	}
	return out, nil
}

// Get lee un conjunto de esa cuenta.
func (s *Service) Get(ctx context.Context, user, id string) (Set, error) {
	m, err := s.store.ModSet(ctx, user, id)
	if err != nil {
		return Set{}, explain(err)
	}
	return read(m)
}

// Create guarda uno nuevo. De los elementos solo importan la tienda, el id, la versión y si van activados: lo demás se
// pregunta a su tienda.
func (s *Service) Create(ctx context.Context, user string, x Set) (Set, error) {
	return s.create(ctx, user, x, nil)
}

// Snapshot guarda como conjunto lo que tiene instalado un servidor. left es lo que no se puede guardar.
func (s *Service) Snapshot(ctx context.Context, user, name string, t content.Target, installed []content.Item) (_ Set, left []content.Item, err error) {
	items, left := content.Snapshot(installed)
	if len(items) == 0 {
		return Set{}, nil, fault.Conflict("aquí no hay nada instalado desde una tienda que se pueda guardar")
	}
	out, err := s.create(ctx, user, Set{Name: name, Software: t.Software, MCVersion: t.MCVersion, Items: items}, items)
	return out, left, err
}

func (s *Service) create(ctx context.Context, user string, x Set, known []content.SetItem) (Set, error) {
	if err := x.check(); err != nil {
		return Set{}, err
	}
	items, err := s.describe(ctx, x, x.Items, known)
	if err != nil {
		return Set{}, err
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	x.ID, x.Items, x.Rev, x.CreatedAt, x.UpdatedAt = task.NewID(), items, 1, now, now
	row, err := x.row()
	if err != nil {
		return Set{}, err
	}
	return x, explain(s.store.CreateModSet(ctx, user, row, MaxSets))
}

// Edit cambia uno. rev es la que se vio al abrirlo.
func (s *Service) Edit(ctx context.Context, user, id string, rev int64, p Patch) (Set, error) {
	x, err := s.Get(ctx, user, id)
	if err != nil {
		return Set{}, err
	}
	if x.Rev != rev {
		return Set{}, explain(store.ErrStale)
	}
	known := x.Items
	for to, from := range map[*string]*string{&x.Name: p.Name, &x.Software: p.Software, &x.MCVersion: p.MCVersion} {
		if from != nil {
			*to = *from
		}
	}
	if p.Items != nil {
		x.Items = p.Items
	}
	if err := x.check(); err != nil {
		return Set{}, err
	}
	if p.Items != nil {
		if x.Items, err = s.describe(ctx, x, p.Items, known); err != nil {
			return Set{}, err
		}
	}
	return s.save(ctx, user, x)
}

// Add añade algo al final.
func (s *Service) Add(ctx context.Context, user, id string, item content.SetItem) (Set, error) {
	x, err := s.Get(ctx, user, id)
	if err != nil {
		return Set{}, err
	}
	known := x.Items
	x.Items = append(slices.Clone(known), item)
	if err := x.check(); err != nil {
		return Set{}, err
	}
	if x.Items, err = s.describe(ctx, x, x.Items, known); err != nil {
		return Set{}, err
	}
	return s.save(ctx, user, x)
}

// Delete borra uno. Los servidores donde se puso no cambian.
func (s *Service) Delete(ctx context.Context, user, id string) error {
	return explain(s.store.DeleteModSet(ctx, user, id))
}

func (s *Service) save(ctx context.Context, user string, x Set) (Set, error) {
	x.UpdatedAt = s.now().UTC().Truncate(time.Millisecond)
	row, err := x.row()
	if err != nil {
		return Set{}, err
	}
	x.Rev, err = s.store.UpdateModSet(ctx, user, row)
	return x, explain(err)
}

// check mira todo lo que se puede saber sin salir a Internet.
func (x *Set) check() error {
	if x.Name = strings.TrimSpace(x.Name); x.Name == "" || utf8.RuneCountInString(x.Name) > maxName || !utf8.ValidString(x.Name) || strings.ContainsFunc(x.Name, hidden) {
		return fault.Invalid("name", "ponle un nombre de hasta %d caracteres", maxName)
	}
	if !versions.IsRelease(x.MCVersion) {
		return fault.Invalid("mc_version", "esa versión de Minecraft no es válida")
	}
	if _, err := content.TargetFor(x.Software, x.MCVersion); err != nil {
		return fault.Invalid("software", "ese software no admite plugins ni mods")
	}
	if len(x.Items) > MaxItems {
		return fault.Invalid("items", "un conjunto admite hasta %d elementos", MaxItems)
	}
	return nil
}

func hidden(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }

// describe completa los elementos con lo que dice su tienda, sin volver a preguntar por los que ya se conocen.
func (s *Service) describe(ctx context.Context, x Set, list, known []content.SetItem) ([]content.SetItem, error) {
	t, err := content.TargetFor(x.Software, x.MCVersion)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(list)
	var fresh []int
	for n, i := range list {
		k := slices.IndexFunc(known, func(k content.SetItem) bool {
			return k.Source == i.Source && k.ID == i.ID && (i.VersionID == "" || k.VersionID == i.VersionID)
		})
		if k < 0 {
			fresh = append(fresh, n)
			continue
		}
		out[n] = known[k]
		out[n].Enabled = i.Enabled
		if i.VersionID == "" {
			out[n].VersionID, out[n].Version = "", ""
		}
	}
	if len(fresh) > 0 {
		var ask []content.SetItem
		for _, n := range fresh {
			ask = append(ask, list[n])
		}
		found, err := s.content.Describe(ctx, t, ask)
		if err != nil {
			return nil, err
		}
		for i, n := range fresh {
			out[n] = found[i]
		}
	}
	for n, i := range out {
		if slices.ContainsFunc(out[:n], func(o content.SetItem) bool { return o.Source == i.Source && o.ID == i.ID }) {
			return nil, fault.Conflict("«%s» ya está en el conjunto", i.Name)
		}
	}
	return out, nil
}

func (x Set) row() (store.ModSet, error) {
	if x.Items == nil {
		x.Items = []content.SetItem{}
	}
	data, err := json.Marshal(x.Items)
	return store.ModSet{ID: x.ID, Name: x.Name, Software: x.Software, MCVersion: x.MCVersion, Items: string(data), Rev: x.Rev, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt}, err
}

func read(m store.ModSet) (Set, error) {
	x := Set{ID: m.ID, Name: m.Name, Software: m.Software, MCVersion: m.MCVersion, Items: []content.SetItem{}, Rev: m.Rev, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	return x, json.Unmarshal([]byte(m.Items), &x.Items)
}

// explain da a los errores del almacén los que ve el usuario.
func explain(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fault.NotFound("ese conjunto no existe")
	case errors.Is(err, store.ErrTooManySets), errors.Is(err, store.ErrStale):
		return fault.Conflict("%v", err)
	}
	return err
}
