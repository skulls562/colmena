<div align="center">

<picture><source media="(prefers-color-scheme: dark)" srcset="assets/brand/colmena-horizontal-claro.svg"><img src="assets/brand/colmena-horizontal.svg" alt="Colmena" height="88"></picture>

**Tu servidor de Minecraft Java en tu propio equipo, desde el navegador. Gratis y de código abierto.**

[![CI](https://github.com/skulls562/colmena/actions/workflows/ci.yml/badge.svg)](https://github.com/skulls562/colmena/actions/workflows/ci.yml)
[![Licencia MIT](https://img.shields.io/badge/licencia-MIT-blue)](LICENSE)
![Plataformas](https://img.shields.io/badge/plataformas-Windows%20%7C%20Linux%20%7C%20macOS%20experimental-555)
![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Svelte 5](https://img.shields.io/badge/Svelte-5-FF3E00?logo=svelte&logoColor=white)

**Español** · [English](README.en.md)

[Funciones](#funciones) · [Instalación](#instalación) · [Invitar amigos](#invitar-a-tus-amigos) · [Documentos](#documentos) · [Contribuir](#contribuir)

<img src="docs/img/inicio.png" alt="Portada de Colmena con la escena navideña y varios servidores de Minecraft" width="900">

</div>

> [!IMPORTANT]
> **La versión 1.0 aún no está publicada**, y todavía no hay descargas: hoy Colmena es una **beta** que se compila desde el
> código. Se ha probado a mano en Windows y en un Ubuntu de casa, con un jugador real en la red local, pero **no por internet
> ni en un VPS**. No le confíes un mundo importante sin copias de seguridad.

## Capturas

| | |
|---|---|
| **Lista de servidores**<br><img src="docs/img/lista.png" alt="Lista de servidores de Colmena" width="440"> | **Un servidor, resumen**<br><img src="docs/img/resumen.png" alt="Resumen de un servidor en Colmena" width="440"> |
| **Consola en vivo**<br><img src="docs/img/consola.png" alt="Consola en vivo de un servidor" width="440"> | **Jugadores**<br><img src="docs/img/jugadores.png" alt="Pestaña de jugadores de un servidor" width="440"> |
| **Plugins y mods**<br><img src="docs/img/contenido.png" alt="Tienda de plugins y mods de un servidor" width="440"> | |

## Funciones

| | |
|---|---|
| **Servidores** | Vanilla, Paper y similares, Fabric, Forge y NeoForge. Crear uno con pocas preguntas; los que quieras, sin límites |
| **Contenido** | Plugins, mods y modpacks de Modrinth, Hangar y CurseForge (con tu clave). De un modpack se instalan solo los mods de servidor |
| **Panel** | Consola en vivo, jugadores y portería, archivos con papelera, medidores de CPU, memoria, disco y jugadores |
| **Seguridad de tus datos** | Copias comprobadas y restaurables, tareas programadas, actualizaciones con vuelta atrás, gestión de mundos |
| **Jugar fuera de casa** | Playit integrado, Tailscale/ZeroTier, puerto abierto o relay propio |
| **Sin estar pendiente** | Encender cuando alguien intenta entrar, avisos si algo se cae, app instalable en el móvil (PWA) |
| **Aplicación de Windows** | Ventana propia e icono junto al reloj; tú eliges en qué carpeta o disco van los servidores |
| **Ayuda** | Diagnóstico de errores en lenguaje llano, con botones para arreglarlos |
| **Idiomas** | Español; el inglés está en curso (la interfaz ya lo tiene, faltan algunos textos) |

Además:

- **Dormir, Despertar y Reiniciar:** botones por servidor; al dormir se guarda el mundo y se apaga, y al despertar vuelve a encenderse.
- **Reglas rápidas:** dificultad, PvP, inventario al morir, hora y clima, y un mensaje a todos, con su copia diaria.
- **Decorar el servidor:** mensaje (MOTD) con colores y estilos, e icono para la lista de servidores.
- **Portada propia:** cada servidor puede tener su propia imagen de portada, desde *Decorar servidor*.
- **Tema navideño:** la portada se viste de Navidad; se activa, se desactiva o va sola según la fecha.

**Gratis de verdad:** sin cuentas en la nube, suscripciones, funciones bloqueadas ni telemetría. Sin Docker.

<sub>Capturas del modo maqueta: nombres, jugadores y direcciones son inventados.</sub>

## Instalación

Mientras no haya versión publicada, se compila desde el código. Necesitas [Git](https://git-scm.com),
[Go](https://go.dev/dl/) (la versión de `go.mod`, 1.27) y [Node](https://nodejs.org) 20.19 o superior (se prueba con 24).

```sh
git clone https://github.com/skulls562/colmena
cd colmena
cd web && npm ci && npm run build && cd ..
```

**Windows** (PowerShell, 10 u 11 de 64 bits):

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build.ps1
```

En `dist\` queda la versión portable (`...-portable.zip`): descomprímela dentro de tu carpeta de usuario y haz doble clic en
`Abrir-Colmena.cmd`. Con [Inno Setup 6](https://jrsoftware.org/isdl.php), añadir `-Instalador` genera además el instalador,
que **todavía no se ha probado**.

**Linux** (amd64 o arm64):

```sh
sh scripts/build.sh
./dist/colmena-linux-amd64 serve       # o colmena-linux-arm64
```

Para dejarlo como servicio systemd, `sh scripts/build.sh 0.1.0-dev --paquetes` genera `.deb` y `.rpm` (necesita
[nfpm](https://nfpm.goreleaser.com)).

**macOS:** compila, pero es **experimental y sin probar** en un Mac real; no limita RAM ni CPU y no tiene instalador.

**Primer arranque:** abre <http://127.0.0.1:8420> y crea tu administrador con el código inicial que Colmena muestra en su
consola y guarda en `codigo-inicial.txt` (o usa `colmena init`). Red local, HTTPS, proxy y actualización:
[docs/INSTALACION.md](docs/INSTALACION.md).

## Invitar a tus amigos

De fábrica, todo se ve solo en tu equipo. Elige una vía, todas gratis; en *Red y túnel* tienes la guía y en *Invitar* la
dirección lista para copiar. **Ninguna se ha probado todavía por internet.**

| Vía | Cuándo | Ojo |
|---|---|---|
| Red local | Juegan en tu casa | Nada que configurar fuera |
| [Playit.gg](https://playit.gg), con el botón *Conectar con Playit* | No puedes tocar el router | Se salta la portería; aún sin probar con una cuenta real |
| Tailscale o ZeroTier | Grupo pequeño de confianza | Todos instalan el programa |
| Abrir el puerto `25565` + portería | Tienes IP pública | Tus amigos conocen la IP de tu casa |

<details>
<summary><b>Playit, portería y relay propio</b></summary>

- **Playit:** el botón es solo para administradores. Colmena baja el agente oficial (versión fija, huella comprobada), lo
  mantiene en marcha, te da el enlace para aprobarlo en **tu** cuenta y recoge la dirección. El túnel lo creas en playit.gg.
  Como Colmena no ve la dirección real de quien llega, usa `online-mode=true` y la lista blanca.
- **Portería:** solo entra quien apruebes, por nombre y dirección.
- **Relay propio** (`colmena-relay`): avanzado y opcional, solo si ya tienes un servidor con IP pública; sin probar en un
  VPS. Colmena no ofrece ninguno.

Guía completa: [docs/RELAY.md](docs/RELAY.md).

</details>

## Más detalles

<details>
<summary><b>Qué está probado y qué no</b></summary>

| Área | Estado |
|---|---|
| Instancias, consola, archivos, copias, tareas, cuentas con roles y 2FA | Funciona |
| Paper y un modpack Forge de CurseForge | Probados en Ubuntu con un jugador real en la red local |
| Portería | Probada en Ubuntu desde otro equipo |
| Mundos, reinicio con aviso, actualizaciones, recetas, TPS | Probado en local y a mano |
| Avisos en el dispositivo | Probados en Edge de escritorio; **sin probar en iPhone, Android ni Firefox** |
| Instalador de Windows | **Sin probar** |
| Encender al conectarse, mapa de portada con mundos reales, texturas originales | **Sin probar con un Minecraft real** |
| Playit, Tailscale, puerto abierto, relay | **Sin probar por internet** |
| Juegos confinados en Linux (Landlock) | **Sin probar con un Paper ni un Forge reales** |
| Bedrock, mapa en vivo, avisos por Discord, exportar un servidor | Llegan después |

Los ejecutables **no están firmados**: Windows SmartScreen puede avisar.

</details>

<details>
<summary><b>Seguridad</b></summary>

- Escucha solo en `127.0.0.1`; roles (visor, operador, administrador), 2FA, auditoría y límite de intentos.
- Descargas con huella comprobada y sin shell.
- RAM y CPU limitadas con Job Objects (Windows) y cgroups v2 (Linux). En Linux cada juego va confinado a su carpeta con
  Landlock; **en Windows no**.
- Un plugin es código: un operador con permiso para instalarlos es de total confianza.

Qué protege y qué **no**: [docs/SEGURIDAD.md](docs/SEGURIDAD.md). Para reportar un fallo: [SECURITY.md](SECURITY.md).

</details>

<details>
<summary><b>Tu clave de CurseForge</b></summary>

CurseForge exige una clave personal; Colmena no incluye ninguna. Es gratuita: entra en
<https://console.curseforge.com/>, copia tu clave en **API keys** y pégala en **Administración → Contenido**. Queda cifrada en
tu equipo. Respeta los [términos de CurseForge](https://www.curseforge.com/terms); si un autor no permite la descarga por
terceros, Colmena te dice qué página abrir. Modrinth y Hangar no piden clave.

</details>

## Documentos

| Documento | Contenido |
|---|---|
| [Instalación](docs/INSTALACION.md) · [iPhone y avisos](docs/INSTALAR-IPHONE.md) | Primer arranque, red, HTTPS, actualizar, app en el móvil |
| [Relay y túneles](docs/RELAY.md) | Cómo abrir tu servidor |
| [Seguridad](docs/SEGURIDAD.md) · [Legal](docs/LEGAL.md) | Modelo de amenazas y límites |
| [Arquitectura](docs/ARQUITECTURA.md) · [API](docs/API.md) · [Plantillas](docs/PLANTILLAS.md) | Por dentro |
| [Diseño](docs/DISENO.md) · [Minecraft UI](docs/MINECRAFT-UI.md) · [Firma](docs/FIRMA.md) | Interfaz y publicación |
| [Cambios](CHANGELOG.md) | Qué trae cada versión |

## Contribuir

Se agradecen desde una errata hasta una plantilla de juego nueva. Lee [CONTRIBUTING.md](CONTRIBUTING.md) y el
[código de conducta](CODE_OF_CONDUCT.md). Para trabajar en la interfaz sin backend: `npm run dev:mock` en `web/`.

## Licencia y créditos

[MIT](LICENSE). Dependencias en [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md). Bloques y paisajes de la interfaz a partir
de [Pixel-Perfection](web/static/arte/CREDITOS.md), de XSSheep (CC BY-SA 4.0). Colmena es un proyecto original: no contiene
código, textos, logos ni diseño de otros gestores de servidores.

**Colmena no está afiliado a Mojang ni a Microsoft, ni es un producto oficial de Minecraft.** Minecraft es una marca de Mojang
Synergies AB. Colmena **nunca redistribuye archivos de Mojang**: se descargan de la fuente oficial en tu equipo y **tú aceptas
el [EULA de Minecraft](https://aka.ms/MinecraftEULA)**. Los plugins, mods y modpacks son de sus autores, con sus licencias; las
demás marcas y servicios citados son de sus dueños. Detalle en [docs/LEGAL.md](docs/LEGAL.md).
