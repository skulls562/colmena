# Registro de cambios

Todos los cambios importantes de Colmena se anotan aquí. El formato sigue
[Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) y el proyecto usa
[versionado semántico](https://semver.org/lang/es/). Mientras la versión sea `0.x`, cualquier cosa puede cambiar entre
versiones.

Al publicar una versión, la sección `## [Sin publicar]` se renombra a `## [X.Y.Z] - AAAA-MM-DD`: el flujo de release
usa esa sección como notas de la versión.

## [Sin publicar]

### Añadido
- **Mundos de Minecraft:** verlos por dimensiones, subirlos y bajarlos, empezar de nuevo un mundo o una dimensión, elegir la semilla y poner paquetes de datos; siempre con una copia antes de borrar.
- **Reinicio con aviso:** cuenta atrás en el chat o esperar a que no quede nadie, con cancelación, también como tarea programada (`smart_restart`).
- **TPS y MSPT** en el resumen, sin ensuciar la consola.
- La **comprobación previa** propone arreglos y mira la memoria libre, el mundo, los ajustes que ya no se leen y hasta dónde se llega.
- **Ficha para invitar** con los pasos y un texto listo para copiar.

### Arreglado
- En Windows, la comprobación previa no veía ocupado un puerto que otro programa tenía abierto solo por IPv4.

### Seguridad
- **La carpeta de datos se cierra a las demás cuentas del equipo.** En Windows heredaba los permisos de la carpeta de fuera: con la versión portable en `C:\` o `D:\`, otra cuenta del PC podía leer la clave de sesión o cambiar un servidor. Ahora solo entran la cuenta que ejecuta Colmena, SYSTEM y los administradores; en Linux y macOS se corrige el modo si la carpeta ya existía más abierta. Si no se puede (FAT32, exFAT, red, carpeta compartida con otras cosas), Colmena arranca y lo avisa. La portable conviene tenerla dentro de tu carpeta de usuario: `colmena.exe` no queda cubierto.

## [0.1.0-alpha] - 2026-12-25

Primera versión pública, en **alfa**: pensada para probarla. No se ha probado con jugadores reales ni en un VPS.

### Gratis y opcional
- Todo es gratuito: ningún camino principal exige pagar un VPS, un dominio ni un servicio. Opciones gratuitas para abrir el servidor: IP pública con reenvío de puerto y portería, Playit.gg (externo; se salta la portería) y redes privadas con Tailscale o ZeroTier.
- El **relay propio** (`colmena-relay`) es avanzado y opcional, solo para quien ya tiene su servidor. Colmena no ofrece ni exige ninguno.
- El **asistente de IA** viene apagado y no hace llamadas de red mientras lo esté (con prueba). Cada persona conecta su propia clave o un Ollama local.
- **Clave de CurseForge** personal en *Administración → Contenido* (cifrada en el equipo; nunca incluida en el programa), con aviso y enlace en la tienda cuando falta.
- `THIRD_PARTY_LICENSES.md` con las licencias de las dependencias; README en español e inglés con la tabla de lo que funciona y lo que no.

### Cambiado
- El producto pasa a llamarse **Colmena** (antes «Brasa», nombre de trabajo): binario `colmena`, módulo `github.com/skulls562/colmena`, variables `COLMENA_*`, carpetas de datos, servicio y usuario `colmena`. Estrena la marca «Paja» (`assets/brand/`), con favicon, iconos de la PWA y de los instaladores. Quien ya tuviera datos en la carpeta de «Brasa» debe moverlos a la nueva.

### Añadido
- **Portería de Minecraft:** modo de acceso por servidor (abierto, lista blanca o portería). Con la portería solo entra quien apruebes, por nombre y dirección; los demás ven «Servidor privado» y su solicitud
  llega en vivo. Historial de visitas e invitaciones de un solo uso, que recomiendan pero no aprueban.
- **Túnel propio:** publicar un servidor de Minecraft Java sin abrir puertos, con un relay que instala cada quien en su propio servidor, **opcional y avanzado** (`colmena-relay`, con instalador para Linux). Guía en `docs/RELAY.md`.
- **Plugins, mods y modpacks de Minecraft:** buscar e instalar desde Modrinth, Hangar y CurseForge (con la clave de cada uno) con sus dependencias, subir los propios, actualizar todo con
  vista previa, deshacer el último cambio y revisar qué falla (duplicados, solo de cliente, dependencias que faltan, para otro servidor). Crear un servidor a partir de un modpack, viendo antes
  lo que trae.
- Programa único `colmena` para Windows y Linux con interfaz web incrustada (SvelteKit), API REST y consola en vivo por
  WebSocket.
- Motor de plantillas YAML: variables tipadas, puertos, límites, arranque por sistema, patrones de consola, parada limpia,
  pasos de instalación (descarga con SHA-256 obligatorio, zip seguro, archivos de configuración), comandos permitidos
  para tareas programadas y reglas de copia.
- Ciclo de vida de instancias con parada limpia, reintentos tras una caída y reserva de puertos.
- Aislamiento de procesos: Job Objects en Windows y grupos de procesos con cgroups v2 en Linux (límites de RAM y CPU);
  en macOS, grupos de procesos sin límites.
- Cuentas con roles (visor, operador, administrador), contraseñas con Argon2id, sesiones firmadas, límite de intentos y
  registro de auditoría. Creación del administrador desde la web con un código de configuración inicial (se muestra en
  la consola y se guarda en `codigo-inicial.txt`) o con `colmena init`, y restablecer contraseña con `colmena init --reset`.
- Explorador de archivos de la instancia con papelera y archivos comprimidos seguros.
- Copias de seguridad (crear, comprobar, restaurar de forma segura ante cortes, fijar y retención) y tareas programadas
  por intervalo, reloj o sucesos del juego, con avisos por webhook.
- Verificación en dos pasos (TOTP) con códigos de recuperación, exigible por rol.
- Servidor de prueba incluido (`testgame`) para probar Colmena sin descargar ningún juego.
- Distribución: instalador de Windows (Inno Setup) con inicio opcional como tarea programada y regla de Firewall solo si se
  pide; versión portable en zip; `install.ps1`/`uninstall.ps1`; `install.sh`/`uninstall.sh` para Linux con verificación
  SHA-256 y unidad systemd endurecida; paquetes `.deb` y `.rpm` (nfpm); `SHA256SUMS` en cada release.
- Scripts `scripts/build.sh` y `scripts/build.ps1` para compilar todo `dist/`; flujos de GitHub Actions de CI y de release
  (la release queda en borrador hasta que una persona la publique).
- Documentación: instalación, seguridad, plantillas, arquitectura, API, guía de contribución, política de seguridad y
  código de conducta.

### Seguridad
- Crear administradores, cambiar roles, cambiar la contraseña de otra cuenta y restablecer el segundo factor de otro
  usuario piden la contraseña actual de quien actúa y, si su cuenta tiene verificación en dos pasos, un código
  (`admin_password` y `admin_code`, ver `docs/API.md`).
- Escucha solo en `127.0.0.1` por defecto; defensa frente a CSRF y DNS rebinding (comprobación de `Host` y `Origin`,
  cookie `SameSite=Strict`, CSP estricta); descargas solo por HTTPS con protección SSRF; rutas validadas con `os.Root`.

### Limitaciones conocidas
- macOS compila, pero es experimental: el aislamiento solo agrupa y cierra el árbol de procesos, sin límites de RAM ni
  CPU, y no se ha probado en un Mac real. No hay instalador ni paquetes para ese sistema.
- Los ejecutables y el instalador no van firmados; Windows SmartScreen puede avisar.
- En Windows, Colmena se inicia al abrir sesión (tarea programada), no como servicio de Windows.
- No hay usuario por instancia en Linux: todas las instancias comparten el usuario `colmena`. Ver `docs/SEGURIDAD.md`.
