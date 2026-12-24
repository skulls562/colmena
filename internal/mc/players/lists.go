package players

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/mc/props"
)

const (
	maxReason = 100
	banLayout = "2006-01-02 15:04:05 -0700"
)

// Los topes son variables para poder probarlos sin escribir archivos enormes.
var (
	// maxListFile es lo más que se lee de uno de estos archivos; el juego los escribe, pero los
	// plugins y quien edita la carpeta también.
	maxListFile = 4 << 20
	// maxEntries acota lo que se devuelve de cada lista.
	maxEntries = 5000
)

// Op es un operador del servidor.
type Op struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
}

// Ban es un jugador vetado. At queda vacío si el archivo no trae una fecha que se entienda.
type Ban struct {
	Name   string     `json:"name"`
	Reason string     `json:"reason"`
	Source string     `json:"source,omitempty"`
	At     *time.Time `json:"at"`
}

// Lists es lo que dicen los archivos de la instancia.
type Lists struct {
	Ops       []Op     `json:"ops"`
	Banned    []Ban    `json:"banned"`
	Whitelist []string `json:"whitelist"`
	// Known son los nombres que el servidor recuerda de otras veces (usercache.json).
	Known            []string `json:"known"`
	WhitelistEnabled bool     `json:"whitelist_enabled"`
	// OfflineMode es true si online-mode=false: los nombres se pueden falsificar.
	OfflineMode bool `json:"offline_mode"`
	// Problems dice qué archivos no se pudieron leer (existen pero están rotos).
	Problems []string `json:"problems"`
}

// ReadLists lee los archivos de gente de la carpeta de una instancia. Un archivo que falta es
// una lista vacía; uno que no se entiende se anota en Problems y se ignora.
func ReadLists(root *os.Root) Lists {
	l := Lists{Ops: []Op{}, Banned: []Ban{}, Whitelist: []string{}, Known: []string{}, Problems: []string{}}
	for _, f := range []struct {
		name string
		fill func(items []json.RawMessage)
	}{
		{"ops.json", l.fillOps}, {"banned-players.json", l.fillBans},
		{"whitelist.json", l.fillWhitelist}, {"usercache.json", l.fillKnown},
	} {
		items, err := readArray(root, f.name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			l.Problems = append(l.Problems, f.name)
		default:
			f.fill(items)
		}
	}
	data, err := readLimited(root, props.FileName)
	if err == nil {
		file := props.Parse(data)
		l.WhitelistEnabled = isTrue(file, "white-list")
		if v, ok := file.Get("online-mode"); ok {
			l.OfflineMode = strings.EqualFold(strings.TrimSpace(v), "false")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		l.Problems = append(l.Problems, props.FileName)
	}
	return l
}

func isTrue(f props.File, key string) bool {
	v, _ := f.Get(key)
	return strings.EqualFold(strings.TrimSpace(v), "true")
}

func readLimited(root *os.Root, name string) ([]byte, error) {
	f, _, err := archive.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(maxListFile)+1))
	if err == nil && len(data) > maxListFile {
		err = errors.New("demasiado grande")
	}
	return data, err
}

// readArray lee los primeros elementos de un arreglo JSON sin reservar sitio para todos: un archivo de
// 4 MB lleno de ceros tendría millones.
func readArray(root *os.Root, name string) ([]json.RawMessage, error) {
	data, err := readLimited(root, name)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, errors.New("no es un arreglo")
	}
	items := []json.RawMessage{}
	for dec.More() && len(items) < maxEntries {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		items = append(items, raw)
	}
	return items, nil
}

// names devuelve el campo name de cada elemento que tenga uno válido, sin repetir.
func names(items []json.RawMessage) []string {
	out := []string{}
	for _, raw := range items {
		var e struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &e) == nil && ValidName(e.Name) && !slices.Contains(out, e.Name) {
			out = append(out, e.Name)
		}
	}
	return out
}

func (l *Lists) fillWhitelist(items []json.RawMessage) { l.Whitelist = names(items) }
func (l *Lists) fillKnown(items []json.RawMessage)     { l.Known = names(items) }

func (l *Lists) fillOps(items []json.RawMessage) {
	for _, raw := range items {
		var e struct {
			Name  string `json:"name"`
			Level int    `json:"level"`
		}
		if json.Unmarshal(raw, &e) == nil && ValidName(e.Name) {
			l.Ops = append(l.Ops, Op{e.Name, max(0, min(e.Level, 4))})
		}
	}
}

func (l *Lists) fillBans(items []json.RawMessage) {
	for _, raw := range items {
		var e struct {
			Name    string `json:"name"`
			Created string `json:"created"`
			Source  string `json:"source"`
			Reason  string `json:"reason"`
		}
		if json.Unmarshal(raw, &e) != nil || !ValidName(e.Name) {
			continue
		}
		b := Ban{Name: e.Name, Reason: Sanitize(e.Reason, maxReason), Source: Sanitize(e.Source, 40)}
		if at, err := time.Parse(banLayout, e.Created); err == nil {
			at = at.UTC()
			b.At = &at
		}
		l.Banned = append(l.Banned, b)
	}
}
