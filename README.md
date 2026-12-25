<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="assets/brand/colmena-horizontal-claro.svg"><img src="assets/brand/colmena-horizontal.svg" alt="Colmena" height="72"></picture></p>

# Colmena

Gestor de servidores de juegos, **100 % gratuito y de código abierto** (MIT). Un solo programa para Windows y Linux (macOS,
experimental): crea servidores, mira su consola en vivo, gestiona sus archivos, haz copias de seguridad y prográmalas, todo
desde una interfaz web. Su primer juego es **Minecraft Java**.

> **Estado: beta (v0.1.0-beta.2).** Ya se puede usar para tus propios servidores de Minecraft Java y para probar con amigos,
> pero sigue siendo una beta: pasó una revisión de seguridad completa y se ha probado a mano en Windows y en un Ubuntu de casa,
> con un jugador real en la red de casa, y **todavía no por internet ni en un VPS**. Mira la tabla de abajo y no lo pongas a cargo de un servidor
> importante sin copias de seguridad.

![Biblioteca de instancias](docs/img/biblioteca.png)

## Gratis, de verdad

- **Sin cuentas, sin suscripciones, sin funciones bloqueadas, sin telemetría.** Ningún camino principal te pide pagar un VPS,
  un dominio ni un servicio.
- **La IA es opcional y viene apagada.** Si quieres un asistente, conectas tu propia clave (compatible con OpenAI, o Anthropic)
  o un Ollama local; sin él, todo lo demás funciona igual y Colmena no hace ninguna llamada a ningún servicio de IA.
- **CurseForge solo con tu propia clave**, gratuita. Colmena no trae ninguna (ver [más abajo](#cómo-conseguir-tu-clave-de-curseforge)).
  Modrinth y Hangar no necesitan nada.

## Qué funciona y qué no (beta)

| Área | Estado |
|---|---|
| Instancias, consola en vivo, archivos con papelera | Funciona |
| Copias de seguridad (crear, comprobar, restaurar) y tareas programadas | Funciona |
| Cuentas con roles, verificación en dos pasos (2FA/TOTP), auditoría | Funciona |
| **Minecraft Java**: Vanilla, Paper y similares, Fabric, Forge, NeoForge; plugins, mods y modpacks (Modrinth, Hangar, CurseForge con tu clave) | Funciona; Paper y un modpack Forge de CurseForge probados en Ubuntu, con un jugador real en la red de casa |
| Doctor de errores, jugadores y acciones del servidor, portería (aprobar quién entra) | Funciona; portería probada en Ubuntu desde otro equipo |
| Mundos (subir, bajar, reiniciar por dimensión), reinicio con aviso, actualizaciones seguras con vuelta atrás, copia de pruebas, recetas, TPS y rendimiento (spark) | Funciona en pruebas locales y a mano |
| Interfaz en **español e inglés**; app instalable en el móvil (PWA, vista «Hoy») con avisos; los dos piden HTTPS de confianza | Funciona; avisos probados en Edge de escritorio; **sin probar en un iPhone ni un Android reales** |
| Asistente de IA (opcional, apagado de fábrica) | Funciona; probado con un Ollama local, sin uso real prolongado |
| Abrir el servidor a amigos por internet (IP pública + portería, Playit.gg, Tailscale/ZeroTier) | **Sin probar por internet** |
| Relay propio (`colmena-relay`, avanzado y opcional) | Escrito y probado con pruebas; **sin probar en un VPS** |
| Bedrock, mapa en vivo, avisos por Discord, exportar un servidor | **Llegan después** |
| Windows y Linux | Compilan y pasan las pruebas |
| macOS | **Experimental y sin ejecutar** en un Mac real; sin límites de RAM ni CPU, sin instalador |

Los ejecutables y el instalador **no están firmados**: Windows SmartScreen puede avisar.

## Instalación

```sh
# Linux (servidor con systemd): instala, verifica la huella SHA-256 y arranca el servicio
curl -fsSL https://github.com/skulls562/colmena/releases/latest/download/install.sh | sudo sh
```

- **Windows:** descarga `colmena-<versión>-windows-amd64-setup.exe` de la página de *Releases* y ábrelo (no hace falta ser
  administrador), o prueba la versión portable (`...-portable.zip` y doble clic en `Abrir-Colmena.cmd`). Colmena se abre en su propia
  ventana; al cerrarla, tus servidores siguen encendidos. Puedes elegir en qué carpeta o disco van.
- **Después:** en Linux, abre <http://127.0.0.1:8420> y crea tu administrador con el código de configuración inicial que Colmena
  muestra en su consola y guarda en `codigo-inicial.txt` (o usa `colmena init`).

Puedes descargar la beta de la página de *Releases*; si prefieres compilar desde el código (`scripts/build.sh` o `scripts/build.ps1`; hace falta
Go 1.27 y Node 24). Guía completa (portable, `.deb`/`.rpm`, red local, proxy con HTTPS): [docs/INSTALACION.md](docs/INSTALACION.md).

## Cómo abrir tu servidor a tus amigos, gratis

Por defecto Colmena y tus servidores solo se ven en tu equipo. Para que entren tus amigos, **sin pagar nada**:

1. **IP pública con reenvío de puerto + portería.** Si tu casa tiene IP pública, reenvía en el router el puerto del servidor
   (TCP `25565`) al equipo donde corre Colmena y activa la **portería**: solo entra quien apruebes tú. Detalle en
   [docs/RELAY.md](docs/RELAY.md#sin-túnel-ip-pública-y-reenvío-de-puerto). Tus amigos conocen la IP de tu casa.
2. **Playit.gg** (servicio externo y gratuito, sin tocar el router). **Se salta la portería**: Colmena no ve la dirección real
   de quien llega. Usa `online-mode=true` y la lista blanca de Minecraft. Receta y aviso en
   [docs/RELAY.md](docs/RELAY.md#playit-y-otros-túneles).
3. **Red privada con Tailscale o ZeroTier** (gratuitos): tú y tus amigos instaláis el programa y entráis con la dirección
   privada de tu equipo. Va bien para un grupo pequeño.
4. **Solo en tu casa:** la dirección de la red local, sin nada más.

**`colmena-relay` es avanzado y opcional**: un programa que solo tiene sentido si **ya tienes tu propio servidor** con dirección
pública. Colmena no ofrece ni exige ningún relay, VPS ni dominio. Guía: [docs/RELAY.md](docs/RELAY.md).

## Asistente de IA (opcional)

Está **desactivado por defecto** y en ese estado no se hace ninguna llamada de red a servicios de IA (hay una prueba que lo
comprueba). Un administrador puede encenderlo en *Administración → Asistente* conectando **su propia** clave (OpenAI-compatible
o Anthropic) o un **Ollama** local. Lo que se envía va redactado (se tapan IP, rutas y contraseñas) y el modelo solo escribe
texto y propuestas: nunca ejecuta nada por su cuenta.

## Cómo conseguir tu clave de CurseForge

CurseForge exige que cada persona use su clave de API personal, así que Colmena no incluye ninguna. Es gratuita:

1. Entra con tu cuenta en la consola de desarrolladores de **CurseForge for Studios**: <https://console.curseforge.com/>.
2. Ve a la sección **API keys** y copia tu clave.
3. En Colmena, abre **Administración → Contenido** y pégala.

La clave **queda cifrada en tu equipo** y nunca se incluye en el programa ni se vuelve a mostrar. Respeta los
[términos de CurseForge](https://www.curseforge.com/terms): su API tiene límites de uso, y algunos autores no permiten que
otras aplicaciones descarguen sus archivos («descarga manual»); Colmena lo respeta y te dice qué página abrir.

## Qué ofrece

- **Un instalador de un clic**, también en un PC de escritorio, y un servicio systemd endurecido en Linux.
- **Muchas instancias**, sin límites ni funciones bloqueadas.
- **Interfaz oscura y gráfica**, con modo simple y avanzado, consola en vivo con búsqueda y filtros, métricas y ajustes.
- **Un motor de plantillas genérico** en YAML: cómo se instala, arranca, vigila y apaga un juego
  ([docs/PLANTILLAS.md](docs/PLANTILLAS.md)).
- **Archivos, copias y tareas:** explorador con papelera, copias que se comprueban y se restauran con seguridad, tareas
  programadas por intervalo, reloj o sucesos del juego.
- **Seguro por defecto:** escucha solo en `127.0.0.1`, roles (visor, operador, administrador), 2FA, auditoría, límites de
  intentos, descargas con huella obligatoria y sin shell. Lo que el aislamiento hace y **no** hace, en
  [docs/SEGURIDAD.md](docs/SEGURIDAD.md).
- **Sin Docker obligatorio:** límites de RAM y CPU con Job Objects (Windows) y cgroups v2 (Linux). En Linux, cada juego
  corre confinado a su carpeta con Landlock; en Windows, no ([docs/SEGURIDAD.md](docs/SEGURIDAD.md#juegos-confinados-linux)).

| Resumen de un servidor de Minecraft | Consola con panel de acciones |
|---|---|
| ![Resumen](docs/img/resumen.png) | ![Consola](docs/img/consola.png) |

| Tienda de plugins y mods | Asistente | Ajustes de Administración |
|---|---|---|
| ![Tienda](docs/img/tienda.png) | ![Asistente](docs/img/asistente.png) | ![Contenido](docs/img/ajustes.png) |

*Las capturas muestran la interfaz con datos de ejemplo (modo maqueta): nombres, jugadores y direcciones inventados.*

## Documentos

- [docs/INSTALACION.md](docs/INSTALACION.md): instalar, primer arranque, red local, proxy, [actualizar](docs/INSTALACION.md#actualizar).
- [docs/FIRMA.md](docs/FIRMA.md): firmar las versiones (para quien mantiene el proyecto).
- [docs/SEGURIDAD.md](docs/SEGURIDAD.md): modelo de amenazas y aislamiento.
- [docs/RELAY.md](docs/RELAY.md): red gratuita sin relay y, para quien ya tiene su servidor, el relay propio.
- [docs/PLANTILLAS.md](docs/PLANTILLAS.md): cómo escribir una plantilla de juego.
- [docs/ARQUITECTURA.md](docs/ARQUITECTURA.md): cómo está pensado por dentro.
- [docs/API.md](docs/API.md): la API REST y la consola en vivo.
- [docs/DISENO.md](docs/DISENO.md): dirección visual y tokens.
- [docs/LEGAL.md](docs/LEGAL.md): límites legales.
- [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md): licencias de las dependencias.
- [CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md) · [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) ·
  [CHANGELOG.md](CHANGELOG.md)

## Licencia y límites legales

MIT. Ver [LICENSE](LICENSE) y [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md). Colmena es un proyecto original: no
contiene código, textos, logos ni diseño de ningún otro gestor de servidores.

**Colmena no está afiliado a Mojang ni a Microsoft.** Minecraft es una marca de Mojang Synergies AB. Colmena **nunca
redistribuye archivos de Mojang**: el servidor se descarga de la fuente oficial, en tu equipo, y **tú aceptas el
[EULA de Minecraft](https://aka.ms/MinecraftEULA)** antes de instalarlo. Los plugins, mods y modpacks son de sus autores y
cada uno trae su licencia. Paper, Fabric, Forge, NeoForge, Modrinth, Hangar y CurseForge son proyectos y servicios ajenos con
sus propias condiciones; sus marcas son de sus dueños. Detalle en [docs/LEGAL.md](docs/LEGAL.md).

*[Read this in English](README.en.md)*
