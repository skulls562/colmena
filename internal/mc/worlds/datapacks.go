package worlds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/safepath"
)

const (
	packsDir = "datapacks"
	packMeta = "pack.mcmeta"
	packZip  = ".zip"
	// serverPack lo crea y lo cuida el propio servidor.
	serverPack = "bukkit"

	// MaxPack es el tamaño de un paquete de datos subido, y maxPackPlain, lo que puede ocupar dentro.
	MaxPack       = 128 << 20
	maxPackPlain  = 1 << 30
	maxPackFiles  = 50_000
	maxPackIndex  = 4 << 20
	maxPacks      = 200
	maxMeta       = 64 << 10
	maxPackText   = 200
	maxTextNested = 8
)

type cachedPack struct {
	description string
	format      int
	problem     string
}

// Datapack es un paquete de datos de un mundo.
type Datapack struct {
	// File es su archivo o carpeta dentro de datapacks.
	File        string
	Folder      bool
	Description string
	Format      int
	Size        int64
	// Enabled dice si el servidor lo tenía puesto al guardar por última vez; nil si aún no lo conoce.
	Enabled *bool
	// Problem explica por qué el servidor no lo va a cargar, vacío si está bien.
	Problem string
}

// packName es el nombre de un paquete subido. Sin espacios ni comillas: se usa en los comandos del juego.
var packName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,99}\.zip$`)

func datapacks(ctx context.Context, root *os.Root, world string, enabled, disabled []string) ([]Datapack, error) {
	out := []Datapack{}
	dir := path.Join(world, packsDir)
	if info, err := root.Lstat(dir); err == nil && !info.IsDir() {
		return nil, fault.Invalid("path", "la carpeta de paquetes de datos no es una carpeta válida")
	}
	items, err := archive.ReadDir(root, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := item.Name()
		if len(out) >= maxPacks || name == serverPack || (!item.IsDir() && !(item.Mode().IsRegular() && strings.HasSuffix(strings.ToLower(name), packZip))) {
			continue
		}
		p := Datapack{File: strings.ToValidUTF8(name, "?"), Folder: item.IsDir()}
		if !p.Folder {
			p.Size = item.Size()
		}
		cp, err := loadPackMeta(ctx, root, dir, name, item)
		if err != nil {
			return nil, err
		}
		p.Description, p.Format, p.Problem = cp.description, cp.format, cp.problem
		switch id := "file/" + name; {
		case slices.Contains(enabled, id):
			p.Enabled = new(true)
		case slices.Contains(disabled, id):
			p.Enabled = new(false)
		}
		out = append(out, p)
	}
	return out, nil
}

var readPackedMeta = packedMeta

func loadPackMeta(ctx context.Context, root *os.Root, dir, name string, item fs.FileInfo) (cachedPack, error) {
	rel := path.Join(dir, name)
	var key string
	var stamp fileStamp
	cacheable := false
	if item.IsDir() {
		rel = path.Join(rel, packMeta)
		if info, err := root.Lstat(rel); err == nil && info.Mode().IsRegular() {
			key, stamp, cacheable = cacheKey(root, rel), fileStamp{size: info.Size(), modTime: info.ModTime().UnixNano()}, true
		}
	} else {
		key, stamp, cacheable = cacheKey(root, rel), fileStamp{size: item.Size(), modTime: item.ModTime().UnixNano()}, true
	}
	if cacheable {
		if hit, ok := packCache.get(key, stamp); ok {
			return hit, nil
		}
	}
	var meta []byte
	var err error
	if item.IsDir() {
		meta, err = readSmall(root, rel)
	} else {
		meta, err = readPackedMeta(ctx, root, rel)
	}
	if ctx.Err() != nil {
		return cachedPack{}, ctx.Err()
	}
	var cp cachedPack
	if err == nil {
		cp.description, cp.format, err = parseMeta(meta)
	}
	if err != nil {
		cp.problem = "no se reconoce como paquete de datos: falta " + packMeta + " o está dañado"
	}
	if cacheable {
		packCache.put(key, stamp, cp)
	}
	return cp, nil
}

func readSmall(root *os.Root, name string) ([]byte, error) {
	f, _, err := archive.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxMeta+1))
	if err == nil && len(data) > maxMeta {
		return nil, errMeta
	}
	return data, err
}

var (
	errMeta = errors.New("pack.mcmeta no válido")
	errStop = errors.New("ya está")
)

// scan recorre un zip sin escribir nada: Extract solo aporta sus defensas contra índices enormes y
// archivos dañados.
func scan(ctx context.Context, root *os.Root, name string, clean func(string) (string, error), visit func(e archive.Entry, name string, r io.Reader) error) error {
	f, info, err := archive.OpenRegular(root, name)
	if err != nil {
		return err
	}
	defer f.Close()
	if info.Size() > MaxPack {
		return errMeta
	}
	_, err = archive.Extract(ctx, root, ".", archive.Zip, f, info.Size(), archive.Limits{Entries: maxPackFiles, Bytes: maxPackPlain, ZipIndex: maxPackIndex}, clean, nil,
		func(e archive.Entry, name string, r io.Reader) (io.Reader, bool, error) {
			return r, true, visit(e, name, r)
		})
	return err
}

func packedMeta(ctx context.Context, root *os.Root, name string) ([]byte, error) {
	var data []byte
	same := func(name string) (string, error) { return name, nil }
	err := scan(ctx, root, name, same, func(e archive.Entry, name string, r io.Reader) (err error) {
		if name != packMeta || e.Dir {
			return nil
		}
		if data, err = io.ReadAll(io.LimitReader(r, maxMeta+1)); err != nil {
			return err
		}
		return errStop
	})
	if errors.Is(err, errStop) {
		err = nil
	}
	if err == nil && (data == nil || len(data) > maxMeta) {
		err = errMeta
	}
	return data, err
}

// parseMeta lee la ficha de un paquete.
func parseMeta(data []byte) (description string, format int, err error) {
	var meta struct {
		Pack *struct {
			Format      json.RawMessage `json:"pack_format"`
			MinFormat   json.RawMessage `json:"min_format"`
			MaxFormat   json.RawMessage `json:"max_format"`
			Description json.RawMessage `json:"description"`
		} `json:"pack"`
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if json.Unmarshal(data, &meta) != nil || meta.Pack == nil {
		return "", 0, errMeta
	}
	for _, raw := range []json.RawMessage{meta.Pack.Format, meta.Pack.MaxFormat, meta.Pack.MinFormat} {
		if n, ok := formatOf(raw); ok {
			return describeText(meta.Pack.Description), n, nil
		}
	}
	return "", 0, errMeta
}

// formatOf lee un número de formato, que desde 1.21.9 puede venir como [mayor, menor].
func formatOf(raw json.RawMessage) (int, bool) {
	var n float64
	var list []float64
	switch {
	case raw == nil:
		return 0, false
	case json.Unmarshal(raw, &n) == nil:
	case json.Unmarshal(raw, &list) == nil && len(list) > 0:
		n = list[0]
	default:
		return 0, false
	}
	return int(n), n >= 1 && n < 1e6
}

// describeText saca el texto de una descripción, que puede ser un componente de texto de Minecraft.
func describeText(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	var b strings.Builder
	flatten(&b, v, 0)
	clean := strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, colors.ReplaceAllString(b.String(), ""))
	runes := []rune(strings.Join(strings.Fields(clean), " "))
	return string(runes[:min(len(runes), maxPackText)])
}

var colors = regexp.MustCompile(`§.`)

func flatten(b *strings.Builder, v any, depth int) {
	if depth > maxTextNested || b.Len() > 4*maxPackText {
		return
	}
	switch x := v.(type) {
	case string:
		b.WriteString(x)
	case []any:
		for _, item := range x {
			flatten(b, item, depth+1)
		}
	case map[string]any:
		for _, key := range []string{"text", "fallback", "extra"} {
			flatten(b, x[key], depth+1)
		}
	}
}

// PackName comprueba el nombre con el que se guardaría un paquete subido.
func PackName(file string) (string, error) {
	name := path.Base(strings.ReplaceAll(file, `\`, "/"))
	name = strings.ReplaceAll(name, " ", "_")
	if clean, err := safepath.Clean(name); err != nil || clean != name || !packName.MatchString(name) {
		return "", fault.Invalid("file", "sube un .zip cuyo nombre solo tenga letras sin tildes, números, puntos o guiones")
	}
	return name, nil
}

// AddPack pone el paquete recibido en un mundo. Vale también con el servidor encendido: lo carga al
// reiniciar o con /reload. replace permite cambiar uno con el mismo nombre.
func (u *Upload) AddPack(ctx context.Context, w World, name string, replace bool) (Datapack, error) {
	meta, err := u.checkPack(ctx)
	if err != nil {
		return Datapack{}, err
	}
	p := Datapack{File: name, Size: u.size}
	if p.Description, p.Format, err = parseMeta(meta); err != nil {
		return Datapack{}, fault.Invalid("file", "su pack.mcmeta está dañado o no dice para qué formato es")
	}
	if !w.Exists && !w.Active {
		return Datapack{}, errNoWorld
	}
	if w.Exists && !isDir(u.root, w.Name) {
		return Datapack{}, errNoWorld
	}
	dir := path.Join(w.Name, packsDir)
	if err := u.root.MkdirAll(dir, dirPerm); err != nil {
		return Datapack{}, files.Explain(err)
	}
	target := path.Join(dir, name)
	switch info, err := u.root.Lstat(target); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return Datapack{}, files.Explain(err)
	case !info.Mode().IsRegular():
		return Datapack{}, fault.Conflict("ya hay una carpeta con ese nombre")
	case !replace:
		return Datapack{}, &fault.Error{Kind: fault.KindConflict, Field: "replace", Message: "ese mundo ya tiene «" + name + "»; confirma que quieres cambiarlo"}
	}
	packCache.delete(cacheKey(u.root, target))
	return p, files.Explain(u.root.Rename(u.file(), target))
}

// checkPack recorre el paquete entero sin escribirlo y devuelve su ficha.
func (u *Upload) checkPack(ctx context.Context) ([]byte, error) {
	var meta []byte
	var total int64
	nested, data, assets := false, false, false
	err := scan(ctx, u.root, u.file(), safepath.Clean, func(e archive.Entry, name string, r io.Reader) error {
		first, _, _ := strings.Cut(name, "/")
		data, assets = data || first == "data", assets || first == "assets"
		if e.Dir {
			return nil
		}
		if name == packMeta {
			var err error
			if meta, err = io.ReadAll(io.LimitReader(r, maxMeta+1)); err != nil {
				return err
			}
			if len(meta) > maxMeta {
				return fault.Invalid("file", "su pack.mcmeta es demasiado grande")
			}
			return nil
		}
		nested = nested || path.Base(name) == packMeta
		// El tamaño que declara el archivo no es de fiar: se cuenta lo que sale de verdad.
		n, err := io.Copy(io.Discard, io.LimitReader(r, maxPackPlain-total+1))
		if total += n; total > maxPackPlain {
			return fault.TooLarge("el paquete ocupa más de %d MB descomprimido", maxPackPlain>>20)
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fault.Invalid("file", "no llegó ningún archivo")
	}
	if err != nil {
		return nil, asFile(files.Explain(err))
	}
	switch {
	case meta == nil && nested:
		return nil, fault.Invalid("file", "su pack.mcmeta está dentro de una carpeta: comprime el contenido, no la carpeta que lo contiene")
	case meta == nil:
		return nil, fault.Invalid("file", "no es un paquete de datos: falta pack.mcmeta")
	case assets && !data:
		return nil, fault.Invalid("file", "es un paquete de recursos (texturas y sonidos), no de datos; se configura en los ajustes del servidor")
	}
	return meta, nil
}

// RemovePack manda un paquete de un mundo a la papelera de la instancia, de donde se puede recuperar.
func RemovePack(root *os.Root, w World, file, user string) error {
	i := slices.IndexFunc(w.Datapacks, func(p Datapack) bool { return p.File == file })
	if i < 0 {
		return fault.NotFound("ese mundo no tiene ese paquete de datos")
	}
	name := path.Join(w.Name, packsDir, file)
	_, err := files.Discard(root, name, name, user)
	packCache.delete(cacheKey(root, name))
	return err
}
