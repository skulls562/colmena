package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/doctor"
	"github.com/skulls562/colmena/internal/mc/props"
	"github.com/skulls562/colmena/internal/mc/updates"
	"github.com/skulls562/colmena/internal/netguard"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

const (
	defaultMaxUpload = 8 << 30
	// Un texto de MaxText puede crecer al escribirse como JSON.
	maxContentBody = 2*files.MaxText + maxBody
	maxUploadParts = 1000
	fetchTimeout   = 30 * time.Minute
	// Una transferencia larga sigue mientras avance; si se para este tiempo, se corta.
	stallTimeout = time.Minute
	renewEvery   = 5 * time.Second
	maxDetail    = 300
)

// use abre la carpeta de la instancia para una operación corta. write la marca en uso.
func (s *Server) use(r *http.Request, write bool, do func(*instance.Instance, *files.Folder) error) error {
	inst, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	if write {
		release, err := inst.Use()
		if err != nil {
			return err
		}
		defer release()
	}
	folder, err := files.Open(inst.Dir())
	if err != nil {
		return err
	}
	defer folder.Close()
	return do(inst, folder)
}

// change hace una operación corta que modifica archivos y la deja en la auditoría.
func (s *Server) change(w http.ResponseWriter, r *http.Request, action, detail string, status int, do func(*files.Folder) (any, error)) error {
	var out any
	var id string
	err := s.use(r, true, func(inst *instance.Instance, f *files.Folder) (err error) {
		id = inst.ID()
		out, err = do(f)
		return err
	})
	if id != "" {
		s.record(r, currentUser(r).Username, action, id, shorten(detail), err)
	}
	if err != nil {
		return err
	}
	if out == nil {
		w.WriteHeader(status)
		return nil
	}
	s.writeJSON(w, status, out)
	return nil
}

func shorten(s string) string {
	if len(s) <= maxDetail {
		return s
	}
	return strings.ToValidUTF8(s[:maxDetail], "") + "…"
}

func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) error {
	return s.use(r, false, func(_ *instance.Instance, f *files.Folder) error {
		list, err := f.List(r.URL.Query().Get("path"))
		if err != nil {
			return err
		}
		s.writeJSON(w, http.StatusOK, list)
		return nil
	})
}

var errSecretFiles = fault.Forbidden("los archivos de esta instancia pueden tener claves; solo quien puede usarla, y no solo mirarla, los abre así")

func (s *Server) readFile(w http.ResponseWriter, r *http.Request) error {
	return s.use(r, false, func(inst *instance.Instance, f *files.Folder) error {
		// Los plugins guardan claves (bots, bases de datos, secretos de proxy) en archivos que Colmena
		// no conoce: tapar las de la plantilla no basta, igual que en la descarga.
		if !uses(r) && inst.HasSecrets() {
			return errSecretFiles
		}
		text, err := f.ReadText(r.URL.Query().Get("path"))
		if err != nil {
			return err
		}
		out := struct {
			files.Text
			Redacted bool `json:"redacted"`
		}{Text: text}
		if !uses(r) {
			// Una instancia con claves ya se negó arriba; esto es la red de seguridad. La huella
			// también se quita: con ella se podría adivinar una clave corta.
			out.Content = doctor.HideAddresses(inst.Redact(text.Content)) // las IP de los jugadores tampoco
			if strings.Contains(strings.ToLower(text.Path), ".properties") || f.Same(text.Path, props.FileName) {
				out.Content = props.HideSecrets(out.Content)
			}
			if out.Content != text.Content {
				out.Redacted, out.SHA256 = true, ""
			}
		}
		s.writeJSON(w, http.StatusOK, out)
		return nil
	})
}

func (s *Server) writeFile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
		SHA256  string  `json:"sha256"`
	}
	if err := readJSONLimit(w, r, &in, maxContentBody); err != nil {
		return err
	}
	if in.Content == nil {
		return badRequest("content", "es obligatorio")
	}
	return s.change(w, r, "file.write", in.Path, http.StatusOK, func(f *files.Folder) (any, error) {
		return f.WriteText(r.Context(), in.Path, *in.Content, in.SHA256)
	})
}

func (s *Server) makeDir(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path string `json:"path"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.change(w, r, "file.mkdir", in.Path, http.StatusCreated, func(f *files.Folder) (any, error) { return f.Mkdir(in.Path) })
}

func (s *Server) moveFile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.change(w, r, "file.move", in.From+" → "+in.To, http.StatusOK, func(f *files.Folder) (any, error) {
		return f.Move(in.From, in.To, in.Overwrite)
	})
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request) error {
	name := r.URL.Query().Get("path")
	return s.change(w, r, "file.delete", name, http.StatusOK, func(f *files.Folder) (any, error) {
		return f.Trash(name, currentUser(r).Username)
	})
}

func (s *Server) listTrash(w http.ResponseWriter, r *http.Request) error {
	return s.use(r, false, func(_ *instance.Instance, f *files.Folder) error {
		list, err := f.TrashList()
		if err != nil {
			return err
		}
		s.writeJSON(w, http.StatusOK, list)
		return nil
	})
}

func (s *Server) restoreTrash(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("item")
	return s.change(w, r, "file.restore", id, http.StatusOK, func(f *files.Folder) (any, error) { return f.Untrash(id) })
}

// uploadFiles recibe un formulario con uno o más campos «file».
func (s *Server) uploadFiles(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	dir, overwrite := query.Get("path"), query.Get("overwrite") == "true"
	saved := []files.Entry{}
	err := s.use(r, true, func(_ *instance.Instance, f *files.Folder) error {
		if r.ContentLength > s.MaxUpload {
			return s.uploadTooLarge()
		}
		r.Body = http.MaxBytesReader(w, r.Body, s.MaxUpload)
		r.Body = &steadyReader{ReadCloser: r.Body, rc: http.NewResponseController(w)}
		form, err := r.MultipartReader()
		if err != nil {
			return &apiError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "envía los archivos como multipart/form-data", MessageCode: "api.multipart_required"}
		}
		for {
			part, err := form.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return s.uploadError(err)
			}
			if part.FormName() != "file" || part.FileName() == "" {
				return badRequest("file", "cada parte debe ser un archivo en el campo «file»")
			}
			if len(saved) >= maxUploadParts {
				return badRequest("file", fmt.Sprintf("máximo %d archivos por envío", maxUploadParts))
			}
			// Se une como texto y no con path.Join, que resolvería un «..» antes de validarlo.
			entry, err := f.Save(r.Context(), cmp.Or(dir, ".")+"/"+part.FileName(), part, files.SaveOptions{Overwrite: overwrite, Limit: s.MaxUpload})
			if err != nil {
				return s.uploadError(err)
			}
			saved = append(saved, entry)
		}
		if len(saved) == 0 {
			return badRequest("file", "no llegó ningún archivo")
		}
		return nil
	})
	if len(saved) > 0 {
		names := make([]string, 0, len(saved))
		for _, e := range saved {
			names = append(names, e.Path)
		}
		s.record(r, currentUser(r).Username, "file.upload", r.PathValue("id"), shorten(strings.Join(names, ", ")), nil)
	}
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusCreated, saved)
	return nil
}

func (s *Server) uploadTooLarge() error {
	return fault.TooLarge("lo enviado supera el máximo de %d MB", s.MaxUpload>>20)
}

// uploadError distingue un envío cortado o enorme de un fallo del servidor.
func (s *Server) uploadError(err error) error {
	if _, ok := fault.As(err); ok {
		return err
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return s.uploadTooLarge()
	case errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || strings.HasPrefix(err.Error(), "multipart:") || strings.HasPrefix(err.Error(), "mime:"):
		return badRequest("file", "el envío llegó incompleto o mal formado")
	}
	return err
}

// steadyReader alarga los plazos de la conexión mientras lleguen datos. Los plazos fijos del
// servidor cortarían una subida grande por una conexión lenta.
type steadyReader struct {
	io.ReadCloser
	rc   *http.ResponseController
	last time.Time
}

func (s *steadyReader) Read(p []byte) (int, error) {
	renew(s.rc, &s.last)
	return s.ReadCloser.Read(p)
}

type steadyWriter struct {
	http.ResponseWriter
	rc   *http.ResponseController
	last time.Time
}

func (s *steadyWriter) Write(p []byte) (int, error) {
	renew(s.rc, &s.last)
	return s.ResponseWriter.Write(p)
}

func renew(rc *http.ResponseController, last *time.Time) {
	if now := time.Now(); now.Sub(*last) >= renewEvery {
		*last = now
		// Fallan solo si la conexión no admite plazos; entonces tampoco los tiene.
		_ = rc.SetReadDeadline(now.Add(stallTimeout))
		_ = rc.SetWriteDeadline(now.Add(stallTimeout))
	}
}

// attach prepara una descarga. Siempre es un archivo para guardar: nada de lo que hay en una
// instancia se debe abrir como página con la sesión del panel.
func attach(w http.ResponseWriter, name string) {
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": strings.ToValidUTF8(name, "_")}))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
}

func (s *Server) downloadFile(w http.ResponseWriter, r *http.Request) error {
	name := r.URL.Query().Get("path")
	return s.use(r, false, func(inst *instance.Instance, f *files.Folder) error {
		if !uses(r) && inst.HasSecrets() {
			return errSecretFiles
		}
		file, info, err := f.OpenFile(name)
		if err != nil {
			return err
		}
		out := &steadyWriter{ResponseWriter: w, rc: http.NewResponseController(w)}
		if file != nil {
			defer file.Close()
			attach(w, info.Name())
			http.ServeContent(out, r, "", info.ModTime(), file)
			return nil
		}
		base := path.Base(path.Clean("/" + strings.ReplaceAll(name, `\`, "/")))
		if base == "/" {
			base = inst.View().Name
		}
		attach(w, base+".zip")
		if r.Method == http.MethodHead {
			return nil
		}
		if err := f.WriteZip(r.Context(), out, name); err != nil {
			s.Log.Warn("descarga de carpeta cortada", "instance", inst.ID(), "error", err)
			panic(http.ErrAbortHandler) // ya se envió una parte: que el navegador vea que está incompleta
		}
		return nil
	})
}

// startTask pone en marcha una operación larga con los archivos y responde con su tarea.
func (s *Server) startTask(w http.ResponseWriter, r *http.Request, action, detail string, run func(context.Context, *files.Folder, *task.Progress) error) error {
	inst, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	release, err := inst.Use()
	if err != nil {
		return err
	}
	user := currentUser(r).Username
	detail = shorten(detail)
	t, err := s.Tasks.Start(task.Spec{Instance: inst.ID(), Kind: action, User: user, Network: action == "file.fetch",
		Run: func(ctx context.Context, p *task.Progress) error {
			folder, err := files.Open(inst.Dir())
			if err != nil {
				return err
			}
			defer folder.Close()
			return run(ctx, folder, p)
		},
		After: func(err error) {
			release()
			if err != nil {
				s.recordAsync(user, action+".end", inst.ID(), detail+": "+fault.Text(err), err)
			}
		}})
	if err != nil {
		release()
	}
	s.record(r, user, action, inst.ID(), detail, err)
	if err != nil {
		return err
	}
	s.writeJSON(w, http.StatusAccepted, t)
	return nil
}

func (s *Server) copyFile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.startTask(w, r, "file.copy", in.From+" → "+in.To, func(ctx context.Context, f *files.Folder, p *task.Progress) error {
		return f.Copy(ctx, in.From, in.To, p)
	})
}

func (s *Server) compressFiles(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Paths []string `json:"paths"`
		To    string   `json:"to"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.startTask(w, r, "file.compress", strings.Join(in.Paths, ", ")+" → "+in.To, func(ctx context.Context, f *files.Folder, p *task.Progress) error {
		return f.Compress(ctx, in.Paths, in.To, p)
	})
}

func (s *Server) extractFile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path      string `json:"path"`
		To        string `json:"to"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.startTask(w, r, "file.extract", in.Path+" → "+cmp.Or(in.To, "."), func(ctx context.Context, f *files.Folder, p *task.Progress) error {
		return f.Extract(ctx, in.Path, in.To, in.Overwrite, p)
	})
}

func (s *Server) emptyTrash(w http.ResponseWriter, r *http.Request) error {
	return s.startTask(w, r, "file.empty_trash", "", func(_ context.Context, f *files.Folder, p *task.Progress) error {
		p.Step("Vaciando la papelera", 0)
		return f.EmptyTrash()
	})
}

type fetchInput struct {
	URL          string `json:"url"`
	To           string `json:"to"`
	SHA256       string `json:"sha256"`
	Overwrite    bool   `json:"overwrite"`
	AllowPrivate bool   `json:"allow_private"`
}

func (s *Server) fetchFile(w http.ResponseWriter, r *http.Request) error {
	var in fetchInput
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.AllowPrivate { // lo demás de esa red no es de quien tiene un servidor aquí
		if err := errors.Join(reach(r, store.ReachOwner), needMachineOwner(r)); err != nil {
			return fault.Forbidden("descargar desde este equipo o la red local solo lo puede hacer la cuenta dueña de este equipo en sus propios servidores")
		}
	}
	if in.SHA256 != "" && !sha256Pattern.MatchString(in.SHA256) {
		return badRequest("sha256", "deben ser 64 caracteres hexadecimales")
	}
	policy := netguard.Policy{AllowPrivate: in.AllowPrivate}
	u, err := policy.CheckURL(in.URL)
	if err != nil {
		return badRequest("url", err.Error())
	}
	// Ni la auditoría ni los errores llevan la dirección entera: puede tener claves.
	return s.startTask(w, r, "file.fetch", u.Host+" → "+in.To, func(ctx context.Context, f *files.Folder, p *task.Progress) error {
		return s.fetch(ctx, f, policy, in, p)
	})
}

func (s *Server) fetch(ctx context.Context, f *files.Folder, policy netguard.Policy, in fetchInput, p *task.Progress) error {
	p.Step("Conectando", 0)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, in.URL, nil)
	if err != nil {
		return badRequest("url", "la dirección no es válida")
	}
	req.Header.Set("User-Agent", "colmena")
	resp, err := policy.Client(fetchTimeout).Do(req)
	if err != nil {
		return fetchError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fault.Conflict("el servidor respondió %d", resp.StatusCode)
	}
	if resp.ContentLength > s.MaxUpload {
		return fault.TooLarge("el archivo supera el máximo de %d MB", s.MaxUpload>>20)
	}
	p.Step("Descargando", max(0, resp.ContentLength))
	_, err = f.Save(ctx, in.To, &remoteReader{ctx, resp.Body}, files.SaveOptions{Overwrite: in.Overwrite, Limit: s.MaxUpload, SHA256: in.SHA256, Progress: p})
	return err
}

func fetchError(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, netguard.ErrBlocked):
		return fault.Conflict("%v", netguard.ErrBlocked)
	}
	return fault.Conflict("no se pudo descargar: la conexión falló o tardó demasiado")
}

// remoteReader traduce los cortes de red, para no confundirlos con fallos del disco.
type remoteReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *remoteReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = fetchError(r.ctx, err)
	}
	return n, err
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) error {
	inst, err := s.Manager.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	user := currentUser(r)
	list := []task.Task{}
	for _, t := range s.Tasks.List(inst.ID()) {
		if s.sees(user, inst.ID(), taskArea(t.Kind)) {
			list = append(list, s.taskFor(user, inst.ID(), t))
		}
	}
	s.writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	t, err := s.Tasks.Get(id, r.PathValue("task"))
	if err != nil {
		return err
	}
	if err := s.require(r, id, taskArea(t.Kind)); err != nil {
		return err
	}
	s.writeJSON(w, http.StatusOK, s.taskFor(currentUser(r), id, t))
	return nil
}

// cancelAccess indica el nivel mínimo para cancelar cada clase de tarea; lo desconocido, el del dueño.
func (s *Server) cancelAccess(ctx context.Context, id string, t task.Task) access {
	switch t.Kind {
	case "backup", "backup_verify", "backup_upload", "minecraft.profile":
		return operator
	case "file.copy", "file.compress", "file.extract", "file.fetch",
		"content.install", "content.upload", "content.remove", "content.update", "content.rollback",
		"content.enable", "content.disable", setTask:
		return editor
	case updates.TaskKind:
		if s.upkeep.updates != nil {
			if u, err := s.upkeep.updates.Get(ctx, id, t.Ref); err == nil && (u.Kind == updates.Content || u.Kind == updates.Recipe) {
				return editor
			}
		}
		return owner
	default:
		return owner
	}
}

func (s *Server) cancelTask(w http.ResponseWriter, r *http.Request) error {
	id, taskID := r.PathValue("id"), r.PathValue("task")
	t, err := s.Tasks.Get(id, taskID)
	if err != nil {
		return err
	}
	if err := s.require(r, id, taskArea(t.Kind)); err != nil {
		return err
	}
	user := currentUser(r)
	if err := checkReach(user, id, minReach[s.cancelAccess(r.Context(), id, t)]); err != nil {
		return err
	}
	err = s.Tasks.Cancel(id, taskID)
	s.record(r, user.Username, "task.cancel", id, t.Kind, err)
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
