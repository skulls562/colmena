package tandem

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// sinClaro comprueba que en la carpeta de trabajo de p no se lee ni la clave del servidor ni nada de los puntos.
func sinClaro(p *pc, id string) (files int) {
	p.t.Helper()
	must(p.t, filepath.WalkDir(p.work(id), func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(filepath.Dir(name)) == pendingDir && d.Name() != tableFile && d.Name() != pointFile {
			return err // los paquetes son los mismos archivos que ya están en la carpeta del servidor
		}
		data, err := os.ReadFile(name)
		if inClear(data) || bytes.Contains(data, []byte("s3creta")) {
			p.t.Errorf("%s: %s está en claro", p.name, name)
		}
		files++
		return err
	}))
	return files
}

// Las variables secretas viajan dentro de la tabla y de los puntos: en este disco van cifradas.
func TestNothingSecretInClear(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	if sinClaro(sala, a) < 2 || sinClaro(portatil, b) < 2 {
		t.Error("debía haber tabla y punto en los dos equipos")
	}
}

// Lo que dejó en claro una versión anterior se cifra al abrir, sin perder por dónde iba.
func TestSealsWhatWasInClear(t *testing.T) {
	_, sala, _, a, _ := dos(t, 0)
	before := readTable(sala.Sealer, sala.work(a))
	sala.close()
	points, err := filepath.Glob(filepath.Join(sala.work(a), pointsDir, "*"))
	must(t, err)
	for _, file := range append(points, filepath.Join(sala.work(a), tableFile)) {
		data, err := readSealed(sala.Sealer, file)
		must(t, err)
		must(t, os.WriteFile(file, data, filePerm))
	}
	if after := readTable(sala.Sealer, sala.work(a)); after.Point != before.Point {
		t.Error("no lee lo que estaba en claro")
	}
	sala.open()
	if sinClaro(sala, a) != len(points)+1 {
		t.Error("faltan archivos")
	}
	if after := readTable(sala.Sealer, sala.work(a)); after.Point != before.Point || after.Server.Secrets["clave"] != "s3creta" {
		t.Errorf("cambió la tabla: %+v", after)
	}
}

// Un archivo que no se deja leer no impide cifrar los demás, y se dice.
func TestSealOldGoesOnAfterAFailure(t *testing.T) {
	_, sala, _, a, _ := dos(t, 0)
	work := sala.work(a)
	data, err := readSealed(sala.Sealer, filepath.Join(work, tableFile))
	must(t, err)
	must(t, os.MkdirAll(filepath.Join(work, pointsDir, "0"), dirPerm)) // una carpeta no se puede leer como archivo
	for _, file := range []string{filepath.Join(work, tableFile), filepath.Join(work, pointsDir, "zz")} {
		must(t, os.WriteFile(file, data, filePerm))
	}
	if err := sealOld(sala.Sealer, work); err == nil {
		t.Error("no dijo que uno falló")
	}
	if sinClaro(sala, a) < 3 {
		t.Error("faltan archivos")
	}
}

// Subir un punto (que lleva las variables secretas) no crea archivos temporales en claro en sync/tmp.
func TestPointUploadWritesNothingToTmp(t *testing.T) {
	_, sala, portatil, a, b := dos(t, 0)
	// Si putData intenta crear un archivo temporal en sync/tmp, fallará al existir un archivo regular con ese nombre.
	must(t, os.RemoveAll(sala.tmp()))
	must(t, os.WriteFile(sala.tmp(), []byte("bloqueo"), filePerm))
	must(t, sala.enciende(a, ""))
	sala.write(a, "mundo/region/r.0.0.mca", "sin-temporal")
	sala.sube(a)
	must(t, portatil.enciende(b, ""))
	if got := portatil.read(b, "mundo/region/r.0.0.mca"); got != "sin-temporal" {
		t.Errorf("no llegó el cambio: %q", got)
	}
}
