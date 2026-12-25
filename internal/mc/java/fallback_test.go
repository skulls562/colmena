package java

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/mc/feed"
)

// hostRouter dirige cada dominio HTTPS a su servidor httptest sin tocar la red real.
type hostRouter struct {
	mu      sync.Mutex
	targets map[string]*httptest.Server
	hits    map[string][]string
}

func newHostRouter(t *testing.T, handlers map[string]http.Handler) *hostRouter {
	t.Helper()
	r := &hostRouter{
		targets: map[string]*httptest.Server{},
		hits:    map[string][]string{},
	}
	for host, h := range handlers {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		r.targets[strings.ToLower(host)] = srv
	}
	return r
}

func (r *hostRouter) Client() *http.Client {
	return &http.Client{Transport: r}
}

func (r *hostRouter) RoundTrip(req *http.Request) (*http.Response, error) {
	host := strings.ToLower(req.URL.Hostname())
	r.mu.Lock()
	r.hits[host] = append(r.hits[host], req.URL.RequestURI())
	srv := r.targets[host]
	r.mu.Unlock()
	if srv == nil {
		return nil, fmt.Errorf("servidor falso no configurado para %s", host)
	}
	target, err := url.Parse(srv.URL)
	if err != nil {
		return nil, err
	}
	clone := req.Clone(req.Context())
	clone.Host = req.URL.Host
	clone.URL.Scheme = target.Scheme
	clone.URL.Host = target.Host
	resp, err := http.DefaultTransport.RoundTrip(clone)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

func (r *hostRouter) Hits(host string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.hits[strings.ToLower(host)]...)
}

func newManagerForRouter(t *testing.T, router *hostRouter) *Manager {
	t.Helper()
	const ua = "Colmena/prueba"
	return New(Options{
		Dir:   filepath.Join(t.TempDir(), "runtimes"),
		Homes: func() []string { return nil },
		Feed: feed.New(feed.Options{
			CacheDir:  t.TempDir(),
			UserAgent: ua,
			HTTP:      router.Client(),
			Sleep:     func(_ context.Context, _ time.Duration) error { return nil },
		}),
		Installer: install.New(router.Client(), ua),
	})
}

func sha256Hex(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func temurinAssetName(major int, version, goos, arch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("OpenJDK%dU-jdk_%s_%s_hotspot_%s%s", major, arch, goos, version, ext)
}

func requireUA(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.UserAgent(), "Colmena/") {
		http.Error(w, "falta User-Agent", http.StatusForbidden)
		return false
	}
	return true
}

func TestFallbackAdoptium403ToGitHubOK(t *testing.T) {
	goos, arch, err := platform()
	if err != nil {
		t.Skip(err)
	}
	_, archiveData := pack(t, "21.0.5")
	sum := sha256Hex(archiveData)
	jdkName := temurinAssetName(21, "21.0.5_11", goos, arch)
	sumName := jdkName + ".sha256.txt"
	dlPrefix := "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.5%2B11/"

	releaseJSON, _ := json.Marshal(map[string]any{
		"tag_name": "jdk-21.0.5+11",
		"assets": []map[string]any{
			{"name": strings.Replace(jdkName, "-jdk_", "-jre_", 1), "browser_download_url": dlPrefix + "jre.zip"},
			{"name": strings.Replace(jdkName, "-jdk_", "-debugimage_", 1), "browser_download_url": dlPrefix + "debug.zip"},
			{"name": strings.Replace(jdkName, "-jdk_", "-testimage_", 1), "browser_download_url": dlPrefix + "test.zip"},
			{"name": "OpenJDK21U-jdk-sources_21.0.5_11.tar.gz", "browser_download_url": dlPrefix + "sources.tar.gz"},
			{"name": fmt.Sprintf("OpenJDK21U-jdk_%s_alpine-linux_hotspot_21.0.5_11.tar.gz", arch), "browser_download_url": dlPrefix + "alpine.tar.gz"},
			{"name": jdkName + ".sig", "browser_download_url": dlPrefix + jdkName + ".sig"},
			{"name": jdkName + ".json", "browser_download_url": dlPrefix + jdkName + ".json"},
			{"name": jdkName, "size": len(archiveData), "browser_download_url": dlPrefix + jdkName},
			{"name": sumName, "browser_download_url": dlPrefix + sumName},
		},
	})

	router := newHostRouter(t, map[string]http.Handler{
		"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}),
		"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !requireUA(w, r) {
				return
			}
			if r.URL.Path != "/repos/adoptium/temurin21-binaries/releases/latest" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(releaseJSON)
		}),
		"github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !requireUA(w, r) {
				return
			}
			switch {
			case strings.HasSuffix(r.URL.Path, "/"+sumName):
				http.Redirect(w, r, "https://release-assets.githubusercontent.com/checksums/"+sumName, http.StatusFound)
			case strings.HasSuffix(r.URL.Path, "/"+jdkName):
				http.Redirect(w, r, "https://objects.githubusercontent.com/binaries/"+jdkName, http.StatusFound)
			default:
				http.NotFound(w, r)
			}
		}),
		"release-assets.githubusercontent.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !requireUA(w, r) {
				return
			}
			_, _ = fmt.Fprintf(w, "%s  %s\n", sum, jdkName)
		}),
		"objects.githubusercontent.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !requireUA(w, r) {
				return
			}
			_, _ = w.Write(archiveData)
		}),
	})

	m := newManagerForRouter(t, router)
	rt, err := m.Ensure(ctx, 21, func(string) {})
	if err != nil {
		t.Fatalf("esperaba éxito con respaldo GitHub, dio: %v", err)
	}
	if rt.Major != 21 || !rt.Managed {
		t.Fatalf("runtime inesperado: %+v", rt)
	}
	if len(router.Hits("api.adoptium.net")) == 0 {
		t.Error("debe intentar primero Adoptium")
	}
	if len(router.Hits("api.github.com")) != 1 {
		t.Errorf("esperaba 1 consulta a api.github.com, hubo %v", router.Hits("api.github.com"))
	}
	if len(router.Hits("objects.githubusercontent.com")) != 1 {
		t.Errorf("esperaba descarga redirigida a objects.githubusercontent.com, hubo %v", router.Hits("objects.githubusercontent.com"))
	}
}

func TestFallbackGitHubJava8WithDigestOnly(t *testing.T) {
	goos, arch, err := platform()
	if err != nil {
		t.Skip(err)
	}
	_, archiveData := pack(t, "1.8.0_432")
	sum := sha256Hex(archiveData)
	jdkName := temurinAssetName(8, "8u432b06", goos, arch)
	dlURL := "https://github.com/adoptium/temurin8-binaries/releases/download/jdk8u432-b06/" + jdkName

	releaseJSON, _ := json.Marshal(map[string]any{
		"assets": []map[string]any{
			{
				"name":                 jdkName,
				"size":                 len(archiveData),
				"digest":               "sha256:" + sum,
				"browser_download_url": dlURL,
			},
		},
	})

	router := newHostRouter(t, map[string]http.Handler{
		"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}),
		"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/repos/adoptium/temurin8-binaries/releases/latest" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(releaseJSON)
		}),
		"github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archiveData)
		}),
	})

	m := newManagerForRouter(t, router)
	rt, err := m.Ensure(ctx, 8, func(string) {})
	if err != nil {
		t.Fatalf("Java 8 con digest de GitHub falló: %v", err)
	}
	if rt.Major != 8 || !rt.Managed {
		t.Fatalf("runtime inesperado: %+v", rt)
	}
}

func TestAdoptiumOKDoesNotTouchGitHub(t *testing.T) {
	name, archiveData := pack(t, "21.0.5")
	sum := sha256Hex(archiveData)
	link := "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.5/" + name
	adoptiumJSON, _ := json.Marshal([]map[string]any{{
		"binary": map[string]any{
			"package": map[string]any{
				"link": link, "name": name, "size": len(archiveData), "checksum": sum,
			},
		},
	}})

	router := newHostRouter(t, map[string]http.Handler{
		"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(adoptiumJSON)
		}),
		"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("no debía consultarse GitHub si Adoptium respondió bien: %s", r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}),
		"github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archiveData)
		}),
	})

	m := newManagerForRouter(t, router)
	rt, err := m.Ensure(ctx, 21, func(string) {})
	if err != nil {
		t.Fatalf("Adoptium OK falló: %v", err)
	}
	if rt.Major != 21 {
		t.Fatalf("runtime inesperado: %+v", rt)
	}
	if hits := router.Hits("api.github.com"); len(hits) != 0 {
		t.Errorf("tocó api.github.com sin necesitarlo: %v", hits)
	}
}

func TestBothSourcesFailClearSpanishError(t *testing.T) {
	router := newHostRouter(t, map[string]http.Handler{
		"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}),
		"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}),
	})

	m := newManagerForRouter(t, router)
	_, err := m.Ensure(ctx, 21, func(string) {})
	if err == nil {
		t.Fatal("debía fallar cuando fallan Adoptium y GitHub")
	}
	if !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("esperaba fault.KindUnavailable, dio: %T %v", err, err)
	}
	msg := err.Error()
	for _, want := range []string{"Adoptium", "GitHub", "a mano", "JAVA_HOME"} {
		if !strings.Contains(msg, want) {
			t.Errorf("mensaje poco claro, falta %q en: %s", want, msg)
		}
	}
}

func TestFallbackRejectsBadChecksum(t *testing.T) {
	goos, arch, err := platform()
	if err != nil {
		t.Skip(err)
	}
	_, archiveData := pack(t, "21.0.5")
	jdkName := temurinAssetName(21, "21.0.5_11", goos, arch)
	sumName := jdkName + ".sha256.txt"
	dlPrefix := "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.5/"

	releaseJSON, _ := json.Marshal(map[string]any{
		"assets": []map[string]any{
			{"name": jdkName, "size": len(archiveData), "browser_download_url": dlPrefix + jdkName},
			{"name": sumName, "browser_download_url": dlPrefix + sumName},
		},
	})

	router := newHostRouter(t, map[string]http.Handler{
		"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}),
		"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(releaseJSON)
		}),
		"github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ".sha256.txt") {
				_, _ = fmt.Fprintf(w, "%s  %s\n", strings.Repeat("0", 64), jdkName)
				return
			}
			_, _ = w.Write(archiveData)
		}),
	})

	m := newManagerForRouter(t, router)
	_, err = m.Ensure(ctx, 21, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "huella") {
		t.Fatalf("debía rechazar huella incorrecta, dio: %v", err)
	}
	if _, ok := m.Find(21); ok {
		t.Error("no debía quedar instalado un Java con huella incorrecta")
	}
	if left, err := os.ReadDir(m.Dir); err == nil && len(left) != 0 {
		t.Errorf("dejó archivos temporales: %v", left)
	}
}

func TestFallbackAssetNotFound(t *testing.T) {
	goos, arch, err := platform()
	if err != nil {
		t.Skip(err)
	}
	jdkName := temurinAssetName(21, "21.0.5_11", goos, arch)
	dlPrefix := "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.5/"

	// Solo assets que deben ignorarse: jre, debugimage, testimage, sources, alpine, .sig, .json, .msi/.pkg.
	releaseJSON, _ := json.Marshal(map[string]any{
		"assets": []map[string]any{
			{"name": strings.Replace(jdkName, "-jdk_", "-jre_", 1), "browser_download_url": dlPrefix + "jre"},
			{"name": strings.Replace(jdkName, "-jdk_", "-debugimage_", 1), "browser_download_url": dlPrefix + "dbg"},
			{"name": strings.Replace(jdkName, "-jdk_", "-testimage_", 1), "browser_download_url": dlPrefix + "tst"},
			{"name": "OpenJDK21U-jdk-sources_21.0.5_11.tar.gz", "browser_download_url": dlPrefix + "src"},
			{"name": fmt.Sprintf("OpenJDK21U-jdk_%s_alpine-linux_hotspot_21.0.5_11.tar.gz", arch), "browser_download_url": dlPrefix + "alpine"},
			{"name": jdkName + ".sig", "browser_download_url": dlPrefix + "sig"},
			{"name": jdkName + ".json", "browser_download_url": dlPrefix + "json"},
			{"name": strings.TrimSuffix(jdkName, ".zip") + ".msi", "browser_download_url": dlPrefix + "msi"},
		},
	})

	router := newHostRouter(t, map[string]http.Handler{
		"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}),
		"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(releaseJSON)
		}),
	})

	m := newManagerForRouter(t, router)
	_, err = m.Ensure(ctx, 21, func(string) {})
	if err == nil {
		t.Fatal("debía fallar si no hay asset JDK válido para la plataforma")
	}
	if !fault.Is(err, fault.KindUnavailable) {
		t.Errorf("esperaba fault.KindUnavailable, dio: %v", err)
	}
}

func TestFallbackRejectsDisallowedRedirect(t *testing.T) {
	goos, arch, err := platform()
	if err != nil {
		t.Skip(err)
	}
	_, archiveData := pack(t, "21.0.5")
	sum := sha256Hex(archiveData)
	jdkName := temurinAssetName(21, "21.0.5_11", goos, arch)
	sumName := jdkName + ".sha256.txt"
	dlPrefix := "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.5/"

	cases := []struct {
		name        string
		redirectSum string
		redirectBin string
		assetURL    string
		redirectAPI string
		wantErr     string
	}{
		{
			name:        "redirección del binario a host no permitido",
			redirectBin: "https://malo.example/jdk.zip",
			assetURL:    dlPrefix + jdkName,
			wantErr:     "no está permitido",
		},
		{
			name:        "redirección del binario a HTTP sin cifrar",
			redirectBin: "http://objects.githubusercontent.com/jdk.zip",
			assetURL:    dlPrefix + jdkName,
			wantErr:     "sin HTTPS",
		},
		{
			name:        "redirección del sha256 a host no permitido",
			redirectSum: "https://malo.example/jdk.zip.sha256.txt",
			assetURL:    dlPrefix + jdkName,
			wantErr:     "no está permitido",
		},
		{
			name:        "redirección de la API de GitHub a host no permitido",
			redirectAPI: "https://malo.example/release.json",
			assetURL:    dlPrefix + jdkName,
			wantErr:     "no está permitido",
		},
		{
			name:     "URL inicial en host no permitido",
			assetURL: "https://malo.example/adoptium/" + jdkName,
			wantErr:  "no permitido",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			releaseJSON, _ := json.Marshal(map[string]any{
				"assets": []map[string]any{
					{"name": jdkName, "size": len(archiveData), "browser_download_url": tc.assetURL},
					{"name": sumName, "browser_download_url": dlPrefix + sumName},
				},
			})

			router := newHostRouter(t, map[string]http.Handler{
				"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusForbidden)
				}),
				"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if tc.redirectAPI != "" {
						http.Redirect(w, r, tc.redirectAPI, http.StatusFound)
						return
					}
					_, _ = w.Write(releaseJSON)
				}),
				"github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, ".sha256.txt") {
						if tc.redirectSum != "" {
							http.Redirect(w, r, tc.redirectSum, http.StatusFound)
							return
						}
						_, _ = fmt.Fprintf(w, "%s  %s\n", sum, jdkName)
						return
					}
					if tc.redirectBin != "" {
						http.Redirect(w, r, tc.redirectBin, http.StatusFound)
						return
					}
					_, _ = w.Write(archiveData)
				}),
				"objects.githubusercontent.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_, _ = w.Write(archiveData)
				}),
				"malo.example": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					t.Errorf("nunca debió conectarse a malo.example: %s", r.URL.String())
					_, _ = w.Write(archiveData)
				}),
			})

			m := newManagerForRouter(t, router)
			_, err := m.Ensure(ctx, 21, func(string) {})
			if err == nil {
				t.Fatal("debía rechazarse")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("esperaba error con %q, dio: %v", tc.wantErr, err)
			}
			if len(router.Hits("api.github.com")) == 0 {
				t.Error("debió llegar al respaldo de GitHub antes de rechazar")
			}
			if hits := router.Hits("malo.example"); len(hits) != 0 {
				t.Errorf("llegó una petición a malo.example: %v", hits)
			}
		})
	}
}

func TestFallbackAdoptiumNetworkErrorToGitHubOK(t *testing.T) {
	goos, arch, err := platform()
	if err != nil {
		t.Skip(err)
	}
	_, archiveData := pack(t, "17.0.13")
	sum := sha256Hex(archiveData)
	jdkName := temurinAssetName(17, "17.0.13_11", goos, arch)
	dlURL := "https://github.com/adoptium/temurin17-binaries/releases/download/jdk-17.0.13%2B11/" + jdkName

	releaseJSON, _ := json.Marshal(map[string]any{
		"assets": []map[string]any{
			{"name": jdkName, "size": len(archiveData), "digest": "sha256:" + sum, "browser_download_url": dlURL},
		},
	})

	router := newHostRouter(t, map[string]http.Handler{
		"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic(http.ErrAbortHandler)
		}),
		"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(releaseJSON)
		}),
		"github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archiveData)
		}),
	})

	m := newManagerForRouter(t, router)
	rt, err := m.Ensure(ctx, 17, func(string) {})
	if err != nil || rt.Major != 17 {
		t.Fatalf("error de red en Adoptium debía caer a GitHub: %+v, %v", rt, err)
	}
}

func TestFallbackRejectsMissingChecksum(t *testing.T) {
	goos, arch, err := platform()
	if err != nil {
		t.Skip(err)
	}
	_, archiveData := pack(t, "21.0.5")
	jdkName := temurinAssetName(21, "21.0.5_11", goos, arch)
	dlURL := "https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.5/" + jdkName

	releaseJSON, _ := json.Marshal(map[string]any{
		"assets": []map[string]any{
			{"name": jdkName, "size": len(archiveData), "browser_download_url": dlURL},
		},
	})

	router := newHostRouter(t, map[string]http.Handler{
		"api.adoptium.net": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}),
		"api.github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(releaseJSON)
		}),
		"github.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("no debía descargar un archivo sin huella SHA-256: %s", r.URL.Path)
		}),
	})

	m := newManagerForRouter(t, router)
	if _, err := m.Ensure(ctx, 21, func(string) {}); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("debía rechazar un lanzamiento sin huella SHA-256, dio: %v", err)
	}
}

func TestMatchGitHubJDK(t *testing.T) {
	good := []struct {
		name, goos, arch string
	}{
		{"OpenJDK8U-jdk_x64_windows_hotspot_8u432b06.zip", "windows", "x64"},
		{"OpenJDK11U-jdk_aarch64_windows_hotspot_11.0.25_9.zip", "windows", "aarch64"},
		{"OpenJDK17U-jdk_x64_linux_hotspot_17.0.13_11.tar.gz", "linux", "x64"},
		{"OpenJDK21U-jdk_aarch64_linux_hotspot_21.0.5_11.tar.gz", "linux", "aarch64"},
		{"OpenJDK21U-jdk_x64_mac_hotspot_21.0.5_11.tar.gz", "mac", "x64"},
		{"OpenJDK25U-jdk_aarch64_mac_hotspot_25_36.tar.gz", "mac", "aarch64"},
	}
	for _, c := range good {
		if !matchGitHubJDK(c.name, c.goos, c.arch) {
			t.Errorf("debía aceptar %s para %s/%s", c.name, c.goos, c.arch)
		}
	}
	bad := []struct {
		name, goos, arch string
	}{
		{"OpenJDK21U-jre_x64_windows_hotspot_21.0.5_11.zip", "windows", "x64"},
		{"OpenJDK21U-debugimage_x64_windows_hotspot_21.0.5_11.zip", "windows", "x64"},
		{"OpenJDK21U-testimage_x64_windows_hotspot_21.0.5_11.zip", "windows", "x64"},
		{"OpenJDK21U-jdk-sources_21.0.5_11.tar.gz", "linux", "x64"},
		{"OpenJDK21U-jdk_x64_windows_hotspot_21.0.5_11.zip.sig", "windows", "x64"},
		{"OpenJDK21U-jdk_x64_windows_hotspot_21.0.5_11.zip.json", "windows", "x64"},
		{"OpenJDK21U-jdk_x64_windows_hotspot_21.0.5_11.zip.sha256.txt", "windows", "x64"},
		{"OpenJDK21U-jdk_x64_windows_hotspot_21.0.5_11.msi", "windows", "x64"},
		{"OpenJDK21U-jdk_x64_mac_hotspot_21.0.5_11.pkg", "mac", "x64"},
		{"OpenJDK21U-jdk_x64_alpine-linux_hotspot_21.0.5_11.tar.gz", "linux", "x64"},
		{"OpenJDK21U-static-libs_x64_linux_hotspot_21.0.5_11.tar.gz", "linux", "x64"},
		{"OpenJDK21U-jdk_x64_linux_hotspot_21.0.5_11.zip", "linux", "x64"},
		{"OpenJDK21U-jdk_x64_windows_hotspot_21.0.5_11.tar.gz", "windows", "x64"},
		{"OpenJDK21U-jdk_aarch64_linux_hotspot_21.0.5_11.tar.gz", "linux", "x64"},
	}
	for _, c := range bad {
		if matchGitHubJDK(c.name, c.goos, c.arch) {
			t.Errorf("debía ignorar %s para %s/%s", c.name, c.goos, c.arch)
		}
	}
}
