// Package textures descarga, si la dueña del equipo lo pide, las texturas originales de Minecraft desde
// Mojang para uso propio. Van a la carpeta de datos: nada de Mojang entra en el repositorio ni en el
// programa. Del client.jar solo se sacan los archivos de una lista fija.
package textures

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// Situaciones.
const (
	Off         = "off"
	Downloading = "downloading"
	Ready       = "ready"
)

const (
	doneFile   = "listo" // su contenido es la versión de la que salieron
	jarFile    = "client.jar"
	maxJar     = 100 << 20
	maxEntry   = 8 << 20
	maxEntries = 50000
	maxSide    = 1024
	maxVersion = 128
	timeout    = 10 * time.Minute

	blockDir    = "assets/minecraft/textures/block/"
	panoramaDir = "assets/minecraft/textures/gui/title/background/"
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// blocks son las texturas que usan la interfaz y el mapa. Las que una versión no traiga se saltan.
var blocks = []string{
	"grass_block_top", "grass_block_side", "dirt", "stone", "sand", "red_sand", "gravel", "cobblestone", "bricks", "oak_planks",
	"oak_log", "oak_log_top", "spruce_log_top", "birch_log_top", "oak_leaves", "spruce_leaves", "birch_leaves", "snow", "ice",
	"water_still", "lava_still", "diamond_ore", "gold_ore", "emerald_ore", "redstone_ore", "sandstone", "sandstone_top",
	"cactus_side", "cactus_top", "deepslate", "andesite", "granite", "diorite", "netherrack", "end_stone", "obsidian",
	"terracotta", "clay", "podzol_top", "mycelium_top", "moss_block", "bookshelf",
}

// entities son las que no son bloques: el cofre y la skin de Steve, para los cubos de las secciones. Steve cambió de
// sitio en la 1.19.3; vale la que traiga la versión.
var entities = map[string]string{
	"assets/minecraft/textures/entity/chest/normal.png":      "chest",
	"assets/minecraft/textures/entity/player/wide/steve.png": "steve",
	"assets/minecraft/textures/entity/steve.png":             "steve",
}

// required son las que tienen que estar para darlo por bueno.
var required = []string{"grass_block_top", "grass_block_side", "dirt", "stone"}

// En el juego estas vienen en gris y se tiñen según el bioma; se usa el de las llanuras.
var tints = map[string]color.RGBA{
	"grass_block_top": {0x91, 0xbd, 0x59, 255}, "oak_leaves": {0x77, 0xab, 0x2f, 255}, "spruce_leaves": {0x61, 0x99, 0x61, 255},
	"birch_leaves": {0x80, 0xa7, 0x55, 255}, "water_still": {0x3f, 0x76, 0xe4, 255},
}

var panoramas = []string{"panorama_0", "panorama_1", "panorama_2", "panorama_3", "panorama_4", "panorama_5"}

// Options son las piezas que necesita.
type Options struct {
	// Dir es la carpeta donde se guardan, dentro de la de datos.
	Dir string
	// Client dice de dónde bajar el client.jar oficial y de qué versión es.
	Client func(context.Context) (versions.File, string, error)
	// Fetch descarga y comprueba la huella.
	Fetch func(context.Context, *os.Root, install.File) error
	Log   *slog.Logger
}

// Service gestiona las texturas originales.
type Service struct {
	o       Options
	mu      sync.Mutex
	busy    bool
	problem string
	colors  map[string]color.RGBA
	wg      sync.WaitGroup
}

// New crea un Service.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o}
}

// Status es la situación de las texturas originales.
type Status struct {
	State   string `json:"state"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Status dice en qué punto está.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *Service) statusLocked() Status {
	if s.busy {
		return Status{State: Downloading}
	}
	if v, ok := readDone(s.o.Dir); ok {
		return Status{State: Ready, Version: v}
	}
	return Status{State: Off, Error: s.problem}
}

func readDone(dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", false
	}
	defer root.Close()
	info, err := root.Lstat(doneFile)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxVersion {
		return "", false
	}
	f, err := root.Open(doneFile)
	if err != nil {
		return "", false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxVersion {
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxVersion+1))
	if err != nil || len(data) > maxVersion {
		return "", false
	}
	return string(data), true
}

// Enable las descarga en segundo plano. ctx corta la descarga al apagar Colmena.
func (s *Service) Enable(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return
	}
	s.busy, s.problem, s.colors = true, "", nil
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		err := s.download(ctx)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.busy, s.colors = false, nil
		if err != nil {
			s.o.Log.Warn("texturas originales", "error", err)
			s.problem = "no se pudieron descargar de Mojang; revisa la conexión y vuelve a intentarlo"
			_ = os.RemoveAll(s.o.Dir)
		}
	}()
}

// Disable las borra.
func (s *Service) Disable() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return fault.Conflict("la descarga está en marcha; espera a que termine")
	}
	s.problem, s.colors = "", nil
	return os.RemoveAll(s.o.Dir)
}

// Wait espera a la descarga en marcha.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) download(ctx context.Context) (err error) {
	file, version, err := s.o.Client(ctx)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(s.o.Dir); err != nil {
		return err
	}
	if err := os.MkdirAll(s.o.Dir, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.o.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	err = s.o.Fetch(ctx, root, install.File{URL: file.URL, Algorithm: file.Algorithm, Sum: file.Sum, Dest: jarFile, Max: maxJar,
		AllowedHosts: []string{"piston-data.mojang.com", "launcher.mojang.com"}})
	if err != nil {
		return err
	}
	jar, err := root.Open(jarFile)
	if err != nil {
		return err
	}
	info, err := jar.Stat()
	if err == nil && (!info.Mode().IsRegular() || info.Size() > maxJar) {
		err = errors.New("el client.jar no es válido o es demasiado grande")
	}
	if err == nil {
		err = extract(root, jar, info.Size())
	}
	if err = errors.Join(err, jar.Close(), root.Remove(jarFile)); err != nil {
		return err
	}
	return root.WriteFile(doneFile, []byte(version), 0o640)
}

// extract saca del jar solo los archivos de la lista, con nombres propios: lo que diga el zip no
// decide dónde se escribe nada.
func extract(root *os.Root, jar io.ReaderAt, size int64) error {
	if size < 0 || size > maxJar {
		return errors.New("el client.jar es demasiado grande")
	}
	z, err := zip.NewReader(jar, size)
	if err != nil {
		return err
	}
	if len(z.File) > maxEntries {
		return errors.New("el client.jar tiene demasiados archivos")
	}
	wanted := map[string]string{}
	for _, n := range blocks {
		wanted[blockDir+n+".png"] = n
	}
	for _, n := range panoramas {
		wanted[panoramaDir+n+".png"] = n
	}
	maps.Copy(wanted, entities)
	found := map[string]bool{}
	for _, entry := range z.File {
		name, ok := wanted[entry.Name]
		if !ok || found[name] {
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("%s: no es un archivo normal", name)
		}
		data, err := convert(entry, name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := root.WriteFile(name+".png", data, 0o640); err != nil {
			return err
		}
		found[name] = true
	}
	if i := slices.IndexFunc(required, func(n string) bool { return !found[n] }); i >= 0 {
		return fmt.Errorf("el client.jar no trae la textura %s", required[i])
	}
	return nil
}

// convert comprueba que sea un PNG de tamaño razonable y lo vuelve a codificar; a los bloques les
// deja el primer fotograma y les pone el color del bioma.
func convert(entry *zip.File, name string) ([]byte, error) {
	in, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	data, err := io.ReadAll(io.LimitReader(in, maxEntry+1))
	if err != nil || len(data) > maxEntry {
		return nil, errors.New("archivo dañado o demasiado grande")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Width > maxSide || cfg.Height < 1 || cfg.Height > maxSide {
		return nil, errors.New("no es un PNG válido")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out image.Image = img
	if !strings.HasPrefix(name, "panorama_") {
		side := min(cfg.Width, cfg.Height)
		dst := image.NewNRGBA(image.Rect(0, 0, side, side))
		draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
		if tint, ok := tints[name]; ok {
			for i := 0; i+3 < len(dst.Pix); i += 4 {
				for j, c := range []uint8{tint.R, tint.G, tint.B} {
					dst.Pix[i+j] = uint8(int(dst.Pix[i+j]) * int(c) / 255) //nolint:gosec // no pasa de 255
				}
			}
		}
		out = dst
	}
	var b bytes.Buffer
	if err := png.Encode(&b, out); err != nil {
		return nil, err
	}
	if b.Len() > maxEntry {
		return nil, errors.New("archivo dañado o demasiado grande")
	}
	return b.Bytes(), nil
}

// Open lee una textura ya descargada.
func (s *Service) Open(name string) ([]byte, time.Time, error) {
	missing := fault.NotFound("esa textura no está disponible")
	if !slices.Contains(blocks, name) && !slices.Contains(panoramas, name) && !slices.Contains(slices.Collect(maps.Values(entities)), name) {
		return nil, time.Time{}, missing
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.statusLocked().State != Ready {
		return nil, time.Time{}, missing
	}
	root, err := os.OpenRoot(s.o.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, time.Time{}, missing
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	defer root.Close()
	file := name + ".png"
	info, err := root.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) || err == nil && (!info.Mode().IsRegular() || info.Size() > maxEntry) {
		return nil, time.Time{}, missing
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	f, err := root.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, time.Time{}, missing
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxEntry {
		return nil, time.Time{}, missing
	}
	data, err := io.ReadAll(io.LimitReader(f, maxEntry+1))
	if err != nil {
		return nil, time.Time{}, err
	}
	if len(data) > maxEntry || !bytes.HasPrefix(data, pngMagic) {
		return nil, time.Time{}, missing
	}
	return data, fi.ModTime(), nil
}

// Palette es el color medio de cada bloque visto desde arriba, para el mapa, y una marca que cambia
// cuando cambian las texturas. Sin texturas originales, nada.
func (s *Service) Palette() (map[string]color.RGBA, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.statusLocked()
	if st.State != Ready {
		return nil, ""
	}
	if s.colors == nil {
		root, err := os.OpenRoot(s.o.Dir)
		if err != nil {
			return nil, ""
		}
		defer root.Close()
		colors := map[string]color.RGBA{}
		// En este orden, la cara de arriba gana a la de lado.
		for _, top := range []bool{false, true} {
			for _, name := range blocks {
				block := strings.TrimSuffix(strings.TrimSuffix(name, "_top"), "_still")
				if (block != name) != top || name == "grass_block_side" {
					continue
				}
				if c, ok := average(root, name+".png"); ok {
					colors[block] = c
				}
			}
		}
		if len(colors) == 0 {
			return nil, ""
		}
		if c, ok := colors["snow"]; ok {
			colors["snow_block"] = c
		}
		s.colors = colors
	}
	return maps.Clone(s.colors), st.Version
}

func average(root *os.Root, name string) (color.RGBA, bool) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxEntry {
		return color.RGBA{}, false
	}
	f, err := root.Open(name)
	if err != nil {
		return color.RGBA{}, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > maxEntry {
		return color.RGBA{}, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxEntry+1))
	if err != nil || len(data) > maxEntry {
		return color.RGBA{}, false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Width > maxSide || cfg.Height < 1 || cfg.Height > maxSide {
		return color.RGBA{}, false
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return color.RGBA{}, false
	}
	var r, g, b, n uint64
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			c, _ := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 128 {
				continue
			}
			r, g, b, n = r+uint64(c.R), g+uint64(c.G), b+uint64(c.B), n+1
		}
	}
	if n == 0 {
		return color.RGBA{}, false
	}
	return color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), 255}, true //nolint:gosec // medias de bytes
}
