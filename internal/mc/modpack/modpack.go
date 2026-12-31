// Package modpack instala modpacks: los .mrpack de Modrinth, los de CurseForge y los paquetes de
// servidor en un zip cualquiera.
//
// Un modpack lo escribe un desconocido. Primero se guarda aparte y se lee sin extraerlo; el
// usuario ve qué trae, también sus guiones, y solo entonces se instala. Nada suyo se ejecuta al
// instalarlo, y no puede tocar el servidor, los operadores ni los ajustes de acceso.
package modpack

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/curseforge"
	"github.com/skulls562/colmena/internal/mc/versions"
	"github.com/skulls562/colmena/internal/task"
)

const (
	// MaxPack es el tamaño máximo de un modpack.
	MaxPack = 2 << 30
	// keepFor es cuánto se guarda un pack a la espera de que lo instalen, y keepMax, cuántos.
	keepFor  = 2 * time.Hour
	keepMax  = 5
	suffix   = ".zip"
	dirPerm  = 0o750
	filePerm = 0o640
)

// Options configura un Service.
type Options struct {
	// Dir es donde se guardan los packs que aún no se instalan. Se vacía al empezar.
	Dir        string
	Content    *content.Service
	Fetcher    content.Fetcher
	CurseForge *curseforge.Source
}

// Service instala modpacks.
type Service struct {
	Options
	now func() time.Time

	mu    sync.Mutex
	packs map[string]*stored

	// reading deja leer un solo perfil a la vez: el índice de un zip ajeno puede ocupar decenas de MB en memoria.
	reading sync.Mutex
}

type stored struct {
	parsed
	owner string
	at    time.Time
	// busy cuenta las instalaciones que lo están usando.
	busy int
}

// New prepara la carpeta de los packs.
func New(o Options) (*Service, error) {
	if err := errors.Join(os.RemoveAll(o.Dir), os.MkdirAll(o.Dir, dirPerm)); err != nil {
		return nil, fmt.Errorf("preparar la carpeta de modpacks: %w", err)
	}
	return &Service{Options: o, now: time.Now, packs: map[string]*stored{}}, nil
}

// Preview es lo que se enseña de un pack antes de instalarlo.
type Preview struct {
	// Token lo identifica para instalarlo. Caduca.
	Token   string
	Format  string
	Name    string
	Version string
	// Software, MCVersion y Loader van vacíos si el pack no lo dice y hay que elegirlos.
	Software, MCVersion, Loader string
	// Files es cuántos archivos se descargan y Size, lo que ocupa todo.
	Files int
	Size  int64
	// ClientOnly es cuántos se saltan por ser solo para el cliente.
	ClientOnly int
	// Mods son los que trae, cada uno en su grupo; los de content.ClientSide no se instalan.
	Mods []content.PackMod
	// ServerPack indica que se usa el paquete para servidores que publica su autor.
	ServerPack bool
	Scripts    []Script
	// Ignored son los archivos que no se instalan porque solo los decide el dueño del servidor.
	Ignored  []string
	Manual   []content.ManualFile
	Warnings []string
	// Seal resume lo que se instalaría: cambia si cambia cualquier archivo, guion o dato del pack.
	// Se devuelve al instalar para comprobar que es el mismo que se vio.
	Seal string
}

func (s *stored) preview(token string) Preview {
	p := Preview{
		Token: token, Format: s.format, Name: s.name, Version: s.version, Software: s.software, MCVersion: s.mc, Loader: s.loader,
		Size: s.extracted, Mods: append([]content.PackMod{}, s.mods...), ServerPack: s.fromServerPack, Scripts: append([]Script{}, s.scripts...),
		Ignored: append([]string{}, s.ignored...), Manual: s.byHand(), Warnings: append([]string{}, s.warnings...),
		Seal: s.seal(),
	}
	for _, f := range s.files {
		if !s.leaves(f.path) {
			p.Files++
			p.Size += f.size
		}
	}
	p.Warnings = append(p.Warnings, s.unchecked()...)
	for _, m := range s.mods {
		if m.Group == content.ClientSide {
			p.ClientOnly++
		}
	}
	return p
}

// seal es el sello del pack: sus datos y, uno a uno, los archivos que descarga y los guiones que trae.
func (s *stored) seal() string {
	h := sha256.New()
	put := func(parts ...any) { fmt.Fprintln(h, len(parts), fmt.Sprint(parts...)) }
	put(s.format, s.name, s.version, s.software, s.mc, s.loader, s.source, s.project, s.versionID, s.extracted, s.fromServerPack)
	for _, f := range s.files {
		put("file", f.path, f.url, f.algorithm, f.sum, f.size)
	}
	for _, m := range s.mods {
		put("mod", m.File, m.Group)
	}
	for _, m := range s.manual {
		put("manual", m.Name, m.File, m.URL, m.SHA1)
	}
	for _, sc := range s.scripts {
		put("script", sc.Path, sc.Size, sc.Truncated, sc.Keepable, sc.Text)
	}
	for _, name := range s.ignored {
		put("ignored", name)
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// Verify comprueba que el pack preparado con ese token es de owner y es el que se vio, el del sello confirm.
func (s *Service) Verify(owner, token, confirm string) error {
	p, err := s.Look(owner, token)
	if err != nil {
		return err
	}
	if p.Seal != confirm {
		return ErrChanged
	}
	return nil
}

// Discard olvida un pack de owner que nadie va a instalar. Si está en uso o es de otra cuenta, lo deja.
func (s *Service) Discard(owner, token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x, ok := s.packs[token]; ok && x.owner == owner && x.busy == 0 {
		s.drop(token)
	}
}

// ErrChanged es el error de confirmar un pack distinto del que se vio.
var ErrChanged = fault.Conflict("el modpack cambió desde que lo viste: vuelve a mirarlo")

// open abre la carpeta de los packs.
func (s *Service) open() (*os.Root, error) { return os.OpenRoot(s.Dir) }

// Receive guarda y lee un pack que sube el usuario. Los errores de r llegan tal cual.
func (s *Service) Receive(ctx context.Context, owner string, r io.Reader) (Preview, error) {
	return s.store(ctx, owner, func(root *os.Root, name string) (parsed, error) {
		out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePerm)
		if err != nil {
			return parsed{}, files.Explain(err)
		}
		n, err := io.Copy(out, io.LimitReader(r, MaxPack+1))
		if err = errors.Join(err, out.Close()); err != nil {
			return parsed{}, err
		}
		if n > MaxPack {
			return parsed{}, fault.TooLarge("el modpack supera el máximo de %d MB", MaxPack>>20)
		}
		p, err := s.read(ctx, root, name, false)
		p.source = content.Local
		return p, err
	})
}

// Fetch descarga y lee un pack de una tienda. version vacía elige la más nueva y estable.
func (s *Service) Fetch(ctx context.Context, owner, source, id, version string) (Preview, error) {
	src, err := s.Content.Source(source)
	if err != nil {
		return Preview{}, err
	}
	info := src.Info()
	switch {
	case !slices.Contains(info.Kinds, content.Modpack):
		return Preview{}, fault.Invalid("source", "%s no tiene modpacks", info.Name)
	case info.NeedsKey && !info.KeySet:
		return Preview{}, content.KeyMissing(info.Name)
	case !content.ValidID(id) || version != "" && !content.ValidID(version):
		return Preview{}, fault.Invalid("id", "ese identificador no es válido")
	}
	v, err := pickVersion(ctx, src, id, version)
	if err != nil {
		return Preview{}, err
	}
	if v.Manual != "" {
		return Preview{}, content.ManualNeeded("el modpack", v.Manual)
	}
	return s.store(ctx, owner, func(root *os.Root, name string) (parsed, error) {
		p, err := s.download(ctx, root, src, v, name, false)
		if err == nil && v.ServerPack != "" {
			err = s.preferServerPack(ctx, root, src, v, name, &p)
		}
		p.source, p.project, p.versionID = source, v.ProjectID, v.ID
		return p, err
	})
}

func pickVersion(ctx context.Context, src content.Source, id, version string) (content.Version, error) {
	if version != "" {
		v, err := src.Version(ctx, id, version)
		if err == nil && v.ProjectID != id {
			return content.Version{}, fault.Invalid("version_id", "esa versión es de otro proyecto")
		}
		return v, err
	}
	list, err := src.Versions(ctx, id, content.Target{})
	if err != nil {
		return content.Version{}, err
	}
	v, ok := content.Pick(list, content.Target{}, content.Alpha)
	if !ok {
		return content.Version{}, fault.Conflict("ese modpack no tiene ninguna versión publicada")
	}
	return v, nil
}

// store guarda y lee un pack con save, separa sus mods y lo deja listo para instalarse.
func (s *Service) store(ctx context.Context, owner string, save func(root *os.Root, name string) (parsed, error)) (Preview, error) {
	s.expire()
	if err := files.Room(s.Dir, 1, files.MinFree); err != nil {
		return Preview{}, err
	}
	root, err := s.open()
	if err != nil {
		return Preview{}, err
	}
	defer root.Close()
	token := task.NewID() + task.NewID()
	name := token + suffix
	p, err := save(root, name)
	if err == nil {
		err = s.sort(ctx, root, name, &p)
	}
	if err != nil {
		return Preview{}, errors.Join(err, root.RemoveAll(name))
	}
	if p.name == "" {
		p.name = "Modpack"
	}
	x := &stored{parsed: p, owner: owner, at: s.now()}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.packs[token] = x
	return x.preview(token), nil
}

func (s *Service) read(ctx context.Context, root *os.Root, name string, forServer bool) (parsed, error) {
	p, refs, err := parse(ctx, root, name, forServer)
	if err != nil {
		return parsed{}, files.Explain(err)
	}
	if len(refs) == 0 {
		return p, nil
	}
	if s.CurseForge.Info().KeySet {
		return p, s.lookUp(ctx, &p, refs)
	}
	return parsed{}, content.KeyMissing("CurseForge")
}

// lookUp averigua qué son los archivos de un pack de CurseForge, que solo trae sus números.
func (s *Service) lookUp(ctx context.Context, p *parsed, refs []int) error {
	found, err := s.CurseForge.Files(ctx, refs)
	if err != nil {
		return err
	}
	others := 0
	for _, x := range found {
		v := x.Version
		if x.Project.Kind != content.Mod {
			others++ // texturas, sombreados… son del cliente
			continue
		}
		m := content.PackMod{Name: x.Project.Name, File: content.ModPath(x.Project, v), Sum: v.File.Sum, Side: v.Side, Why: content.WhyStore,
			Source: curseforge.ID, ID: x.Project.ID, Dependencies: v.Dependencies}
		if v.Manual != "" {
			manual := content.ManualFile{Name: tidy(x.Project.Name), File: tidy(v.File.Name), URL: v.Manual, SHA1: v.File.Sum}
			p.manual, m.File = append(p.manual, manual), manualPath(manual)
		} else {
			p.files = append(p.files, download{m.File, v.File.URL, v.File.Algorithm, v.File.Sum, min(max(v.File.Size, 0), maxDownload)})
		}
		p.mods = append(p.mods, m)
	}
	p.hosts = s.CurseForge.Hosts()
	if missing := len(slices.Compact(slices.Sorted(slices.Values(refs)))) - len(found); missing > 0 {
		p.warnings = append(p.warnings, fmt.Sprintf("%d archivos del modpack ya no existen en CurseForge.", missing))
	}
	if others > 0 {
		p.warnings = append(p.warnings, fmt.Sprintf("Se saltan %d archivos que no son mods, como texturas o sombreados.", others))
	}
	return p.checkFiles()
}

// expire borra los packs que nadie instaló, los más viejos primero.
func (s *Service) expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		oldest := ""
		for token, x := range s.packs {
			if x.busy == 0 && (oldest == "" || x.at.Before(s.packs[oldest].at)) {
				oldest = token
			}
		}
		if oldest == "" || len(s.packs) < keepMax && s.now().Sub(s.packs[oldest].at) < keepFor {
			return
		}
		s.drop(oldest)
	}
}

// drop olvida un pack. Llamar con mu.
func (s *Service) drop(token string) {
	delete(s.packs, token)
	_ = os.Remove(filepath.Join(s.Dir, token+suffix)) // si queda, se borra al volver a abrir Colmena
}

// Choice es lo que decide el usuario tras ver el pack.
type Choice struct {
	// Software, MCVersion y Loader solo cuentan si el pack no lo dice.
	Software, MCVersion, Loader string
	// KeepScripts son las rutas de los guiones que quiere conservar. Los demás no se instalan.
	KeepScripts []string
}

// Plan es un pack listo para instalar en una instancia que tenga ese servidor. Hay que cerrarlo.
type Plan struct {
	Software, MCVersion, Loader string
	Name                        string

	s     *Service
	token string
	pack  parsed
	keep  []string
	done  bool

	mu sync.Mutex
	// hidden son los guiones que llegaron disfrazados de otra cosa; no se instalan.
	hidden []string
	// got son los archivos ya descargados.
	got map[string]bool
}

// Prepare reserva un pack de owner para instalarlo.
func (s *Service) Prepare(owner, token string, c Choice) (*Plan, error) {
	s.expire()
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.packs[token]
	if !ok || x.owner != owner {
		return nil, fault.NotFound("ese modpack ya no está preparado; vuelve a elegirlo")
	}
	p := &Plan{Software: x.software, MCVersion: x.mc, Loader: x.loader, Name: x.name, s: s, token: token, pack: x.parsed, got: map[string]bool{}}
	if p.Software == "" {
		p.Software, p.MCVersion, p.Loader = c.Software, c.MCVersion, c.Loader
		if sw, ok := versions.Find(p.Software); !ok || sw.Kind != versions.KindMods {
			return nil, fault.Invalid("software", "el modpack no dice qué cargador de mods usa; elige Fabric, Quilt, Forge o NeoForge")
		}
		if !versions.IsRelease(p.MCVersion) {
			return nil, fault.Invalid("mc_version", "el modpack no dice para qué versión de Minecraft es; elígela")
		}
	}
	for _, name := range c.KeepScripts {
		i := slices.IndexFunc(x.scripts, func(s Script) bool { return s.Path == name })
		if i < 0 {
			return nil, fault.Invalid("keep_scripts", "el modpack no trae «%s»", tidy(name))
		}
		if !x.scripts[i].Keepable {
			return nil, fault.Invalid("keep_scripts", "«%s» no se puede conservar porque no se pudo enseñar entero; si te fías, súbelo a mano después", tidy(name))
		}
		p.keep = append(p.keep, name)
	}
	x.busy++
	return p, nil
}

// Close suelta el pack y, si se instaló, lo borra.
func (p *Plan) Close() {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	x, ok := p.s.packs[p.token]
	if !ok {
		return
	}
	if x.busy--; x.busy == 0 && p.done {
		p.s.drop(p.token)
	}
}

func mb(n int64) string { return strconv.FormatInt((n+(1<<20)-1)>>20, 10) + " MB" }
