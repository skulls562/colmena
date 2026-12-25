package mapa

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/files"
)

const (
	// El mapa se guarda dentro de la instancia, en la carpeta de Colmena.
	imageFile = files.Private + "/mapa.png"
	stampFile = files.Private + "/mapa.txt"
	maxImage  = 2 << 20
	timeout   = 30 * time.Second
	// drawing cambia cuando cambia el dibujo: así se rehacen los mapas guardados con el anterior.
	drawing = "2"
)

// Service guarda los mapas y los rehace en segundo plano, de uno en uno.
type Service struct {
	ctx  context.Context
	log  *slog.Logger
	slot chan struct{}
	mu   sync.Mutex
	busy map[string]bool
	wg   sync.WaitGroup
}

// New crea un Service; al cancelar ctx se abandona lo que se esté dibujando.
func New(ctx context.Context, log *slog.Logger) *Service {
	return &Service{ctx: ctx, log: log, slot: make(chan struct{}, 1), busy: map[string]bool{}}
}

// Request es de qué instancia se quiere el mapa.
type Request struct {
	// Dir es la carpeta de la instancia y World, la del mundo que usa.
	Dir, World string
	// Online indica que el servidor está en marcha: entonces solo se rehace si hay una copia nueva.
	Online bool
	// Backup es cuándo terminó la última copia; cero si no hay.
	Backup time.Time
	// Palette son los colores de las texturas originales, si se usan, y Look, de cuáles son.
	Palette map[string]color.RGBA
	Look    string
}

// Get devuelve el mapa guardado, o nil si aún no hay, y si hace falta lo manda rehacer. No espera.
func (s *Service) Get(q Request) ([]byte, time.Time, error) {
	root, err := os.OpenRoot(q.Dir)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer root.Close()
	level, err := root.Lstat(path.Join(q.World, "level.dat"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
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

	stale := string(old) != stamp
	if q.Online {
		// Los sellos de un dibujo anterior se rehacen aunque el servidor esté en marcha.
		outdated := same && (len(parts) != 4 || parts[3] != look)
		stale = outdated || backup != 0 && (!same || parts[2] != fmt.Sprint(backup))
	}
	if stale {
		s.render(q, stamp)
	}
	if !same {
		return nil, time.Time{}, nil
	}
	img, at, err := read(root, imageFile, maxImage)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return img, at, err
}

// Wait espera a lo que se esté dibujando.
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) render(q Request, stamp string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[q.Dir] {
		return
	}
	s.busy[q.Dir] = true
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.busy, q.Dir)
			s.mu.Unlock()
		}()
		select {
		case s.slot <- struct{}{}:
			defer func() { <-s.slot }()
		case <-s.ctx.Done():
			return
		}
		if err := s.draw(q, stamp); err != nil {
			s.log.Warn("mapa del mundo", "dir", q.Dir, "error", err)
		}
	}()
}

func (s *Service) draw(q Request, stamp string) error {
	root, err := os.OpenRoot(q.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	img, err := Render(ctx, root, q.World, q.Palette)
	if s.ctx.Err() != nil {
		return nil
	}
	if err := root.Mkdir(files.Private, 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if !plainDir(root, files.Private) {
		return errors.New("la carpeta de Colmena es un enlace")
	}
	// El sello se guarda también si falla, para no reintentar en cada consulta.
	switch {
	case err == nil:
		err = write(root, imageFile, img)
	default:
		_ = root.Remove(imageFile)
		if errors.Is(err, ErrEmpty) {
			err = nil
		}
	}
	return errors.Join(err, write(root, stampFile, []byte(stamp)))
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
	b, err := io.ReadAll(io.LimitReader(f, limit))
	return b, info.ModTime(), err
}

// write sustituye un archivo de una vez, sin escribir a través de un enlace.
func write(root *os.Root, name string, data []byte) error {
	tmp := name + ".tmp"
	_ = root.Remove(tmp)
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
