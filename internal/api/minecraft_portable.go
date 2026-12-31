package api

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/skulls562/colmena/internal/mc/content"
	"github.com/skulls562/colmena/internal/mc/modpack"
	"github.com/skulls562/colmena/internal/mc/sets"
)

// Pasar un perfil como archivo: exportar uno propio y ver qué traería importar el de otro. Crearlo es el POST de siempre.

const (
	importColmena = "colmena"
	importMrpack  = "mrpack"
)

// badFileName son los caracteres que un nombre de archivo no admite en algún sistema.
const badFileName = `/\:*?"<>|`

func (s *Server) exportSet(w http.ResponseWriter, r *http.Request) error {
	x, err := s.Sets.Get(r.Context(), currentUser(r).ID, r.PathValue("set"))
	if err != nil {
		return err
	}
	name := strings.Map(func(c rune) rune {
		if strings.ContainsRune(badFileName, c) {
			return '-'
		}
		return c
	}, x.Name)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".colmena.json"}))
	s.writeJSON(w, http.StatusOK, sets.Export(x))
	return nil
}

type importView struct {
	Format    string         `json:"format"`
	Name      string         `json:"name"`
	Software  string         `json:"software"`
	MCVersion string         `json:"mc_version"`
	Items     []setItemView  `json:"items"`
	LeftOut   []content.Left `json:"left_out"`
}

// importSet lee un archivo ajeno (el de Colmena o un .mrpack) y dice qué perfil saldría. No guarda nada.
func (s *Server) importSet(w http.ResponseWriter, r *http.Request) error {
	if err := s.limitSources(w, r); err != nil {
		return err
	}
	var file sets.Set
	var pack modpack.Profile
	format, count := importColmena, 0
	err := s.eachPart(w, r, min(s.MaxUpload, modpack.MaxProfile+maxBody), func(_ string, part io.Reader) (err error) {
		if count++; count > 1 {
			return badRequest("file", "envía un solo archivo")
		}
		br := bufio.NewReader(part)
		if head, _ := br.Peek(2); bytes.Equal(head, []byte("PK")) { // un .mrpack es un zip
			format = importMrpack
			pack, err = s.Library.Modpacks.Profile(r.Context(), br)
			return err
		}
		data, err := io.ReadAll(io.LimitReader(br, sets.MaxFile+1))
		if err != nil {
			return err
		}
		file, err = sets.Parse(data)
		return err
	})
	if err != nil {
		return contentError(err)
	}
	ctx, cancel := context.WithTimeout(r.Context(), sourceTimeout)
	defer cancel()
	var p sets.Preview
	if format == importMrpack {
		p, err = s.Sets.FromPack(ctx, pack.Name, pack.Software, pack.MCVersion, pack.Mods)
	} else {
		p, err = s.Sets.Preview(ctx, file)
	}
	if err != nil {
		return contentError(err)
	}
	s.warmIcons(ctx, p.Set.Items)
	s.writeJSON(w, http.StatusOK, importView{format, p.Set.Name, p.Set.Software, p.Set.MCVersion, s.viewSetItems(p.Set.Items), p.Left})
	return nil
}
