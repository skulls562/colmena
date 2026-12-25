package playit

import (
	"context"
	"os"
	"runtime"

	"github.com/skulls562/colmena/internal/install"
)

// Version es la del agente oficial que se baja. Para cambiarla hay que cambiar también las huellas, que
// son las que publica GitHub en esa versión.
const Version = "2.1.1"

const releaseURL = "https://github.com/playit-cloud/playit-agent/releases/download/v" + Version + "/"

var assets = map[string]struct{ name, sum string }{
	"linux/amd64":   {"playit-linux-amd64", "b7ec3d5894257881b47b0955f67c5e23961338c934e5fdbbabfe44ad9330eb09"},
	"linux/arm64":   {"playit-linux-aarch64", "99e3ad83e8c84976be530cd16f08edf952319cb4f3a3e84d2a2117e689c6373f"},
	"linux/arm":     {"playit-linux-armv7", "0ecfa2fb75d829ee25a1f75a488fd45bb1d4828cd7b3a99092ea1257235be843"},
	"linux/386":     {"playit-linux-i686", "78dd23b3b40c1367d92768a477b7a6c4f4c1bfd79bf02a7bbd009094e9ad6c7e"},
	"windows/amd64": {"playitd-windows-x86_64-signed.exe", "7b39d362b045b929e93c52a389172bfc0f323c4e0578255854391a9478d0b636"},
	"windows/386":   {"playitd-windows-x86-signed.exe", "958bd822893f122de645c238a2e0fffa9917ab276f2df18e443b6ea4d28b206c"},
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
	return a.name, root.Chmod(a.name, 0o700)
}
