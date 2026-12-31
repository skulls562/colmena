// Package icons trae los iconos que publican las tiendas de mods y plugins, para servirlos desde Colmena: el navegador de
// quien mira no habla con nadie más. La dirección la da siempre la tienda, nunca quien pide, y solo se sale por HTTPS a
// los servidores de esa tienda. Lo que vuelve es de un desconocido: se comprueba que sea una imagen de las admitidas y
// no se guarda ni se enseña nada más (tampoco SVG, que puede llevar código).
package icons

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"  // formatos admitidos
	_ "image/jpeg" // formatos admitidos
	_ "image/png"  // formatos admitidos
	"net/http"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/netguard"
)

const (
	// maxBytes sobra: Modrinth, la que más deja, admite iconos de 256 KB.
	maxBytes = 512 << 10
	maxSide  = 4096
	// Un icono nuevo trae otra dirección, así que lo guardado vale mucho tiempo.
	hitTTL = 7 * 24 * time.Hour
	// missTTL es cuánto se recuerda uno que no se pudo traer.
	missTTL = 10 * time.Minute
	timeout = 10 * time.Second
	// maxConcurrent acota las descargas a la vez.
	maxConcurrent = 6
	maxFiles      = 2000
	maxMissing    = 5000
)

// Options son las piezas que necesita.
type Options struct {
	// Dir es la carpeta de la caché.
	Dir       string
	UserAgent string
	// HTTP hace las descargas; nil usa uno que solo sale a Internet por HTTPS.
	HTTP *http.Client
	Now  func() time.Time
}

// Service trae y guarda iconos.
type Service struct {
	feed  *feed.Client
	now   func() time.Time
	slots chan struct{}

	mu      sync.Mutex
	missing map[string]time.Time // dirección → hasta cuándo no insistir
}

// New crea un Service.
func New(o Options) *Service {
	if o.HTTP == nil {
		o.HTTP = netguard.Policy{HTTPSOnly: true}.Client(timeout)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{
		feed: feed.New(feed.Options{CacheDir: o.Dir, UserAgent: o.UserAgent, HTTP: o.HTTP, MaxFiles: maxFiles, Now: o.Now}),
		now:  o.Now, slots: make(chan struct{}, maxConcurrent), missing: map[string]time.Time{},
	}
}

// Get trae la imagen de una dirección si es de uno de esos servidores, con su tipo. Sin imagen, data es nil.
func (s *Service) Get(ctx context.Context, address string, hosts []string) (data []byte, kind string) {
	if address == "" || len(hosts) == 0 || s.gone(address) {
		return nil, ""
	}
	wait, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-wait.Done():
		return nil, ""
	}
	_, err := s.feed.Get(wait, feed.Request{URL: address, TTL: hitTTL, AllowedHosts: hosts, MaxBody: maxBytes}, func(body []byte) (err error) {
		kind, err = Kind(body)
		data = body
		return err
	})
	if err != nil {
		if ctx.Err() == nil {
			s.miss(address)
		}
		return nil, ""
	}
	return data, kind
}

func (s *Service) gone(address string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.missing[address])
}

func (s *Service) miss(address string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.missing) >= maxMissing {
		clear(s.missing)
	}
	s.missing[address] = s.now().Add(missTTL)
}

var errImage = errors.New("no es una imagen PNG, JPG, GIF o WebP de tamaño razonable")

// Kind dice el tipo de una imagen mirando su contenido, sin fiarse de lo que diga el servidor.
func Kind(data []byte) (string, error) {
	if len(data) > maxBytes {
		return "", errImage
	}
	if width, height, ok := webp(data); ok {
		return "image/webp", side(width, height)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", errImage
	}
	return "image/" + format, side(cfg.Width, cfg.Height)
}

func side(width, height int) error {
	if width < 1 || height < 1 || width > maxSide || height > maxSide {
		return errImage
	}
	return nil
}

// webp lee las medidas de un WebP (https://developers.google.com/speed/webp/docs/riff_container). La biblioteca de Go no
// lo entiende y no hace falta descomprimirlo.
func webp(b []byte) (width, height int, ok bool) {
	const header = 30
	if len(b) < header || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	switch string(b[12:16]) {
	case "VP8 ":
		return int(binary.LittleEndian.Uint16(b[26:]) & 0x3fff), int(binary.LittleEndian.Uint16(b[28:]) & 0x3fff), true
	case "VP8L":
		bits := binary.LittleEndian.Uint32(b[21:])
		return int(bits&0x3fff) + 1, int(bits>>14&0x3fff) + 1, b[20] == 0x2f
	case "VP8X":
		size := func(p []byte) int { return int(p[0]) | int(p[1])<<8 | int(p[2])<<16 }
		return size(b[24:]) + 1, size(b[27:]) + 1, true
	}
	return 0, 0, false
}
