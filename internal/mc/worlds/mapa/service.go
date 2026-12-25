package mapa

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/files"
)

const (
	// El mapa se guarda dentro de la instancia, en la carpeta de Colmena.
	imageBase = "mapa.png"
	stampBase = "mapa.txt"
	imageFile = files.Private + "/" + imageBase
	stampFile = files.Private + "/" + stampBase
	maxImage  = 2 << 20
	timeout   = 30 * time.Second
	// minInterval es lo menos que se espera entre dos redibujados de la misma instancia.
	minInterval = 30 * time.Second
	// drawing cambia cuando cambia el dibujo: así se rehacen los mapas guardados con el anterior.
	drawing = "2"
)

var errTooLarge = errors.New("archivo demasiado grande")

// Service guarda los mapas y los rehace en segundo plano, de uno en uno.
type Service struct {
	ctx      context.Context
	log      *slog.Logger
	slot     chan struct{}
	mu       sync.Mutex
	busy     map[string]bool
	last     map[string]time.Time
	interval time.Duration
	now      func() time.Time
	wg       sync.WaitGroup
}

// New crea un Service; al cancelar ctx se abandona lo que se esté dibujando.
func New(ctx context.Context, log *slog.Logger) *Service {
	return &Service{
		ctx: ctx, log: log, slot: make(chan struct{}, 1),
		busy: map[string]bool{}, last: map[string]time.Time{},
		interval: minInterval, now: time.Now,
	}
}

// Request es de qué instancia se quiere el mapa.
type Request struct {
	// Dir es la carpeta de la instancia y World, la del mundo que usa.
	Dir, World string
	// Online indica que el servidor está en marcha: mientras lo esté no se dibuja.
	Online bool
	// Running, si se da, vuelve a comprobar si el servidor está en marcha antes de dibujar.
	Running func() bool
	// Backup es cuándo terminó la última copia; cero si no hay.
	Backup time.Time
	// Palette son los colores de las texturas originales, si se usan, y Look, de cuáles son.
	Palette map[string]color.RGBA
	Look    string
}

// ValidPNG comprueba que b sea un PNG válido del tamaño del mapa.
func ValidPNG(b []byte) bool {
	if len(b) == 0 || len(b) > maxImage {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != Width || cfg.Height != Height {
		return false
	}
	_, err = png.Decode(bytes.NewReader(b))
	return err == nil
}

// Get devuelve el mapa guardado, o nil si aún no hay, y si hace falta lo manda rehacer. No espera.
func (s *Service) Get(q Request) ([]byte, time.Time, error) {
	root, err := os.OpenRoot(q.Dir)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer root.Close()
	if !plainDir(root, q.World) {
		return nil, time.Time{}, nil
	}
	level, err := root.Lstat(path.Join(q.World, "level.dat"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	if !level.Mode().IsRegular() {
		return nil, time.Time{}, nil
	}
	var backup int64
	if !q.Backup.IsZero() {
		backup = q.Backup.UnixMilli()
	}
	look := drawing + q.Look
	// El sello son cuatro líneas: mundo, fecha de level.dat, fecha de la copia y versión del dibujo.
	stamp := fmt.Sprintf("%s\n%d\n%d\n%s", q.World, level.ModTime().UnixMilli(), backup, look)
	old, _, _ := read(root, stampFile, 4096)
	parts := strings.Split(string(old), "\n")
	same := len(parts) >= 3 && parts[0] == q.World
	online := q.Online || (q.Running != nil && q.Running())
	stale := !online && string(old) != stamp
	if stale {
		s.render(q, stamp)
	}
	if !same {
		return nil, time.Time{}, nil
	}
	img, at, err := read(root, imageFile, maxImage)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, archive.ErrNotRegular) || errors.Is(err, errTooLarge) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	if !ValidPNG(img) {
		if !online && !stale {
			s.render(q, stamp)
		}
		return nil, time.Time{}, nil
	}
	return img, at, nil
}

// Wait espera a lo que se esté dibujando.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Service) render(q Request, stamp string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[q.Dir] {
		return
	}
	now := s.clock()
	for dir, at := range s.last {
		if now.Sub(at) >= s.interval {
			delete(s.last, dir)
		}
	}
	if at, ok := s.last[q.Dir]; ok && now.Sub(at) < s.interval {
		return
	}
	s.busy[q.Dir] = true
	s.last[q.Dir] = now
	s.wg.Add(1)
	go func() {
		ran := false
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.busy, q.Dir)
			if ran {
				s.last[q.Dir] = s.clock()
			} else if s.last[q.Dir].Equal(now) {
				delete(s.last, q.Dir)
			}
			s.mu.Unlock()
		}()
		select {
		case s.slot <- struct{}{}:
			defer func() { <-s.slot }()
		case <-s.ctx.Done():
			return
		}
		var err error
		if ran, err = s.draw(q, stamp); err != nil {
			s.log.Warn("mapa del mundo", "dir", q.Dir, "error", err)
		}
	}()
}

func (s *Service) draw(q Request, stamp string) (bool, error) {
	if q.Online || (q.Running != nil && q.Running()) {
		return false, nil
	}
	root, err := os.OpenRoot(q.Dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	img, err := Render(ctx, root, q.World, q.Palette)
	if s.ctx.Err() != nil {
		return true, nil
	}
	if q.Running != nil && q.Running() {
		return true, nil
	}
	priv, derr := openPrivate(root)
	if derr != nil {
		return true, derr
	}
	defer priv.Close()
	// El sello se guarda también si falla, para no reintentar en cada consulta.
	switch {
	case err == nil:
		err = write(priv, imageBase, img)
	default:
		if info, lerr := priv.Lstat(imageBase); lerr == nil && info.Mode().IsRegular() {
			_ = priv.Remove(imageBase)
		}
		if errors.Is(err, ErrEmpty) {
			err = nil
		}
	}
	return true, errors.Join(err, write(priv, stampBase, []byte(stamp)))
}

// openPrivate abre la carpeta interna como raíz propia y comprueba que no sea un enlace.
func openPrivate(root *os.Root) (*os.Root, error) {
	if err := root.Mkdir(files.Private, 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	dirInfo, err := root.Lstat(files.Private)
	if err != nil {
		return nil, err
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return nil, errors.New("la carpeta de Colmena es un enlace")
	}
	priv, err := root.OpenRoot(files.Private)
	if err != nil {
		return nil, err
	}
	privInfo, err := priv.Stat(".")
	if err != nil || !os.SameFile(dirInfo, privInfo) {
		priv.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("la carpeta de Colmena es un enlace")
	}
	return priv, nil
}

func read(root *os.Root, name string, limit int64) ([]byte, time.Time, error) {
	if !plainDir(root, path.Dir(name)) {
		return nil, time.Time{}, fs.ErrNotExist
	}
	f, info, err := open(root, name)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, time.Time{}, err
	}
	if int64(len(b)) > limit {
		return nil, time.Time{}, errTooLarge
	}
	return b, info.ModTime(), nil
}

// write sustituye un archivo normal dentro de priv sin seguir enlaces.
func write(priv *os.Root, name string, data []byte) error {
	if info, err := priv.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return archive.ErrNotRegular
	}
	tmp := name + ".tmp"
	if info, err := priv.Lstat(tmp); err == nil {
		if !info.Mode().IsRegular() {
			return archive.ErrNotRegular
		}
		if err := priv.Remove(tmp); err != nil {
			return err
		}
	}
	f, err := priv.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = priv.Remove(tmp)
		return err
	}
	if info, err := priv.Lstat(name); err == nil && !info.Mode().IsRegular() {
		_ = priv.Remove(tmp)
		return archive.ErrNotRegular
	}
	if err := priv.Rename(tmp, name); err != nil {
		_ = priv.Remove(tmp)
		return err
	}
	return nil
}
