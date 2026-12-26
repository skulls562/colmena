package assistant

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// answer es lo que se acepta de un modelo en el chat.
type answer struct {
	reply       string
	proposals   []suggestion
	notices     []string
	noticeCodes []CodedText
}

func (a *answer) addNotice(text, code string) {
	if slices.Contains(a.notices, text) {
		return
	}
	a.notices = append(a.notices, text)
	a.noticeCodes = append(a.noticeCodes, CodedText{Code: code})
}

// suggestion es una propuesta tal como la escribe el modelo, sin comprobar.
type suggestion struct {
	Type   string `json:"type"`
	Target string `json:"target"`
	Value  string `json:"value"`
	Params params `json:"params"`
	Reason string `json:"reason"`
}

// scalar es un texto o un número; cualquier otra cosa no vale.
type scalar string

func (s *scalar) UnmarshalJSON(raw []byte) error {
	var text string
	if json.Unmarshal(raw, &text) == nil && raw[0] == '"' {
		*s = scalar(text)
		return nil
	}
	if wholeNumber.Match(raw) {
		*s = scalar(raw)
		return nil
	}
	return errors.New("se esperaba un texto o un número entero")
}

var wholeNumber = regexp.MustCompile(`^-?[0-9]{1,9}$`)

// params son los datos de una acción: una lista de nombre y valor o, como escriben algunos modelos, un
// objeto.
type params map[string]string

func (p *params) UnmarshalJSON(raw []byte) error {
	out := params{}
	var pairs []struct {
		Name  string `json:"name"`
		Value scalar `json:"value"`
	}
	if err := strict(raw, &pairs); err == nil {
		for _, x := range pairs {
			if _, twice := out[x.Name]; twice {
				return errors.New("un dato repetido")
			}
			out[x.Name] = string(x.Value)
		}
		*p = out
		return nil
	}
	var object map[string]scalar
	if err := json.Unmarshal(raw, &object); err != nil {
		return err
	}
	for k, v := range object {
		out[k] = string(v)
	}
	*p = out
	return nil
}

// strict lee un JSON sin campos de más ni nada detrás.
func strict(raw []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("hay algo más después")
	}
	return nil
}

const (
	noticeFormat   = "El modelo no contestó con el formato acordado: se enseña su texto, sin propuestas."
	noticeCut      = "La respuesta se cortó porque llegó al límite de tokens."
	noticeLinks    = "Se quitaron enlaces a sitios que Colmena no conoce."
	noticeProposal = "Se descartó una propuesta del modelo que no tenía una forma válida."
)

var thoughts = regexp.MustCompile(`(?s)<think(?:ing)?>.*?</think(?:ing)?>`)

// extract busca el objeto JSON de una respuesta: algunos modelos lo rodean de texto o de marcas.
func extract(reply string) (map[string]json.RawMessage, bool) {
	reply = thoughts.ReplaceAllString(reply, "")
	for from, tries := 0, 0; ; tries++ {
		i := strings.IndexByte(reply[from:], '{')
		if i < 0 {
			return nil, false
		}
		from += i
		var object map[string]json.RawMessage
		if err := json.NewDecoder(strings.NewReader(reply[from:])).Decode(&object); err == nil {
			return object, true
		}
		from++
		if from > 2000 || tries >= 20 { // no se va a recorrer entera una respuesta sin sentido
			return nil, false
		}
	}
}

// readAnswer interpreta la respuesta del chat. Nunca falla: lo que no se entiende no se usa y se avisa.
func readAnswer(r Reply) answer {
	out := answer{notices: []string{}}
	if r.Cut {
		out.addNotice(noticeCut, "notice.cut")
	}
	object, ok := extract(r.Text)
	if raw, there := object["reply"]; !ok || !there || json.Unmarshal(raw, &out.reply) != nil {
		out.reply = plainReply(r.Text)
		out.addNotice(noticeFormat, "notice.format")
		return out
	}
	var list []json.RawMessage
	if raw, there := object["proposals"]; there && json.Unmarshal(raw, &list) != nil {
		out.addNotice(noticeProposal, "notice.proposal")
	}
	for _, raw := range list[:min(len(list), 4*maxProposals)] { // el resto no se iba a enseñar
		var x suggestion
		if strict(raw, &x) != nil {
			out.addNotice(noticeProposal, "notice.proposal")
			continue
		}
		out.proposals = append(out.proposals, x)
	}
	return out
}

var cutReply = regexp.MustCompile(`"reply"\s*:\s*"((?:[^"\\]|\\.)*)`)

// plainReply saca el texto de una respuesta que no es un JSON entero.
func plainReply(raw string) string {
	raw = thoughts.ReplaceAllString(raw, "")
	if m := cutReply.FindStringSubmatch(raw); m != nil { // se cortó a mitad
		var s string
		if json.Unmarshal([]byte(`"`+m[1]+`"`), &s) == nil {
			return s
		}
	}
	return raw
}

// planAnswer es lo que se acepta de un modelo al armar un servidor.
type planAnswer struct {
	Reply      string
	Software   string
	MCVersion  string
	Players    int
	Difficulty string
	Gamemode   string
	Add        []want
	Drop       []string
	Modpack    string
	Questions  []string
}

type want struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// readPlan interpreta la respuesta de la guía. Cada campo se lee por separado: uno malo no estropea los
// demás.
func readPlan(r Reply) (planAnswer, bool) {
	var out planAnswer
	object, ok := extract(r.Text)
	if !ok {
		return planAnswer{Reply: plainReply(r.Text)}, false
	}
	read := func(name string, into any) {
		if raw, there := object[name]; there {
			_ = json.Unmarshal(raw, into) // lo que no se entienda se queda vacío
		}
	}
	read("reply", &out.Reply)
	read("software", &out.Software)
	read("mc_version", &out.MCVersion)
	read("players", &out.Players)
	read("difficulty", &out.Difficulty)
	read("gamemode", &out.Gamemode)
	read("add", &out.Add)
	read("drop", &out.Drop)
	read("modpack", &out.Modpack)
	read("questions", &out.Questions)
	return out, true
}
