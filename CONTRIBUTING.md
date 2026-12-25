# Cómo contribuir a Colmena

¡Gracias por querer ayudar! Colmena es un proyecto pequeño y abierto: caben desde una errata en un documento hasta una
plantilla nueva para un juego. Al participar aceptas el [código de conducta](CODE_OF_CONDUCT.md).

## Antes de empezar

- **Un fallo de seguridad no va en un issue público**: sigue [SECURITY.md](SECURITY.md).
- Para cambios grandes (una función nueva, un cambio en el formato de plantillas o en la API), abre antes un issue y
  cuéntanos la idea; así evitamos trabajo perdido.
- **Límites legales (importante).** Colmena es un proyecto original. No copies ni adaptes código, textos, logos, nombres ni
  diseño de otros gestores de servidores, ni leas su código para «inspirarte». Las plantillas de terceros solo entran si
  su licencia lo permite (MIT o Apache-2.0) y conservando su aviso de copyright; el código GPL/AGPL no se copia. No
  subas binarios de juegos. Detalle en [docs/LEGAL.md](docs/LEGAL.md). Tus contribuciones se publican bajo la licencia
  MIT del proyecto.

## Preparar el entorno

Necesitas **Go** (la versión de `go.mod`) y, para la interfaz, **Node 20.19 o superior** (se prueba con Node 24).

```sh
git clone https://github.com/skulls562/colmena && cd colmena
go build ./...                       # compila todo
go run ./cmd/colmena serve             # abre http://127.0.0.1:8420 (datos en la carpeta habitual del sistema)
go run ./cmd/colmena serve --data ./data   # o con una carpeta de datos propia (está en .gitignore)
```

Interfaz web (SvelteKit + Svelte 5 + TypeScript):

```sh
cd web
npm ci
npm run dev:mock     # interfaz con un servidor simulado, sin backend
npm run dev          # interfaz contra un Colmena real en 127.0.0.1:8420
npm run build        # genera web/build, que Go incrusta
```

Más detalle en [web/README.md](web/README.md).

## Estructura

| Carpeta | Qué hay |
|---|---|
| `cmd/colmena` | El ejecutable: órdenes `serve`, `init` y `version` |
| `internal/` | La lógica: `api`, `app`, `auth`, `instance`, `isolate`, `template`, `install`, `console`, `store`, `files`, `backup`, `task`, `safepath`, `netguard`... Cada paquete explica su propósito en el comentario de su primera línea |
| `templates/` | Plantillas oficiales de juego (se incrustan en el ejecutable) |
| `web/` | La interfaz |
| `docs/` | Documentación |
| `scripts/` | Compilación y comprobaciones |
| `packaging/` | Instalador de Windows, scripts y paquetes de Linux |

## Probar antes de enviar

```sh
go vet ./...
go test ./...
go test -race ./...          # en la CI también se ejecuta; necesita un compilador de C
(cd web && npm run check && npm test)
```

Si tocas los scripts:

```sh
shellcheck scripts/*.sh packaging/linux/*.sh packaging/linux/scripts/*.sh   # si lo tienes instalado; si no, bash -n
pwsh scripts/check-scripts.ps1                                              # o: powershell -File scripts\check-scripts.ps1
```

Los `.ps1` con tildes se guardan como **UTF-8 con BOM** (Windows PowerShell 5.1 los lee mal sin él): el comprobador te lo
dice. El instalador de Windows (`packaging/windows/colmena.iss`) necesita [Inno Setup 6](https://jrsoftware.org/isdl.php)
para compilarse: `scripts\build.ps1 -Instalador`.

La CI (`.github/workflows/ci.yml`) ejecuta todo esto en Linux y Windows, además de `govulncheck`.

## Estilo

- **Go:** `gofmt`, errores explícitos (`fmt.Errorf("...: %w", err)`), sin abstracciones «por si acaso». Los mensajes que ve
  el usuario van en español, claros y sin jerga.
- **Seguridad primero:** los valores del usuario nunca van a un shell; las rutas pasan por `safepath` y `os.Root`; las
  peticiones a direcciones elegidas por el usuario pasan por `netguard`. Si añades algo que toca esto, añade pruebas.
- **Pruebas:** cada fallo corregido y cada función nueva lleva su prueba. La interfaz separa la lógica sin DOM (probada
  con Vitest) de los componentes.
- **Interfaz:** sigue [docs/DISENO.md](docs/DISENO.md); todo texto va en `web/src/lib/i18n/` (el español es el idioma
  base).
- **Commits:** mensajes cortos con prefijo (`feat:`, `fix:`, `docs:`, `chore:`, `test:`, `refactor:`), en español o inglés,
  que expliquen el porqué. Una idea por commit.
- **Documentos:** en español, directos. Si cambias un comportamiento, actualiza el documento que lo describe y el
  [CHANGELOG](CHANGELOG.md) (sección «Sin publicar»).

## Escribir una plantilla de juego

Es la contribución más útil. Lee [docs/PLANTILLAS.md](docs/PLANTILLAS.md), copia `templates/testgame.yaml`, pruébala
(Colmena te dice qué campo falla) y abre un pull request con el archivo en `templates/`. Pide siempre la huella SHA-256 real
de lo que descarga, y no incluyas binarios.

## Enviar tu cambio

1. Haz un *fork* y crea una rama desde `main` (`fix/consola-vacia`, `docs/proxy`...).
2. Haz cambios pequeños y enfocados; prueba como se indica arriba.
3. Abre el *pull request* y rellena la plantilla: qué cambia, por qué y cómo lo probaste.
4. Responderemos con comentarios; es normal pedir ajustes. La CI debe pasar en verde.

## Publicar una versión (para quien mantiene el proyecto)

1. Mueve lo de «Sin publicar» del CHANGELOG a `## [X.Y.Z] - AAAA-MM-DD`.
2. Crea y sube la etiqueta: `git tag vX.Y.Z && git push origin vX.Y.Z`.
3. El flujo `release.yml` prueba, compila, genera `SHA256SUMS` y crea una release **en borrador**. Descarga los archivos,
   compruébalos (`sha256sum -c SHA256SUMS`), mira que esté la firma `SHA256SUMS.minisig2` ([docs/FIRMA.md](docs/FIRMA.md)), prueba el instalador y solo entonces pulsa *Publish release*.
