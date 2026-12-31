package api

import (
	"io"
	"net/http"
	"strconv"
	"time"
)

// Un servidor entero en un archivo: descargarlo e importarlo (docs/API.md). El trabajo está en internal/backup.

// transfersPerMinute es cuántas veces por minuto puede una cuenta descargar o importar: cada una lee o escribe
// gigas en disco.
const transfersPerMinute = 6

func (s *Server) limitTransfers(w http.ResponseWriter, r *http.Request) error {
	ok, wait := s.transfers.allow(currentUser(r).Username)
	if ok {
		return nil
	}
	secs := strconv.Itoa(int(wait/time.Second) + 1)
	w.Header().Set("Retry-After", secs)
	return &apiError{Status: http.StatusTooManyRequests, Code: "too_many_requests",
		Message:     "has descargado o importado servidores demasiadas veces; espera " + secs + " s y vuelve a probar",
		MessageCode: "api.transfer_rate_limit", MessageParams: map[string]string{"seconds": secs}}
}

func (s *Server) exportServer(w http.ResponseWriter, r *http.Request) error {
	if r.Method == http.MethodGet {
		if err := s.limitTransfers(w, r); err != nil {
			return err
		}
	}
	id := r.PathValue("id")
	out, err := s.Backups.PrepareExport(id)
	if err != nil {
		return err
	}
	defer out.Close()
	attach(w, out.Name)
	if r.Method != http.MethodGet {
		return nil
	}
	user := currentUser(r).Username
	err = out.Write(r.Context(), &steadyWriter{ResponseWriter: w, rc: http.NewResponseController(w)})
	s.record(r, user, "server.export", id, "", err)
	if err != nil {
		s.Log.Warn("descarga de un servidor cortada", "instance", id, "error", err)
		panic(http.ErrAbortHandler) // ya se envió una parte: que el navegador vea que está incompleta
	}
	return nil
}

func (s *Server) importServer(w http.ResponseWriter, r *http.Request) error {
	// Si no se va a admitir, se descarta el cuerpo para que la respuesta llegue sin cortar la conexión.
	refuse := func(err error) error {
		discardBody(w, r, s.MaxUpload+maxBody)
		return err
	}
	if err := s.limitTransfers(w, r); err != nil {
		return refuse(err)
	}
	if r.ContentLength > s.MaxUpload+maxBody {
		w.Header().Set("Connection", "close")
		return s.uploadTooLarge()
	}
	in, err := s.Backups.ReceiveServer()
	if err != nil {
		return refuse(err)
	}
	defer in.Close()
	if err := s.eachPart(w, r, s.MaxUpload+maxBody, func(_ string, part io.Reader) error { return in.Add(r.Context(), part, s.MaxUpload) }); err != nil {
		return err
	}
	user, query := currentUser(r), r.URL.Query()
	out, err := s.Backups.ImportServer(r.Context(), in, user.ID, query.Get("name"), query.Get("accept") == "true", user.Username)
	s.audited(r, "server.import", out.Instance, "", err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusAccepted, out)
	return nil
}
