# Licencias de terceros

Colmena es MIT ([LICENSE](LICENSE)). Usa las bibliotecas y recursos de abajo, que se enlazan en los ejecutables o se incluyen en la
interfaz. **Ninguna es GPL ni AGPL**; todas son compatibles con distribuir Colmena bajo MIT. Los textos completos de cada licencia
están en el repositorio de cada proyecto (y en su carpeta del módulo de Go o del paquete de npm). Esta lista se revisó para la versión
`0.1.0-alpha`; se puede regenerar con `go list -deps -f '{{with .Module}}{{.Path}} {{.Version}}{{end}}' ./cmd/...` y con las
licencias de `web/node_modules`.

## rclone (se baja aparte, solo para las copias en la nube)

No va dentro de Colmena: se descarga de su publicación oficial (versión fijada en `internal/cloud/rclone.go`, con su huella
SHA-256) la primera vez que se usan las copias en la nube. Licencia MIT, © Nick Craig-Wood. <https://rclone.org>

## Go (en los ejecutables `colmena`, `colmena-relay` y `colmena-app`)

| Módulo | Versión | Licencia | Dónde |
|---|---|---|---|
| aead.dev/minisign | v0.4.0 | MIT | https://codeberg.org/aead/minisign |
| github.com/coder/websocket | v1.8.17 | ISC | https://github.com/coder/websocket |
| github.com/dustin/go-humanize | v1.1.0 | MIT | https://github.com/dustin/go-humanize |
| github.com/hashicorp/yamux | v0.1.2 | **MPL-2.0** | https://github.com/hashicorp/yamux |
| github.com/klauspost/compress | v1.21.0 | BSD-3-Clause (con partes de Go) | https://github.com/klauspost/compress |
| github.com/mattn/go-isatty | v0.0.24 | MIT | https://github.com/mattn/go-isatty |
| github.com/ncruces/go-strftime | v1.1.0 | MIT | https://github.com/ncruces/go-strftime |
| github.com/pires/go-proxyproto | v0.16.0 | Apache-2.0 | https://github.com/pires/go-proxyproto |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause | https://github.com/remyoudompheng/bigfft |
| github.com/wailsapp/go-webview2 (solo `colmena-app`) | v1.0.23 | MIT (© 2020 John Chadwick, partes © 2017 Serge Zaitsev); su cargador, ISC (© 2020 John Chadwick, © 2022 Wails Project Developers) | https://github.com/wailsapp/go-webview2 |
| go.yaml.in/yaml/v3 | v3.0.6 | MIT y Apache-2.0 | https://github.com/yaml/go-yaml |
| golang.org/x/crypto | v0.62.0 | BSD-3-Clause | https://github.com/golang/crypto |
| golang.org/x/mod | v0.44.0 | BSD-3-Clause | https://github.com/golang/mod |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause | https://github.com/golang/sys |
| golang.org/x/term | v0.49.0 | BSD-3-Clause | https://github.com/golang/term |
| golang.org/x/time | v0.16.0 | BSD-3-Clause | https://github.com/golang/time |
| modernc.org/libc | v1.80.1 | BSD-3-Clause | https://gitlab.com/cznic/libc |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause | https://gitlab.com/cznic/mathutil |
| modernc.org/memory | v1.12.1 | BSD-3-Clause | https://gitlab.com/cznic/memory |
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause (el SQLite que lleva es de dominio público) | https://gitlab.com/cznic/sqlite |

### Sobre yamux (MPL-2.0)

`github.com/hashicorp/yamux` se usa **sin modificar**, como biblioteca, en el túnel opcional. La MPL-2.0 es una licencia de copyleft
**por archivo**: no afecta al resto de Colmena, que sigue siendo MIT. Su código fuente está disponible en
<https://github.com/hashicorp/yamux> (versión `v0.1.2`) y su licencia en <https://www.mozilla.org/MPL/2.0/>. Si algún día se
modificara, esos archivos modificados tendrían que publicarse bajo la MPL-2.0.

## Interfaz web (SvelteKit; va dentro del ejecutable)

| Paquete | Versión | Licencia |
|---|---|---|
| svelte y @sveltejs/kit (código que acompaña a la interfaz) | 5.63 / 3.7 | MIT |
| phosphor-svelte (iconos «Phosphor») | 3.1.1 | MIT |
| qrcode-generator | 2.0.4 | MIT |
| @fontsource/jersey-15 (tipografía Jersey 15) | 6.0.0 | SIL OFL 1.1 |
| @fontsource-variable/figtree (tipografía Figtree) | 6.0.0 | SIL OFL 1.1 |
| @fontsource-variable/geist-mono (tipografía Geist Mono) | 5.3.1 | SIL OFL 1.1 |

Las demás dependencias de `web/` (Vite, Vitest, TypeScript, svelte-check, axe-core, jsqr…) son **solo de desarrollo y pruebas**:
no se distribuyen. Sus licencias son MIT, Apache-2.0, ISC, BSD-3-Clause y MPL-2.0 (axe-core y lightningcss, sin modificar). No hay
GPL ni AGPL en ningún árbol de dependencias.

## Fuentes, iconos y gráficos

- **Jersey 15** (títulos y botones): SIL Open Font License 1.1, a través de Fontsource (`@fontsource/jersey-15`).
- **Figtree** (texto de la interfaz): SIL Open Font License 1.1, a través de Fontsource (`@fontsource-variable/figtree`).
- **Geist Mono** (Vercel; datos, registros y direcciones): SIL Open Font License 1.1, a través de Fontsource (`@fontsource-variable/geist-mono`).
- **Young Serif** (The Young Serif Project Authors, <https://github.com/noirblancrouge/YoungSerif>): SIL Open Font License 1.1. Las letras
  del logotipo salen de esta fuente convertida a contornos y modificada; **no se distribuye ningún archivo de la fuente**. El texto
  de la licencia está en [assets/brand/OFL-YoungSerif.txt](assets/brand/OFL-YoungSerif.txt).
- **Iconos de la interfaz:** Phosphor Icons, MIT, a través de `phosphor-svelte`.
- **Texturas de bloque (`web/static/arte/pp/`):** «Pixel-Perfection», de Hugh «XSSheep» Rutland y colaboradores (Toby109tt,
  tacotexmex, devurandom), <https://github.com/minetest-texture-packs/Pixel-Perfection>, **CC BY-SA 4.0**
  (<https://creativecommons.org/licenses/by-sa/4.0/>), texto y cambios en [web/static/arte/pp/LICENSE.txt](web/static/arte/pp/LICENSE.txt).
  **No es la MIT del código:** pide atribución y compartir las obras derivadas con la misma licencia. Lo mismo vale para el
  bloque `cesped.png`, compuesto a partir de ellas. Detalle en
  [web/static/arte/CREDITOS.md](web/static/arte/CREDITOS.md).
- **Abejas (`web/static/bees/buzzy-bees.png`):** «Buzzy Bees», de sovietshnuckums, <https://sovietshnuckums.itch.io/buzzy-bees>,
  «Royalty Free». **No está cubierto por la licencia MIT** del código.
- **Mojang:** el repositorio y los ejecutables no llevan ninguna textura, logotipo ni arte de Mojang o Minecraft. 
  la dueña del equipo puede pedir que su servidor descargue las originales para su propio uso, bajo el EULA de Mojang; no se
  redistribuyen.
- **Marca de Colmena** (icono de colmena de cubos, `assets/brand/` y `web/static/`; logotipo «Paja»): original del proyecto, MIT.

## No se incluye ni se redistribuye

Java (Eclipse Temurin), el servidor de Minecraft, Paper, Fabric, Forge, NeoForge, plugins, mods y modpacks **no forman parte de
Colmena**: cada equipo los descarga de su fuente oficial con sus propias licencias y condiciones (ver [docs/LEGAL.md](docs/LEGAL.md)).
