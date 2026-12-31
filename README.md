<div align="center">

<picture><source media="(prefers-color-scheme: dark)" srcset="assets/brand/colmena-horizontal-claro.svg"><img src="assets/brand/colmena-horizontal.svg" alt="Colmena" height="88"></picture>

**Tu servidor de Minecraft Java en tu propio equipo, desde el navegador. Gratis y de código abierto.**

[![CI](https://github.com/skulls562/colmena/actions/workflows/ci.yml/badge.svg)](https://github.com/skulls562/colmena/actions/workflows/ci.yml)
[![Licencia MIT](https://img.shields.io/badge/licencia-MIT-blue)](LICENSE)
![Plataformas](https://img.shields.io/badge/plataformas-Windows%20%7C%20Linux-555)
![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Svelte 5](https://img.shields.io/badge/Svelte-5-FF3E00?logo=svelte&logoColor=white)

**Español** · [English](README.en.md)

[Funciones](#funciones) · [Instalación](#instalación) · [Invitar amigos](#invitar-a-tus-amigos) · [Documentos](#documentos) · [Contribuir](#contribuir)

<img src="docs/img/inicio.png" alt="Portada de Colmena con la escena navideña y varios servidores de Minecraft" width="900">

</div>

> [!NOTE]
> **Descarga Colmena 1.1** en [Releases](https://github.com/skulls562/colmena/releases/latest). Se ha probado a mano en Windows
> y en un Ubuntu de casa, con un jugador real en la red local, pero **no por internet ni en un VPS**. Haz copias de los mundos
> que te importen.

## Capturas

| | |
|---|---|
| **Lista de servidores**<br><img src="docs/img/lista.png" alt="Lista de servidores de Colmena" width="440"> | **Un servidor, resumen**<br><img src="docs/img/resumen.png" alt="Resumen de un servidor en Colmena" width="440"> |
| **Consola en vivo**<br><img src="docs/img/consola.png" alt="Consola en vivo de un servidor" width="440"> | **Jugadores**<br><img src="docs/img/jugadores.png" alt="Pestaña de jugadores de un servidor" width="440"> |
| **Plugins y mods**<br><img src="docs/img/contenido.png" alt="Tienda de plugins y mods de un servidor" width="440"> | **Hoy**<br><img src="docs/img/hoy.png" alt="La pantalla Hoy" width="440"> |

<p><img src="docs/img/movil-inicio.png" alt="Inicio en el celular" width="220"> <img src="docs/img/movil-resumen.png" alt="Un servidor en el celular" width="220"> <img src="docs/img/movil-hoy.png" alt="Hoy en el celular" width="220"></p>

## Funciones

| | |
|---|---|
| **Servidores** | Vanilla, Paper y similares, Fabric, Forge y NeoForge. Crear uno con pocas preguntas; los que quieras, sin límites |
| **Contenido** | Plugins, mods y modpacks de Modrinth, Hangar y CurseForge (con tu clave). De un modpack se instalan solo los mods de servidor |
| **Panel** | Consola en vivo, jugadores (con la skin de cada uno en *Jugadores*), permiso para entrar, archivos con papelera, medidores y gráficas de CPU, memoria y jugadores (1 h, 24 h y 7 días) |
| **Cuentas y compartir** | Cada cuenta crea sus servidores privados (ni la dueña del equipo los ve en el panel), los comparte eligiendo áreas y permisos y ve su propia auditoría. Entrada con usuario, correo o Google |
| **Tus datos y la nube** | Copias comprobadas y restaurables, tareas programadas, actualizaciones con vuelta atrás, mundos y copias cifradas en tu Google Drive, Dropbox u OneDrive (con tu clave de recuperación) |
| **En varios equipos** (en pruebas) | El mismo servidor en varios equipos tuyos a través de tu Google Drive, cifrado; solo se enciende en uno a la vez y nunca pisa un mundo |
| **Bot de Discord** (opcional) | Tu propio bot sin abrir puertos: `/panel` con estado, jugadores, direcciones, memoria, TPS y botones (fijable en un canal) y avisos por mensaje directo |
| **Jugar fuera de casa** | Playit integrado, Tailscale/ZeroTier, puerto abierto o relay propio (se compila desde el código) |
| **En el celular y sin estar pendiente** | Guía «Úsalo en el celular» con código QR, app instalable (PWA), encender cuando alguien intenta entrar y avisos en el navegador o por Discord |
| **Actualizaciones** | Comprobación de firma minisign y actualización desde el menú en Windows y en Linux (`.deb` e `install.sh`, con vuelta atrás automática) |
| **Aplicación de Windows** | Ventana propia e icono junto al reloj; la dueña del equipo elige en qué carpeta o disco van los servidores |
| **Ayuda** | Diagnóstico de errores en lenguaje llano, con botones para arreglarlos |
| **Idiomas** | Español; el inglés está en curso (la interfaz ya lo tiene, faltan algunos textos) |

Además:

- **Dormir, Despertar y Reiniciar:** botones por servidor; al dormir se guarda el mundo y se apaga, y al despertar vuelve a encenderse.
- **Reglas rápidas:** dificultad, PvP, inventario al morir, hora y clima, y un mensaje a todos, con su copia diaria.
- **Decorar el servidor:** mensaje (MOTD) con colores y estilos, icono y portada propia (sin ella, un color e icono por tipo).
- **Skins y texturas:** cabezas con la skin de cada jugador en *Jugadores* (apagable en *Administración → Conexiones*) y texturas originales opcionales del juego (incluidos los cubos de Jugadores, Copias y Archivos) en *Administración → Contenido*.
- **Tema navideño:** la portada del inicio se viste de Navidad; se activa, se desactiva o va sola según la fecha.

**Gratis de verdad:** sin cuentas obligatorias en la nube, suscripciones, funciones bloqueadas ni telemetría. Sin Docker.

<sub>Capturas del modo maqueta: nombres, jugadores y direcciones son inventados.</sub>

## Instalación

Descarga de la [última versión](https://github.com/skulls562/colmena/releases/latest):

| Tu equipo | Archivo | Cómo |
|---|---|---|
| Windows 10/11 (64 bits) | `colmena-<versión>-windows-amd64-setup.exe` | Ábrelo y sigue el asistente |
| Windows, sin instalar | `colmena-<versión>-windows-amd64-portable.zip` | Descomprímelo en tu carpeta de usuario y abre `Abrir-Colmena.cmd` |
| Ubuntu o Debian | `colmena_<versión>_amd64.deb` (o `arm64`) | `sudo apt install ./colmena_<versión>_amd64.deb` |
| Otros Linux | `colmena-linux-amd64` (o `arm64`) | `chmod +x colmena-linux-amd64 && ./colmena-linux-amd64 serve` (sin servicio automático) |

**macOS** está en beta desde la 1.3: pasa las pruebas automáticas, pero no se ha probado en un Mac real y no lleva firma de Apple ([cómo instalarlo](docs/INSTALACION.md)); puedes [compilar desde el código](docs/INSTALACION.md#compilar-desde-el-código).

**Primer arranque:** abre <http://127.0.0.1:8420> y crea la primera cuenta (la dueña del equipo) con un usuario y una contraseña, o con Google. Hazlo nada más
arrancar: no se pide ningún código, y hasta entonces el primero que llegue a la página se queda con el panel. Para actualizar,
«Buscar actualizaciones» al pie del menú (en Linux con `.deb` o `install.sh`, el paso a la 1.1.0 todavía es a mano con `sudo colmena update`; a partir de ahí se actualiza desde el menú). Red local, HTTPS, Google, Drive, Discord y más:
[docs/INSTALACION.md](docs/INSTALACION.md).

## Invitar a tus amigos

De fábrica, todo se ve solo en tu equipo. Elige una vía, todas gratis; en *Red y túnel* tienes la guía y en *Invitar* la
dirección lista para copiar. **Ninguna se ha probado todavía por internet.**

| Vía | Cuándo | Ojo |
|---|---|---|
| Red local | Juegan en tu casa | Nada que configurar fuera |
| [Playit.gg](https://playit.gg), con el botón *Conectar con Playit* | No puedes tocar el router | Se salta el permiso para entrar; aún sin probar con una cuenta real |
| Tailscale o ZeroTier | Grupo pequeño de confianza | Todos instalan el programa |
| Abrir el puerto `25565` + permiso para entrar | Tienes IP pública | Tus amigos conocen la IP de tu casa |

<details>
<summary><b>Playit, permiso para entrar y relay propio</b></summary>

- **Playit:** el botón lo tiene el dueño de cada servidor. Colmena baja el agente oficial (versión fija, huella comprobada), lo
  mantiene en marcha, te da el enlace para aprobarlo en **tu** cuenta y recoge la dirección. El túnel lo creas en playit.gg.
  Como Colmena no ve la dirección real de quien llega, usa `online-mode=true` y la lista blanca.
- **Pedir permiso para entrar:** solo entra quien apruebes, por nombre y dirección.
- **Relay propio** (`colmena-relay`): avanzado y opcional, solo si ya tienes un servidor con IP pública; se compila desde
  el código y no se ha probado en un VPS. Colmena no ofrece ninguno.

Guía completa: [docs/RELAY.md](docs/RELAY.md).

</details>

## Más detalles

<details>
<summary><b>Qué está probado y qué no</b></summary>

| Área | Estado |
|---|---|
| Servidores, consola, archivos, copias, tareas, cuentas con sus servidores, compartir y 2FA | Funciona |
| Paper y un modpack Forge de CurseForge | Probados en Ubuntu con un jugador real en la red local |
| Pedir permiso para entrar | Probada en Ubuntu desde otro equipo |
| Mundos, reinicio con aviso, actualizaciones, recetas, TPS, gráficas | Probado en local y a mano |
| Copias en Google Drive, bot de Discord (`/panel` y avisos), skins | Funcionan; sincronización entre equipos **en pruebas** |
| Avisos en el dispositivo | Probados en Edge de escritorio; **sin probar en iPhone, Android ni Firefox** |
| Instalador de Windows | **Sin probar** |
| Encender al conectarse, texturas originales | **Sin probar con un Minecraft real** |
| Playit, Tailscale, puerto abierto, relay | **Sin probar por internet** |
| Juegos confinados en Linux (Landlock) | **Sin probar con un Paper ni un Forge reales** |
| Bedrock, mapa en vivo, exportar un servidor | Llegan después |

Los ejecutables **no están firmados**: Windows SmartScreen puede avisar.

</details>

<details>
<summary><b>Seguridad</b></summary>

- Escucha solo en `127.0.0.1`; cada cuenta con sus servidores, que ni la dueña del equipo ve en el panel, y compartidos con quien elijas; 2FA, auditoría y límite de intentos.
- Descargas con huella comprobada y sin shell.
- RAM y CPU limitadas con Job Objects (Windows) y cgroups v2 (Linux). En Linux cada juego va confinado a su carpeta con
  Landlock; **en Windows no**.
- Un plugin es código: quien crea servidores o puede cambiar sus archivos debe ser de total confianza.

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
| [Relay y túneles](docs/RELAY.md) · [Bot compartido](docs/BOT-COMPARTIDO.md) | Cómo abrir tu servidor y un bot de Discord para varias Colmena |
| [Seguridad](docs/SEGURIDAD.md) · [Legal](docs/LEGAL.md) | Modelo de amenazas y límites |
| [Arquitectura](docs/ARQUITECTURA.md) · [API](docs/API.md) · [Plantillas](docs/PLANTILLAS.md) | Por dentro |
| [Diseño](docs/DISENO.md) · [Minecraft UI](docs/MINECRAFT-UI.md) · [Firma](docs/FIRMA.md) | Interfaz y publicación |
| [Cambios](CHANGELOG.md) | Qué trae cada versión |

## Contribuir

Se agradecen desde una errata hasta una plantilla de juego nueva. Lee [CONTRIBUTING.md](CONTRIBUTING.md) y el
[código de conducta](CODE_OF_CONDUCT.md). Para trabajar en la interfaz sin backend: `npm run dev:mock` en `web/`.

## Licencia y créditos

[MIT](LICENSE). Dependencias en [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md). La portada del inicio y las texturas de bloque salen
de [Pixel-Perfection](web/static/arte/CREDITOS.md), de XSSheep (CC BY-SA 4.0). Colmena es un proyecto original: no contiene
código, textos, logos ni diseño de otros gestores de servidores.

**Colmena no está afiliado a Mojang ni a Microsoft, ni es un producto oficial de Minecraft.** Minecraft es una marca de Mojang
Synergies AB. Colmena **nunca redistribuye archivos de Mojang**: se descargan de la fuente oficial en tu equipo y **tú aceptas
el [EULA de Minecraft](https://aka.ms/MinecraftEULA)**. Los plugins, mods y modpacks son de sus autores, con sus licencias; las
demás marcas y servicios citados son de sus dueños. Detalle en [docs/LEGAL.md](docs/LEGAL.md).
