// Package items da la lista de objetos de una versión de Minecraft, con su nombre en español e
// inglés. Sale de los archivos de idioma oficiales que Mojang publica para esa versión: se bajan la
// primera vez, quedan en la carpeta de datos y nada suyo entra en el repositorio ni en el programa.
package items

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// Situaciones.
const (
	Loading     = "loading"
	Ready       = "ready"
	Unavailable = "unavailable"
)

const (
	maxJar   = 100 << 20
	maxIndex = 8 << 20
	maxLang  = 4 << 20
	timeout  = 10 * time.Minute
	retry    = time.Minute
	// oldest es la primera versión con los nombres actuales de los objetos.
	oldest     = "1.13"
	spanishKey = "minecraft/lang/es_es.json"
	resources  = "https://resources.download.minecraft.net/"
)

var (
	versionName = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,3}$`)
	langKey     = regexp.MustCompile(`^(?:item|block)\.minecraft\.([a-z0-9_]+)$`)
	sha1Name    = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

// Bloques que tienen nombre en el juego pero no se pueden llevar en la mano.
var notItems = []string{
	"air", "attached_melon_stem", "attached_pumpkin_stem", "bamboo_sapling", "beetroots", "big_dripleaf_stem", "bubble_column", "candle_cake",
	"carrots", "cave_air", "cave_vines", "cave_vines_plant", "cocoa", "end_gateway", "end_portal", "fire", "frosted_ice", "kelp_plant", "lava",
	"melon_stem", "moving_piston", "nether_portal", "piston_head", "pitcher_crop", "potatoes", "pumpkin_stem", "redstone_wire", "set_spawn",
	"soul_fire", "spawn", "sweet_berry_bush", "tall_seagrass", "torchflower_crop", "tripwire", "twisting_vines_plant", "void_air", "water",
	"weeping_vines_plant",
}

// Item es un objeto del juego.
type Item struct {
	ID string `json:"id"`
	ES string `json:"es"`
	EN string `json:"en"`
}

// List es la lista de una versión y en qué punto está.
type List struct {
	State   string `json:"state"`
	Version string `json:"version"`
	Items   []Item `json:"items"`
}

// Options son las piezas que necesita.
type Options struct {
	Dir string
	// Files dice de dónde bajar el client.jar (nombres en inglés) y el índice de archivos (español).
	Files func(ctx context.Context, mc string) (client, index versions.File, err error)
	Fetch func(context.Context, *os.Root, install.File) error
	Log   *slog.Logger
	// Context se cancela al apagar Colmena.
	Context context.Context
}

// Service prepara y guarda las listas.
type Service struct {
	o      Options
	mu     sync.Mutex
	busy   map[string]bool
	failed map[string]time.Time
	cache  map[string][]Item
	wg     sync.WaitGroup
}

// New crea un Service.
func New(o Options) *Service {
	if o.Context == nil {
		o.Context = context.Background()
	}
	return &Service{o: o, busy: map[string]bool{}, failed: map[string]time.Time{}, cache: map[string][]Item{}}
}

// Get devuelve la lista si ya está; si no, la prepara en segundo plano.
func (s *Service) Get(mc string) List {
	out := List{State: Unavailable, Version: mc, Items: []Item{}}
	if !versionName.MatchString(mc) || versions.Compare(mc, oldest) < 0 {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.cache[mc]
	if list == nil {
		if data, err := os.ReadFile(filepath.Join(s.o.Dir, mc+".json")); err == nil && json.Unmarshal(data, &list) == nil && len(list) > 0 {
			s.cache[mc] = list
		}
	}
	switch {
	case len(list) > 0:
		out.State, out.Items = Ready, list
	case s.busy[mc]:
		out.State = Loading
	case time.Since(s.failed[mc]) >= retry:
		out.State, s.busy[mc] = Loading, true
		s.wg.Add(1)
		go s.build(mc)
	}
	return out
}

// Wait espera a las descargas en marcha.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) build(mc string) {
	defer s.wg.Done()
	ctx, cancel := context.WithTimeout(s.o.Context, timeout)
	defer cancel()
	list, err := s.download(ctx, mc)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, mc)
	if err != nil {
		s.failed[mc] = time.Now()
		if s.o.Log != nil {
			s.o.Log.Warn("lista de objetos", "version", mc, "error", err)
		}
		return
	}
	s.cache[mc] = list
}

func (s *Service) download(ctx context.Context, mc string) ([]Item, error) {
	client, index, err := s.o.Files(ctx, mc)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.o.Dir, 0o750); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(s.o.Dir, "bajando-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	root, err := os.OpenRoot(work)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	mojang := []string{"piston-data.mojang.com", "piston-meta.mojang.com", "launcher.mojang.com", "launchermeta.mojang.com"}
	get := func(f versions.File, dest string, limit int64, hosts []string) error {
		return s.o.Fetch(ctx, root, install.File{URL: f.URL, Algorithm: f.Algorithm, Sum: f.Sum, Dest: dest, Max: limit, AllowedHosts: hosts})
	}
	if err := get(client, "client.jar", maxJar, mojang); err != nil {
		return nil, err
	}
	english, err := fromJar(root, "client.jar")
	if err != nil {
		return nil, err
	}
	// Sin el español no se falla: se enseñan los nombres en inglés.
	spanish := map[string]string{}
	if err := get(index, "index.json", maxIndex, mojang); err == nil {
		var idx struct {
			Objects map[string]struct {
				Hash string `json:"hash"`
			} `json:"objects"`
		}
		data, err := root.ReadFile("index.json")
		if err == nil {
			err = json.Unmarshal(data, &idx)
		}
		if hash := idx.Objects[spanishKey].Hash; err == nil && sha1Name.MatchString(hash) {
			f := versions.File{URL: resources + hash[:2] + "/" + hash, Algorithm: versions.SHA1, Sum: hash}
			if get(f, "es.json", maxLang, []string{"resources.download.minecraft.net"}) == nil {
				if data, err := root.ReadFile("es.json"); err == nil {
					_ = json.Unmarshal(data, &spanish)
				}
			}
		}
	}
	list := Parse(english, spanish)
	if len(list) == 0 {
		return nil, errors.New("el archivo de idioma no trae objetos")
	}
	data, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	return list, os.WriteFile(filepath.Join(s.o.Dir, mc+".json"), data, 0o640)
}

func fromJar(root *os.Root, name string) (map[string]string, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, err
	}
	in, err := z.Open("assets/minecraft/lang/en_us.json")
	if err != nil {
		return nil, err
	}
	defer in.Close()
	out := map[string]string{}
	return out, json.NewDecoder(io.LimitReader(in, maxLang)).Decode(&out)
}

// Parse saca los objetos de los archivos de idioma, ordenados por id.
func Parse(english, spanish map[string]string) []Item {
	seen := map[string]bool{}
	list := []Item{}
	// Primero «item.»: si un objeto también es bloque, manda su nombre de objeto.
	for _, prefix := range []string{"item.", "block."} {
		for key, name := range english {
			m := langKey.FindStringSubmatch(key)
			if m == nil || !strings.HasPrefix(key, prefix) || seen[m[1]] || hidden(m[1]) {
				continue
			}
			seen[m[1]] = true
			es := spanish[key]
			if es == "" {
				es = name
			}
			list = append(list, Item{ID: "minecraft:" + m[1], ES: es, EN: name})
		}
	}
	slices.SortFunc(list, func(a, b Item) int { return strings.Compare(a.ID, b.ID) })
	return list
}

func hidden(id string) bool {
	return slices.Contains(notItems, id) || strings.Contains(id, "wall_") && !strings.HasSuffix(id, "_wall") && !strings.Contains(id, "_wall_slab") && !strings.Contains(id, "_wall_stairs") ||
		strings.HasPrefix(id, "potted_") || strings.HasSuffix(id, "_cauldron") || strings.HasSuffix(id, "_candle_cake")
}
