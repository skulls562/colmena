package server

import (
	"net/http"
	"path/filepath"

	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/mc/feed"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/template"
)

// Options configura el módulo de Minecraft.
type Options struct {
	// DataDir es la carpeta de datos de Colmena.
	DataDir   string
	UserAgent string
	Installer *install.Installer
	Isolator  isolate.Isolator
	// HTTP hace las consultas; nil usa uno seguro. Solo se cambia en pruebas.
	HTTP *http.Client
	// JavaHomes son las carpetas donde buscar Java; nil mira en el sistema.
	JavaHomes func() []string
}

// Module reúne lo que Colmena sabe hacer con Minecraft.
type Module struct {
	Releases  *versions.Service
	Inspector *Inspector
}

// New monta el módulo y registra su proveedor en el Installer.
func New(o Options) *Module {
	sources := feed.New(feed.Options{CacheDir: filepath.Join(o.DataDir, "cache", "minecraft"), UserAgent: o.UserAgent, HTTP: o.HTTP})
	releases := versions.New(sources)
	runtimes := java.New(java.Options{Dir: filepath.Join(o.DataDir, "runtimes"), Feed: sources, Installer: o.Installer, Homes: o.JavaHomes})
	o.Installer.Register(template.MinecraftServer, &Provider{Versions: releases, Java: runtimes, Isolator: o.Isolator})
	return &Module{Releases: releases, Inspector: &Inspector{Java: runtimes, Releases: releases}}
}
