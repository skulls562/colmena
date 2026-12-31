package playit

import (
	"context"
	"os"
	"runtime"

	"github.com/skulls562/colmena/internal/archive"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/safepath"
)

// Version es la del agente oficial que se baja. Para cambiarla hay que cambiar también las huellas, que
// son las que publica GitHub en esa versión.
const Version = "2.1.1"

const releaseURL = "https://github.com/playit-cloud/playit-agent/releases/download/v" + Version + "/"

// asset es un archivo de la versión. Con inside viene empaquetado y el agente es esa ruta de dentro.
type asset struct{ name, sum, inside string }

// macOS se publica en un solo paquete para las dos arquitecturas.
var macOS = asset{"playit-macos-universal.tar.gz", "14191c18c754abd67c5ab3cfa25215f8a1c0d847c9e6cfdb6ff65cc97d557e01",
	"playit-macos-universal/playitd"}

var assets = map[string]asset{
	"darwin/amd64":  macOS,
	"darwin/arm64":  macOS,
	"linux/amd64":   {"playit-linux-amd64", "b7ec3d5894257881b47b0955f67c5e23961338c934e5fdbbabfe44ad9330eb09", ""},
	"linux/arm64":   {"playit-linux-aarch64", "99e3ad83e8c84976be530cd16f08edf952319cb4f3a3e84d2a2117e689c6373f", ""},
	"linux/arm":     {"playit-linux-armv7", "0ecfa2fb75d829ee25a1f75a488fd45bb1d4828cd7b3a99092ea1257235be843", ""},
	"linux/386":     {"playit-linux-i686", "78dd23b3b40c1367d92768a477b7a6c4f4c1bfd79bf02a7bbd009094e9ad6c7e", ""},
	"windows/amd64": {"playitd-windows-x86_64-signed.exe", "7b39d362b045b929e93c52a389172bfc0f323c4e0578255854391a9478d0b636", ""},
	"windows/386":   {"playitd-windows-x86-signed.exe", "958bd822893f122de645c238a2e0fffa9917ab276f2df18e443b6ea4d28b206c", ""},
}

// Supported indica si hay agente oficial para este sistema.
func Supported() bool {
	_, ok := assets[runtime.GOOS+"/"+runtime.GOARCH]
	return ok
}

// download deja en root el agente comprobado y devuelve su nombre. Si ya estaba bien, no lo repite.
func download(ctx context.Context, fetch Fetcher, root *os.Root) (string, error) {
	a := assets[runtime.GOOS+"/"+runtime.GOARCH]
	err := fetch.Fetch(ctx, root, install.File{
		URL: releaseURL + a.name, Algorithm: "sha256", Sum: a.sum, Dest: a.name, Max: 32 << 20,
		AllowedHosts: []string{"github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"},
	})
	if err != nil {
		return "", err
	}
	name := a.name
	if a.inside != "" {
		if name, err = unpack(ctx, root, a); err != nil {
			return "", err
		}
	}
	return name, root.Chmod(name, 0o700)
}

// unpack saca el agente del paquete ya comprobado y lo deja como «playitd».
func unpack(ctx context.Context, root *os.Root, a asset) (string, error) {
	const dir, name = ".tmp-playit", "playitd"
	if err := root.RemoveAll(dir); err != nil {
		return "", err
	}
	defer root.RemoveAll(dir) //nolint:errcheck // si queda algo, se borra en el siguiente intento
	f, err := root.Open(a.name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if _, err := archive.Extract(ctx, root, dir, archive.TarGz, f, info.Size(), archive.Limits{Bytes: 128 << 20},
		safepath.Clean, func(int64) {}, nil); err != nil {
		return "", err
	}
	return name, root.Rename(dir+"/"+a.inside, name)
}
