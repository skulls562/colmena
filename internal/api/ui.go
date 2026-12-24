package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

const indexFile = "index.html"

var (
	scriptPattern = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)
	srcPattern    = regexp.MustCompile(`(?i)\bsrc\s*=`)
)

// Tipos que Windows puede tener mal en su registro, de donde los lee el paquete mime.
var mimeTypes = map[string]string{
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
	".html": "text/html; charset=utf-8", ".json": "application/json", ".svg": "image/svg+xml", ".woff2": "font/woff2",
	".webmanifest": "application/manifest+json", ".ico": "image/x-icon", ".txt": "text/plain; charset=utf-8",
}

// ui sirve la interfaz incrustada: archivos si existen y, si no, index.html para que el
// enrutador del navegador resuelva la dirección.
type ui struct {
	files fs.FS
	csp   string
}

func newUI(files fs.FS) (*ui, error) {
	index, err := fs.ReadFile(files, indexFile)
	if err != nil {
		return nil, fmt.Errorf("la interfaz no tiene %s: %w", indexFile, err)
	}
	return &ui{files: files, csp: buildCSP(index)}, nil
}

// buildCSP permite solo los scripts en línea que ya trae index.html, por su huella.
func buildCSP(index []byte) string {
	scripts := []string{"'self'"}
	// El navegador normaliza los saltos de línea antes de calcular la huella.
	index = bytes.ReplaceAll(index, []byte("\r\n"), []byte("\n"))
	for _, m := range scriptPattern.FindAllSubmatch(index, -1) {
		if srcPattern.Match(m[1]) {
			continue
		}
		sum := sha256.Sum256(m[2])
		scripts = append(scripts, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src " + strings.Join(scripts, " "),
		"style-src 'self' 'unsafe-inline'", // las transiciones de la interfaz usan estilos en línea
		"img-src 'self' data: blob:",
		"font-src 'self' data:",
		"connect-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}

func (u *ui) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "método no permitido", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = indexFile
	}
	data, err := fs.ReadFile(u.files, name)
	if err != nil && path.Ext(name) == "" {
		name = indexFile
		data, err = fs.ReadFile(u.files, name)
	}
	if err != nil { // no existe o es una carpeta
		http.NotFound(w, r)
		return
	}
	ext := path.Ext(name)
	kind, ok := mimeTypes[ext]
	if !ok {
		kind = mime.TypeByExtension(ext)
	}
	if kind != "" {
		w.Header().Set("Content-Type", kind)
	}
	sum := sha256.Sum256(data)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	w.Header().Set("Cache-Control", "no-cache") // siempre pregunta; con ETag casi siempre es un 304
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}
