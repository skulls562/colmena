package server

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"

	"go.yaml.in/yaml/v3"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/versions"
)

// Con la opción proxy-protocol, Paper exige una cabecera PROXY en cada conexión y cree lo que dice: la
// dirección del jugador. Por eso solo se enciende si el servidor escucha únicamente en este equipo.
const (
	proxyKey     = "proxy-protocol"
	paperGlobal  = "config/paper-global.yml"
	paperSection = "proxies"
	// legacyPaper es el archivo de antes de 1.19. Si sigue ahí, Paper lo convierte al arrancar y pisa el nuevo.
	legacyPaper   = "paper.yml"
	legacySection = "settings"
	realIPSince   = "1.19"

	configPerm = 0o750
)

// TakesRealIP indica si el servidor instalado sabe recibir la dirección real de los jugadores.
func (i Installed) TakesRealIP() bool {
	switch i.Software {
	case versions.Paper, versions.Purpur, versions.Folia:
		return versions.Compare(i.MCVersion, realIPSince) >= 0
	}
	return false
}

// syncRealIP enciende la opción de Paper o, si la encendió Colmena, la apaga: con ella puesta y sin la
// portería delante no podría entrar nadie. Lo anota en LockFile antes de encenderla, para que un corte a
// medias no la deje puesta sin que se sepa; al apagarla, lo anota quien llama.
func syncRealIP(root *os.Root, now Installed, on bool) (Installed, error) {
	if !on && !now.RealIP {
		return now, nil
	}
	pending := map[string][]byte{}
	for _, f := range []struct {
		name, section string
		create        bool
	}{{paperGlobal, paperSection, on}, {legacyPaper, legacySection, false}} {
		data, err := readFile(root, f.name)
		if errors.Is(err, fs.ErrNotExist) {
			if !f.create {
				continue
			}
		} else if err != nil {
			return now, fmt.Errorf("leer %s: %w", f.name, err)
		}
		next, changed, err := setYAML(data, f.section, proxyKey, on)
		if err != nil {
			return now, fault.Conflict("no se pudo cambiar %s para la IP real de los jugadores (%v); arréglalo, o bórralo y Paper crea otro", f.name, err)
		}
		if changed {
			pending[f.name] = next
		}
	}
	if on && len(pending) > 0 && !now.RealIP {
		now.RealIP = true
		if err := writeLock(root, now); err != nil {
			return now, err
		}
	}
	for name, data := range pending {
		if err := root.MkdirAll(path.Dir(name), configPerm); err != nil {
			return now, err
		}
		if err := replace(root, name, data); err != nil {
			return now, fmt.Errorf("escribir %s: %w", name, err)
		}
	}
	now.RealIP = now.RealIP && on
	return now, nil
}

// expectsProxy indica si Paper tiene la opción encendida. Si el archivo no se entiende, ya lo dirá Paper.
func expectsProxy(root *os.Root) bool {
	data, err := readFile(root, paperGlobal)
	if err != nil {
		return false
	}
	_, off, err := setYAML(data, paperSection, proxyKey, false)
	return err == nil && off
}

var errYAML = errors.New("no tiene la forma esperada")

// setYAML pone section.key a value y conserva el resto, comentarios incluidos.
func setYAML(data []byte, section, key string, value bool) (out []byte, changed bool, err error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false, err
	}
	if doc.Kind == 0 { // vacío o solo con comentarios
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	inside, err := child(doc.Content[0], section)
	if err != nil {
		return nil, false, err
	}
	if inside.Tag == "!!null" {
		*inside = yaml.Node{Kind: yaml.MappingNode}
	}
	option, err := child(inside, key)
	if err != nil {
		return nil, false, err
	}
	var now bool // si falta, vale false
	if option.Decode(&now) == nil && now == value {
		return data, false, nil
	}
	*option = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: fmt.Sprint(value), HeadComment: option.HeadComment, LineComment: option.LineComment, FootComment: option.FootComment}
	var b bytes.Buffer
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	if err := errors.Join(e.Encode(&doc), e.Close()); err != nil {
		return nil, false, err
	}
	return b.Bytes(), true, nil
}

// child busca una clave y, si falta, la añade sin valor.
func child(in *yaml.Node, key string) (*yaml.Node, error) {
	if in.Kind != yaml.MappingNode {
		return nil, errYAML
	}
	for i := 0; i+1 < len(in.Content); i += 2 {
		if in.Content[i].Value == key {
			return in.Content[i+1], nil
		}
	}
	added := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}
	in.Content = append(in.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, added)
	return added, nil
}
