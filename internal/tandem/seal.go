package tandem

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Sealer cifra lo que se guarda en este disco con la clave de Colmena (auth.Service). La tabla y los puntos llevan los
// valores secretos del servidor, así que ninguno se escribe en claro.
type Sealer interface {
	SealSecret(name, secret string) string
	OpenSecret(name, sealed string) (string, error)
}

func sealName(file string) string { return "sync:" + filepath.Base(file) }

// inClear dice si un archivo es de antes de que se cifraran: JSON o gzip. Lo cifrado es base64 y nunca empieza así.
func inClear(data []byte) bool {
	return len(data) > 1 && (data[0] == '{' || data[0] == 0x1f && data[1] == 0x8b)
}

func readSealed(k Sealer, file string) ([]byte, error) {
	data, err := os.ReadFile(file)
	if err != nil || inClear(data) {
		return data, err
	}
	text, err := k.OpenSecret(sealName(file), string(data))
	return []byte(text), err
}

func writeSealed(k Sealer, file string, data []byte) error {
	return writeWhole(file, []byte(k.SealSecret(sealName(file), string(data))))
}

// readTable lee la tabla de dir. Si falta, está dañada o no se puede descifrar devuelve una vacía: entonces todo lo local
// cuenta como cambiado y se guarda aparte antes de tocarlo.
func readTable(k Sealer, dir string) table {
	var t table
	data, err := readSealed(k, filepath.Join(dir, tableFile))
	if err != nil || json.Unmarshal(data, &t) != nil {
		return table{}
	}
	return t
}

func writeTable(k Sealer, dir string, t table) error {
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return writeSealed(k, filepath.Join(dir, tableFile), data)
}

// sealOld cifra lo que una versión anterior dejó en claro en la carpeta de trabajo de un servidor.
func sealOld(k Sealer, work string) error {
	list, err := filepath.Glob(filepath.Join(work, pointsDir, "*"))
	if err != nil {
		return err
	}
	pending := filepath.Join(work, pendingDir)
	list = append(list, filepath.Join(work, tableFile), filepath.Join(pending, tableFile), filepath.Join(pending, pointFile))
	for _, file := range list {
		data, err := os.ReadFile(file)
		if os.IsNotExist(err) || err == nil && !inClear(data) {
			continue
		}
		if err != nil {
			return err
		}
		if err := writeSealed(k, file, data); err != nil {
			return err
		}
	}
	return nil
}
