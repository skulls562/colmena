package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/disk"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/glob"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/task"
)

// Lo de este archivo es para las copias en la nube. Lo que sale (Export) no lleva claves ni contraseñas
// conocidas; lo que vuelve (Import) se trata como ajeno y se comprueba entero antes de admitirlo.

const (
	// maxRedacted es el archivo de ajustes más grande que se lee para taparle contraseñas.
	maxRedacted    = 1 << 20
	maxCloudItems  = 500_000
	maxCloudGlobs  = 1000
	cloudMaxRatio  = 200
	redactedSuffix = ": se le vaciaron las contraseñas y claves; vuelve a escribirlas"
)

// cloudFreeGrowth es hasta cuánto puede inflarse cualquier archivo; las pruebas lo bajan.
var cloudFreeGrowth int64 = 1 << 30

var secretSuffixes = []string{".key", ".pem", ".pfx", ".p12", ".jks", ".keystore", ".kdbx", ".secret", ".env"}

// secretFile indica que un archivo es, entero, una clave o una contraseña.
func secretFile(name string) bool {
	base := strings.ToLower(path.Base(name))
	for _, suffix := range secretSuffixes {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return strings.HasPrefix(base, ".env.") || base == "id_rsa" || base == "id_ed25519" || base == "playit.toml"
}

const secretWord = `[\w.\-]*(?:password|passwd|secret|token|api[_.\-]?key|webhook)[\w.\-]*`

var (
	secretLine = regexp.MustCompile(`(?i)^([ \t]*(?:-[ \t]+)?["']?` + secretWord + `["']?[ \t]*[:=][ \t]*)(.*?)(\r?)$`)
	secretJSON = regexp.MustCompile(`(?i)("` + secretWord + `"\s*:\s*)"(?:[^"\\\n]|\\.)+"`)
)

// redact vacía las contraseñas y claves de un archivo de ajustes y tapa los valores secretos de la instancia.
func redact(name string, data []byte, secrets []string) ([]byte, bool) {
	ext := strings.ToLower(path.Ext(name))
	var plain, quoted bool
	switch ext {
	case ".properties", ".ini", ".cfg", ".conf":
		plain = true
	case ".yml", ".yaml", ".toml":
		quoted = true
	case ".json", ".json5", ".txt":
	default:
		return data, false
	}
	out := data
	if ext == ".json" || ext == ".json5" {
		out = secretJSON.ReplaceAll(out, []byte(`${1}""`))
	}
	if plain || quoted {
		lines := bytes.Split(out, []byte("\n"))
		for i, line := range lines {
			m := secretLine.FindSubmatch(line)
			if m == nil || !hidden(string(m[2])) {
				continue
			}
			empty := `""`
			if plain {
				empty = ""
			}
			lines[i] = []byte(string(m[1]) + empty + string(m[3]))
		}
		out = bytes.Join(lines, []byte("\n"))
	}
	for _, s := range secrets {
		if len(s) >= 4 {
			out = bytes.ReplaceAll(out, []byte(s), nil)
		}
	}
	return out, !bytes.Equal(out, data)
}

// hidden indica si el valor de una clave con nombre de secreto parece uno de verdad.
func hidden(value string) bool {
	v := strings.TrimSuffix(strings.TrimSpace(value), ",")
	switch {
	case v == "" || v == `""` || v == "''":
		return false
	case strings.ContainsAny(v[:1], "{[#|>&*"):
		return false
	}
	switch strings.ToLower(v) {
	case "true", "false", "null", "~":
		return false
	}
	_, err := strconv.ParseFloat(v, 64)
	return err != nil
}

// check comprueba una copia como Verify y anota el resultado. Devuelve el error de la comprobación.
func (s *Service) check(ctx context.Context, instanceID string, r record, p *task.Progress) error {
	err := s.verify(ctx, r, p)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	v := &Verification{At: now(), OK: err == nil}
	if err != nil {
		v.Error = fault.Text(err)
		switch {
		case errors.Is(err, errDamaged):
			v.ErrorCode = "backup.err.damaged"
		case fault.Is(err, fault.KindNotFound):
			v.ErrorCode = "backup.err.missing_file"
		default:
			if _, ok := fault.As(err); !ok {
				v.ErrorCode = "task.internal"
			}
		}
	}
	// Se relee: pudo cambiar de nombre mientras se comprobaba.
	current, ferr := s.find(ctx, instanceID, r.ID)
	if ferr != nil {
		return errors.Join(err, ferr)
	}
	current.Verified = v
	return errors.Join(err, s.save(ctx, current, false))
}

// Exported es lo que se sube de una copia, además de lo escrito en el archivo.
type Exported struct {
	Backup Backup
	// Name es la ruta con la que se guarda: «<servidor>/<nombre>.tar.zst».
	Name string
	// Server es con qué volver a crear el servidor.
	Server instance.Portable
}

// Export escribe en out la copia para la nube: la comprueba entera antes de escribir nada, deja fuera los
// archivos que son claves, vacía las contraseñas de los ajustes y añade lo necesario para volver a crear el
// servidor. El resultado siempre es tar.zst.
func (s *Service) Export(ctx context.Context, instanceID, id string, out io.Writer, p *task.Progress) (Exported, error) {
	r, err := s.ready(ctx, instanceID, id)
	if err != nil {
		return Exported{}, err
	}
	inst, err := s.Manager.Get(instanceID)
	if err != nil {
		return Exported{}, err
	}
	defer s.Hold(id)()
	if err := s.check(ctx, instanceID, r, p); err != nil {
		return Exported{}, err
	}
	server, secrets := inst.Portable()
	obj, err := s.openChecked(ctx, r, p)
	if err != nil {
		return Exported{}, err
	}
	defer obj.Close()
	p.StepCoded("Preparando lo que se sube", "backup.step.cloud_pack", nil, r.Size)
	if err := s.repack(ctx, r, obj, out, secrets, p); err != nil {
		return Exported{}, err
	}
	name := strings.TrimSuffix(r.Key, "."+string(r.Format)) + "." + string(archive.TarZst)
	return Exported{r.Backup, name, server}, nil
}

func (s *Service) repack(ctx context.Context, r record, obj Object, out io.Writer, secrets []string, p *task.Progress) error {
	w, err := archive.NewWriter(archive.TarZst, out)
	if err != nil {
		return err
	}
	var source *Manifest
	files, skipped, redacted := []ManifestFile{}, []string{}, []string{}
	err = archive.Read(ctx, r.Format, obj, r.Size, p.Add, func(e archive.Entry, body io.Reader) error {
		name, err := ownName(e.Name)
		switch {
		case err != nil || e.Special:
			return errDamaged
		case name == manifestName:
			source = &Manifest{}
			return json.NewDecoder(io.LimitReader(body, maxManifest)).Decode(source)
		case e.Dir:
			return w.Dir(name, e.ModTime)
		case secretFile(name):
			skipped = append(skipped, name)
			return nil
		}
		size := e.Size
		if size <= maxRedacted {
			data, err := io.ReadAll(io.LimitReader(body, maxRedacted+1))
			if err != nil {
				return err
			}
			clean, changed := redact(name, data, secrets)
			if changed {
				redacted = append(redacted, name)
			}
			body, size = bytes.NewReader(clean), int64(len(clean))
		}
		h := sha256.New()
		if err := w.File(name, size, e.Exec, e.ModTime, io.TeeReader(body, h)); err != nil {
			return err
		}
		files = append(files, ManifestFile{name, size, hex.EncodeToString(h.Sum(nil))})
		return nil
	})
	if err != nil {
		return err
	}
	if source == nil {
		return errDamaged
	}
	m := *source
	m.Files, m.Redacted = files, redacted
	m.Skipped = append(append([]string{}, source.Skipped...), skipped...)
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := w.File(manifestName, int64(len(data)), false, m.CreatedAt, bytes.NewReader(data)); err != nil {
		return err
	}
	return w.Close()
}

var errHostile = fault.WithCode(fault.Conflict("el archivo de la nube no es una copia válida de Colmena"), "cloud.invalid_archive", nil)

// Inspect comprueba entera una copia bajada de la nube, sin extraerla, y devuelve su manifiesto y lo que
// ocupa su contenido. No se fía de nada de lo que dice: rutas, enlaces, tamaños y huellas.
func (s *Service) Inspect(ctx context.Context, file string, p *task.Progress) (Manifest, int64, error) {
	f, err := os.Open(file)
	if err != nil {
		return Manifest{}, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Manifest{}, 0, err
	}
	free, err := disk.Free(s.Dir)
	if err != nil {
		return Manifest{}, 0, err
	}
	limit := min(max(cloudFreeGrowth, info.Size()*cloudMaxRatio), max(free-files.MinFree, 0))
	i := newInspector()
	seen := map[string]bool{}
	var total int64
	err = archive.Read(ctx, archive.TarZst, f, info.Size(), p.Add, func(e archive.Entry, body io.Reader) error {
		name, err := ownName(e.Name)
		if err != nil || e.Special || seen[name] || len(seen) >= maxCloudItems {
			return errHostile
		}
		seen[name] = true
		if name == manifestName {
			if e.Dir {
				return errHostile
			}
			counted := &counter{w: io.Discard}
			_, _, err := i.visit(e, name, io.TeeReader(io.LimitReader(body, max(limit-total, 0)+1), counted))
			if total+counted.n > limit {
				return fault.TooLarge("el contenido descomprimido es demasiado grande")
			}
			return err
		}
		body, mine, err := i.visit(e, name, body)
		if mine || err != nil || e.Dir {
			return err
		}
		n, err := io.Copy(io.Discard, io.LimitReader(body, limit-total+1))
		if total += n; total > limit {
			return fault.TooLarge("el contenido descomprimido es demasiado grande")
		}
		return err
	})
	if err != nil {
		return Manifest{}, 0, hostile(ctx, err)
	}
	m, err := i.check()
	if err != nil {
		return Manifest{}, 0, errHostile
	}
	if len(m.Exclude) > maxCloudGlobs || len(m.Redacted) > len(m.Files) {
		return Manifest{}, 0, errHostile
	}
	for _, name := range m.Redacted {
		if _, ok := i.seen[name]; !ok {
			return Manifest{}, 0, errHostile
		}
	}
	if _, err := glob.Parse(m.Exclude); err != nil {
		return Manifest{}, 0, errHostile
	}
	return m, total, nil
}

// hostile traduce un fallo al leer un archivo ajeno, sin tapar una cancelación ni el tamaño.
func hostile(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case fault.Is(err, fault.KindTooLarge):
		return err
	}
	return errHostile
}

// Import admite como copia local de la instancia un archivo bajado de la nube, después de comprobarlo.
func (s *Service) Import(ctx context.Context, instanceID, file, name, user string, p *task.Progress) (Backup, error) {
	return s.admit(ctx, instanceID, file, name, user, ReasonCloud, p)
}

func (s *Service) admit(ctx context.Context, instanceID, file, name, user string, reason Reason, p *task.Progress) (Backup, error) {
	inst, err := s.Manager.Get(instanceID)
	if err != nil {
		return Backup{}, err
	}
	set, err := s.Settings(ctx, instanceID)
	if err != nil {
		return Backup{}, err
	}
	p.StepCoded("Comprobando cada archivo", "backup.step.check_files", nil, 0)
	m, content, err := s.Inspect(ctx, file, p)
	if err != nil {
		return Backup{}, err
	}
	if name, err = cleanName(name); err != nil {
		return Backup{}, err
	}
	r := s.newRecord(inst, set, name, false, reason, user)
	r.Key = strings.TrimSuffix(r.Key, "."+string(r.Format)) + "." + string(archive.TarZst)
	r.Format = archive.TarZst
	in, err := os.Open(file)
	if err != nil {
		return Backup{}, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return Backup{}, err
	}
	dest, err := s.open(r.Dir)
	if err != nil {
		return Backup{}, err
	}
	defer dest.Close()
	free, err := dest.Free(ctx)
	if err != nil {
		return Backup{}, err
	}
	if free-int64(set.MinFreeMB)<<20 < info.Size() {
		return Backup{}, fault.NoSpace("no hay espacio en el disco de copias")
	}
	out, err := dest.Create(ctx, r.Key)
	if err != nil {
		return Backup{}, files.Explain(err)
	}
	defer out.Abort()
	h := sha256.New()
	counted := &counter{w: io.MultiWriter(out, h)}
	if _, err := io.Copy(counted, in); err != nil {
		return Backup{}, files.Explain(err)
	}
	if err := out.Commit(); err != nil {
		return Backup{}, files.Explain(err)
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	r.Status, r.Size, r.SHA256, r.FinishedAt = StatusReady, counted.n, hex.EncodeToString(h.Sum(nil)), &at
	r.Files, r.ContentSize, r.Verified = len(m.Files), content, &Verification{At: at, OK: true}
	for _, path := range m.Redacted[:min(len(m.Redacted), maxWarnings)] {
		r.Warnings = append(r.Warnings, shownPath(path)+redactedSuffix)
		r.WarningCodes = append(r.WarningCodes, CodedText{Code: "backup.warn.redacted", Params: map[string]string{"path": shownPath(path)}})
	}
	if err := s.save(ctx, r, true); err != nil {
		return Backup{}, errors.Join(err, dest.Delete(context.WithoutCancel(ctx), r.Key))
	}
	s.prune(ctx, instanceID, set.Keep, r.ID)
	return r.Backup, nil
}
