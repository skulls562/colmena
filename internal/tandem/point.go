package tandem

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
)

const (
	pointSchema   = 1
	maxPoint      = 256 << 20 // descomprimido
	maxFiles      = 500_000
	maxExclude    = 1000
	maxLineage    = 2000
	maxPointBytes = 1 << 50 // evita desbordamientos al multiplicar tamaños de un punto ajeno
)

// packInfo es un paquete de archivos ya subido. Content es lo que ocupa descomprimido todo lo que llevaba al crearse.
type packInfo struct {
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Content int64  `json:"content"`
}

// saved es un archivo tal como está en un punto: Item es su sitio dentro del paquete Pack.
type saved struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	MTime  int64  `json:"mtime"` // nanosegundos
	Exec   bool   `json:"exec,omitempty"`
	Pack   string `json:"pack"`
	Item   int    `json:"item"`
}

// point es un punto guardado: dice cómo es el servidor entero y en qué paquete está cada archivo. Se sube el último, así
// que un punto que existe está completo y un paquete sin punto no existe para nadie.
type point struct {
	Schema int `json:"schema"`
	Ref    ref `json:"ref"`
	// Lineage son los puntos en los que el servidor cambió de toma, del más viejo al más nuevo. Con ellos se sabe si
	// este continúa lo que tenía un equipo o si son dos historias distintas.
	Lineage []ref               `json:"lineage"`
	Device  string              `json:"device"`
	SavedAt time.Time           `json:"saved_at"` // reloj del equipo: solo para enseñarlo
	Server  instance.Travel     `json:"server"`
	Exclude []string            `json:"exclude"`
	Skipped []string            `json:"skipped"`
	Dirs    []string            `json:"dirs"`
	Files   map[string]saved    `json:"files"`
	Packs   map[string]packInfo `json:"packs"`
}

// size es lo que ocupan sus archivos.
func (p point) size() (n int64) {
	for _, f := range p.Files {
		if f.Size > maxPointBytes-n {
			return maxPointBytes
		}
		n += f.Size
	}
	return n
}

// packsSize es lo que ocupan sus paquetes comprimidos.
func (p point) packsSize() (n int64) {
	for _, k := range p.Packs {
		if k.Size > maxPointBytes-n {
			return maxPointBytes
		}
		n += k.Size
	}
	return n
}

// follows indica si p continúa la historia de r: quien tenía r no pierde nada al pasar a p.
func follows(p ref, lineage []ref, r ref) bool {
	if r.none() {
		return false
	}
	before := func(x ref) bool { return x.Epoch == r.Epoch && x.Nonce == r.Nonce && (x.N > r.N || x == r) }
	return before(p) || slices.ContainsFunc(lineage, before)
}

// extend da la historia de un punto nuevo de la toma nonce que sigue a prev.
func extend(prev ref, lineage []ref, nonce string) []ref {
	out := slices.Clone(lineage)
	if !prev.none() && prev.Nonce != nonce {
		out = append(out, prev)
	}
	return out[max(0, len(out)-maxLineage):]
}

func (p point) encode() ([]byte, error) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if err := errors.Join(json.NewEncoder(z).Encode(p), z.Close()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var errPoint = fault.WithCode(fault.Conflict("un punto guardado en la nube no se puede leer; no se tocó nada"), "sync.bad_point", nil)

var sumForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

// decodePoint lee un punto y comprueba que cuadre. Las rutas se vuelven a comprobar al montar la copia (backup.Import).
func decodePoint(data []byte, want ref) (point, error) {
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return point{}, errPoint
	}
	text, err := io.ReadAll(io.LimitReader(z, maxPoint+1))
	var p point
	if err != nil || len(text) > maxPoint || json.Unmarshal(text, &p) != nil {
		return point{}, errPoint
	}
	if p.Schema != pointSchema || p.Ref != want || len(p.Files) > maxFiles || len(p.Dirs) > maxFiles ||
		len(p.Skipped) > maxFiles || len(p.Exclude) > maxExclude || p.Server.Template == "" {
		return point{}, errPoint
	}
	var totalFiles, totalPacks int64
	for _, f := range p.Files {
		k, ok := p.Packs[f.Pack]
		if !ok || f.Size < 0 || f.Item < 0 || !sumForm.MatchString(f.SHA256) || f.Size > k.Content || f.Size > maxPointBytes-totalFiles {
			return point{}, errPoint
		}
		totalFiles += f.Size
	}
	for id, k := range p.Packs {
		if !idForm.MatchString(id) || k.Size <= 0 || k.Content < 0 || k.Size > maxPointBytes-totalPacks || k.Content > maxPointBytes || !sumForm.MatchString(k.SHA256) {
			return point{}, errPoint
		}
		totalPacks += k.Size
	}
	return p, nil
}

// table es cómo estaba la carpeta de este equipo la última vez que se supo que todo lo suyo estaba a salvo: en el punto
// Point de la nube o, con Aside, en una copia aparte de este equipo. Comparar la carpeta con ella dice si hay cambios
// que solo están aquí. Los MTime son los de este disco.
type table struct {
	Point   ref                 `json:"point"`
	Lineage []ref               `json:"lineage"`
	Aside   bool                `json:"aside,omitempty"`
	Exclude []string            `json:"exclude"`
	Server  instance.Travel     `json:"server"`
	Dirs    []string            `json:"dirs"`
	Files   map[string]saved    `json:"files"`
	Packs   map[string]packInfo `json:"packs"`
}

const (
	tableFile = "table.json"
	filePerm  = 0o600
	dirPerm   = 0o700
)

// readTable lee la tabla de dir. Si falta o está dañada devuelve una vacía: entonces todo lo local cuenta como cambiado
// y se guarda aparte antes de tocarlo.
func readTable(dir string) table {
	var t table
	data, err := os.ReadFile(filepath.Join(dir, tableFile))
	if err != nil || json.Unmarshal(data, &t) != nil {
		return table{}
	}
	return t
}

// tableOf es la tabla de un punto recién puesto en la carpeta.
func (p point) table() table {
	return table{Point: p.Ref, Lineage: p.Lineage, Exclude: p.Exclude, Server: p.Server, Dirs: p.Dirs, Files: maps.Clone(p.Files), Packs: maps.Clone(p.Packs)}
}

// writeJSON escribe un archivo de una vez: un corte deja el anterior entero.
func writeJSON(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeWhole(name, data)
}

func writeWhole(name string, data []byte) error {
	tmp := name + ".nuevo"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, filePerm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	return os.Rename(tmp, name)
}

func sumFile(name string) (string, int64, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}
