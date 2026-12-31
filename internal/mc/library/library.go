// Package library monta las tiendas de contenido de Minecraft y lo que se hace con ellas.
package library

import (
	"cmp"
	"context"
	"net/http"
	"path/filepath"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/curseforge"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/hangar"
	"github.com/skulls562/colmena/internal/mc/icons"
	"github.com/skulls562/colmena/internal/mc/modpack"
	"github.com/skulls562/colmena/internal/mc/modrinth"
	"github.com/skulls562/colmena/internal/netguard"
)

const (
	askTimeout = 30 * time.Second
	// maxCached acota las respuestas guardadas: hay una por búsqueda.
	maxCached = 2000
)

// Options configura una Library.
type Options struct {
	// DataDir es la carpeta de datos de Colmena.
	DataDir   string
	UserAgent string
	Fetcher   content.Fetcher
	Settings  curseforge.Settings
	Sealer    curseforge.Sealer
	// HTTP hace las consultas; nil usa uno solo HTTPS que no alcanza la red local. Solo se cambia
	// en pruebas.
	HTTP *http.Client
}

// Library reúne las tiendas, el contenido de las instancias y los modpacks.
type Library struct {
	Content  *content.Service
	Modpacks *modpack.Service
	// Icons trae los iconos que publican las tiendas.
	Icons *icons.Service

	key   *curseforge.Key
	http  *http.Client
	agent string
}

// New monta la Library. Con un error de clave ilegible devuelve también la Library, que funciona
// sin ella.
func New(ctx context.Context, o Options) (*Library, error) {
	client := cmp.Or(o.HTTP, netguard.Policy{HTTPSOnly: true}.Client(askTimeout))
	key, keyErr := curseforge.LoadKey(ctx, o.Settings, o.Sealer)
	source := func(name string, c *http.Client) *feed.Client {
		return feed.New(feed.Options{CacheDir: filepath.Join(o.DataDir, "cache", name), UserAgent: o.UserAgent, HTTP: c, MaxFiles: maxCached})
	}
	curse := curseforge.New(source(curseforge.ID, curseforge.WithKey(client, key.Get)), key.Get)
	shop := content.New(o.Fetcher, modrinth.New(source(modrinth.ID, modrinth.Limit(client))), hangar.New(source(hangar.ID, client)), curse)
	packs, err := modpack.New(modpack.Options{Dir: filepath.Join(o.DataDir, "modpacks"), Content: shop, Fetcher: o.Fetcher, CurseForge: curse})
	if err != nil {
		return nil, err
	}
	// Con el cliente pelado: la clave de CurseForge solo va a su API, no a donde guarda las imágenes.
	pictures := icons.New(icons.Options{Dir: filepath.Join(o.DataDir, "cache", "iconos"), UserAgent: o.UserAgent, HTTP: client})
	return &Library{Content: shop, Modpacks: packs, Icons: pictures, key: key, http: client, agent: o.UserAgent}, keyErr
}

// CurseForgeKeySet indica si hay clave de CurseForge.
func (l *Library) CurseForgeKeySet() bool { return l.key.Get() != "" }

// SetCurseForgeKey guarda la clave del usuario, o la borra si va vacía. verified es false si no se
// pudo preguntar a CurseForge si vale; una que rechaza no se guarda.
func (l *Library) SetCurseForgeKey(ctx context.Context, key string) (verified bool, err error) {
	if key != "" {
		if !curseforge.ValidKey(key) {
			return false, fault.Invalid("key", "eso no parece una clave de CurseForge; cópiala entera de console.curseforge.com")
		}
		err := curseforge.CheckKey(ctx, l.http, l.agent, key)
		if err != nil && !fault.Is(err, fault.KindUnavailable) {
			return false, err
		}
		verified = err == nil
	}
	return verified, l.key.Set(ctx, key)
}
