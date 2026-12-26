# Registro de cambios

Todos los cambios importantes de Colmena se anotan aquí. El formato sigue
[Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) y el proyecto usa
[versionado semántico](https://semver.org/lang/es/). Mientras la versión sea `0.x`, cualquier cosa puede cambiar entre
versiones.

Al publicar una versión, la sección `## [Sin publicar]` se renombra con su número y fecha.

## [Sin publicar]

### Icono y aplicación de Windows
- **Icono nuevo de Colmena:** una colmena de cubos de madera, dibujo propio, con miel y abeja. En la app, los accesos, el instalador, la pestaña y el README.
- **La aplicación se comporta como un programa:** sin zoom, sin deslizar para ir atrás, sin atajos ni menú de navegador (copiar y pegar siguen) y sin rebote en los bordes. La barra de título sigue el tema de Windows aunque cambie con la app abierta. **Sin probar a mano en la ventana.**

### Quitado
- **El asistente de inteligencia artificial.** Colmena sale sin IA: fuera el chat y «Explicar con IA», sus propuestas, *Administración → Asistente* y el texto libre de «Ayúdame a armarlo», que ahora arma el plan solo con sus recetas (ya no ofrece la opción «Un modpack»: se elige al crear el servidor). Al actualizar se borran las conversaciones, los ajustes y la clave guardada del proveedor. Sus rutas de la API desaparecen; las de la guía pasan a `/api/minecraft/guide` y `/api/minecraft/plans`.

### Cambiado
- **La vista de cada servidor, más limpia.** El resumen ya no repite botones, dirección ni avisos; Ajustes muestra una línea por ajuste, lo avanzado va plegado y las explicaciones largas se abren con un «?».
- **Avisos cortos y con color.** Cada alerta es una línea con «Arreglar»; el detalle, el registro y «Descartar» van plegados. Medidores, estados y avisos usan los colores de los botones de encender, apagar, dormir y reiniciar.
- **La app no se arrastra con el touchpad** y la marca y el icono de la pestaña son ahora la colmena.

### Añadido
- **Pie del menú:** enlace al GitHub del autor y, para administradores, la versión con «Buscar actualizaciones». En Windows se puede instalar desde ahí (pide la contraseña, comprueba firma y huella; después hay que reiniciar); en Linux muestra la orden y la descarga. En pantallas estrechas está en *Mi cuenta*. **Sin probar con una versión publicada.**
- **Portada nueva.** Escena de bloques por capas con el rótulo «COLMENA · by skulls». Del 1 de diciembre al 6 de enero es de noche, con nieve y luces; un botón «Navidad» la enciende o la apaga a mano. Los accesos llevan iconos propios: cabeza, cofre, mesa de trabajo y estantería. Debajo, la lista de servidores con sus botones (encender, dormir, reiniciar), versión, jugadores y dirección, y una sola barra para buscar y filtrar; los medidores quedan dentro de cada servidor.
- **Dar cualquier objeto.** Buscador con todos los de la versión de tu servidor (nombre en español, inglés o id), o el id de un mod a mano. La lista sale de los archivos de idioma que se bajan de Mojang la primera vez; no van en Colmena. **Sin probar con una descarga real.**
- **Reglas rápidas** en el resumen: dificultad, PvP, conservar inventario, hora, clima, mensaje a todos y copia automática diaria. **Copiar invitación** para WhatsApp o Discord.
- **Decorar servidor** (mensaje con colores y vista previa, icono, paquete de recursos) y **portada propia** por instancia.
- **Úsalo en el celular** y **Jugar fuera de casa (Playit)** a la vista. La consola sigue sola hasta abajo y los comandos fáciles tienen su pestaña.
- **Descargar el mundo con el servidor encendido** (deja de guardar un momento). **Sin probar con un Minecraft real.**
- Color por función en *Apagar*, *Reiniciar* y *Dormir*; los ajustes técnicos, en *Avanzado*.
- **Dormir y despertar con un botón.** Junto a *Encender/Apagar* están *Dormir* o *Despertar*, *Reiniciar* y, en «más», *Forzar*. Un servidor dormido se ve distinto de uno detenido, y quien no puede despertarlo lo lee en Minecraft.
- **Pedir permiso para entrar, a un interruptor.** En el resumen y en *Jugadores* de cada servidor; al crear, la respuesta *Entra cualquiera que tenga la dirección*.
- **Que entren desde tu red (Windows).** El instalador crea la regla del Firewall para los puertos de juego (un permiso de administrador); si no, la aplicación lo pide al encender el primer servidor y deja un botón para reintentar. El desinstalador la quita. **Sin probar aún con otro equipo.**
- El **servidor de prueba** ya no aparece al crear (para desarrollar: `COLMENA_DEV=1`).
- **Medidores circulares en vivo.** Procesador, memoria, disco y jugadores de cada servidor (en su pantalla) y del equipo entero (en la principal). Avisan con color y texto al acercarse al límite.
- **Conectar con Playit.** Un botón por servidor (solo administradores): Colmena baja el agente oficial de Playit (versión fija, huella comprobada), lo mantiene en marcha aislado como a un juego, enseña el enlace para aprobarlo en tu cuenta y recoge la dirección del túnel para copiarla e *Invitar*. La clave se guarda cifrada. El túnel se crea en playit.gg y **sigue saltándose la portería**. **Sin probar aún con una cuenta real de Playit.**
- **Aplicación de Windows.** Colmena se abre en su propia ventana, con icono en el menú Inicio y el escritorio; arranca sola lo que haga falta y pone el código de la primera vez. Al cerrarla, los servidores siguen y queda un icono junto al reloj para volver o salir (y, si quieres, apagarlo todo guardando los mundos). Solo enseña el panel: lo de fuera se abre en tu navegador. Si a Windows le falta WebView2, lo dice y usa el navegador. Desinstalar apaga Colmena en orden antes. **Sin probar aún en un equipo sin WebView2 ni con el instalador real**: [INSTALACION.md](docs/INSTALACION.md#la-aplicación-de-windows).
- **Elige dónde van tus servidores (Windows).** Al instalar o en *Administración → Carpetas*, la carpeta de los nuevos; al crear uno, la suya. En los *Ajustes* de cada servidor, *Abrir carpeta* y *Mover…*: copia, comprueba archivo por archivo y solo entonces borra la de antes; un apagón a mitad no pierde nada. Rechaza carpetas de Windows, personales, de OneDrive, de red, de otros servidores o con cosas dentro, y las cierra a las demás cuentas. El desinstalador nunca las borra. También `colmena folder --set`: [INSTALACION.md](docs/INSTALACION.md#elegir-dónde-van-los-servidores-windows).
- **Texturas originales de Minecraft, apagadas por defecto.** En *Administración → Contenido*, aceptando el EULA de Mojang, tu servidor baja el juego oficial y usa sus texturas en bloques, cabeceras y mapas. Solo para tu uso: no van en Colmena. **Sin probar aún con una descarga real de Mojang.**
- **Mismo aspecto de lanzador en todo el panel.** El detalle de cada servidor tiene su mapa en la cabecera, el botón grande *Encender/Apagar* y la dirección con copiar; Administración, Cuenta, inicio de sesión y primera configuración usan el mismo paisaje, pestañas y paneles.
- **El mapa del mundo como portada.** En la lista, la cabecera y la barra lateral, cada servidor de Minecraft enseña una vista desde arriba de su mundo alrededor del punto de aparición, dibujada por Colmena. Se dibuja en segundo plano y se rehace con el servidor apagado o tras una copia. Sin mundo todavía, un paisaje de bloques. **Sin probar aún con un mundo generado por un Minecraft real.**
- **Icono nuevo.** La app instalada y los accesos directos usan el bloque de césped.
- **Encender cuando alguien intenta entrar, apagado por defecto.** En «Red y túnel», con el servidor apagado Colmena atiende su puerto, se ve como «dormido» y lo enciende cuando intenta entrar alguien aprobado en la portería o, sin ella, de la lista blanca u operador (un desconocido o un ping no encienden nada; como mucho 3 encendidos seguidos y luego uno cada 2 minutos). No enciende durante una copia o una actualización. También lo apaga tras los minutos sin jugadores que elijas (15; 0, nunca). Si pulsas *Apagar*, se queda detenido; solo *Dormir* y el apagado por inactividad lo dejan atento. **Sin probar aún con un Minecraft real.**
- **Si se cae, se ve arriba.** La explicación en llano y el botón *Arreglar* salen en lo alto del *Resumen* cuando el servidor se ha caído.
- **Crear un servidor con pocas preguntas.** Cuántos van a jugar, con mods, plugins o normal, supervivencia o creativo y quién puede entrar; Colmena elige software, versión, memoria y ajustes. Lo demás queda aparte, en *Opciones avanzadas*.
- **¿Correrá este modpack?** Antes de instalarlo, Colmena dice si correrá bien, justo o no en tu equipo y por qué, comparando la memoria que se le estima (según sus mods) y el disco que pide con lo que hay libre.
- **Jugar fuera de casa.** La guía de «Red y túnel» explica cómo compartir el equipo por Tailscale (y detecta su dirección) y cómo usar Playit.gg (y guardar la dirección que dé). El *Resumen* enseña junto a la de casa las direcciones que sirven desde fuera, listas para copiar, y la ficha de *Invitar* usa la del túnel, la de Playit o la de Tailscale cuando las hay. Colmena no crea cuentas. **Sin probar aún con un Tailscale ni un Playit reales.**
- **Añadir a alguien en un solo sitio.** En *Jugadores*, un nombre de Minecraft y su rol (jugador u operador) van a la lista blanca de una vez, con enlace a los usuarios del panel.

### Cambiado
- **«Abrir Colmena» ahora se llama «Colmena»** y abre la aplicación en vez del navegador; el script `abrir-colmena.ps1` desaparece. El instalador ofrece marcado el acceso directo del escritorio.
- **Arte nuevo.** Los bloques, paisajes e iconos salen ahora de las texturas libres «Pixel-Perfection» de XSSheep (CC BY-SA 4.0) en lugar de los dibujos anteriores.

### Arreglado
- En el móvil, las secciones de un servidor de Minecraft quedaban tapadas por la barra inferior.
- **El mapa de un mundo recién creado** ya no sale vacío cuando el terreno generado cae lejos del punto de aparición: se centra donde hay terreno, aunque sea poco.
- **Jugar fuera de casa:** guardar la dirección de Playit daba siempre error y la pantalla no enseñaba las de Tailscale ni Playit. Ahora solo se toma como Tailscale la red que de verdad lo es y está activa, y un puerto fuera de 1 a 65535 no se acepta.
- **Cancelar al añadir a un operador** ya no lo deja en la lista blanca.
- **«Cualquiera con la dirección» deja la lista blanca apagada al instalar**, también si cierras la página antes de que termine (desde Minecraft 26.3 venía encendida y vacía y no entraba nadie). Vale para los servidores que crees desde ahora; en los que ya tienes se apaga en *Jugadores*.
- **Modpack desde un archivo.** Al crear un servidor con modpack se puede subir un `.mrpack` o `.zip` propio, con avance de la subida y la misma revisión que los de tienda (solo administradores).
- **Las recetas enseñan su avance** mientras se aplican y avisan de cómo terminaron, como las actualizaciones.
- **Avisos en el teléfono y en el PC, apagados por defecto.** En *Cuenta*, cada usuario los activa en cada dispositivo y Colmena le avisa, aunque la tenga cerrada, si un servidor se cae, si alguien pide entrar en la portería o si falla una copia; solo de lo que su cuenta puede ver. Van cifrados y lo repetido se espacia. Piden HTTPS con un certificado de confianza (`tailscale serve`) y, en el iPhone, la app en la pantalla de inicio: [INSTALAR-IPHONE.md](docs/INSTALAR-IPHONE.md#avisos-en-el-teléfono). Probados con Edge en Windows. **Sin probar aún en un iPhone, un Android ni Firefox reales.**
- **HTTPS propio, apagado por defecto.** `--https` cifra el panel con un certificado que Colmena crea en la carpeta de datos, renueva sola y cuya huella SHA-256 enseña al arrancar; `--tls-cert` y `--tls-key` usan uno tuyo y lo recargan cuando cambia. Pensado para la red local y Tailscale, sin proxy. «Abrir Colmena» lo detecta e `install.ps1` tiene la opción `-Https`. El navegador avisa la primera vez, y el iPhone necesita un certificado de confianza (`tailscale serve`) para instalar la app: [INSTALACION.md](docs/INSTALACION.md#https-propio).
- **IP real de los jugadores con la portería, apagada por defecto.** En Paper, Purpur y Folia desde Minecraft 1.19, un interruptor en «Red y túnel» hace que el juego y sus plugins vean de dónde viene cada uno, entre directo o por el túnel, en vez de `127.0.0.1`. Colmena cambia sola la opción `proxy-protocol` de Paper y la devuelve al apagarlo. Vale al reiniciar el servidor. Con otro software no aparece. La comprobación previa avisa si esa opción venía puesta de antes. **Sin probar aún con un Paper real y jugadores de fuera.**
- **`colmena update` y aviso de versión nueva.** Una orden busca la última versión publicada, comprueba su firma y su huella, prueba que arranca y cambia el programa, también con Colmena abierta; si algo falla, vuelve la anterior. En Linux el cambio es de una vez: ni un apagón deja el equipo sin programa. Con el `.deb` o el `.rpm` deja el paquete ya comprobado y dice la orden de `apt` o `dnf`. *Administración* avisa cuando hay una nueva (pregunta a GitHub al abrirla; se apaga en *Seguridad*). Nada se instala solo. **No funciona hasta que las versiones salgan firmadas**; mientras, se niega y lo dice: [INSTALACION.md](docs/INSTALACION.md#actualizar). **Sin probar aún con una release real ni en Linux.**

### Seguridad
- **Juegos confinados en Linux.** Cada juego solo ve su carpeta y los programas del sistema: un plugin malicioso ya no puede leer `session.key`, `colmena.db`, las copias ni otras instancias. Usa Landlock, sin root ni nada que instalar, desde Linux 5.19 (completo desde 6.2). Si el núcleo no puede, el juego arranca con un aviso; en *Administración → Seguridad* se ve el estado y se puede exigir (apagado por defecto). **Al actualizar:** un mundo enlazado desde otro disco deja de abrirse, y una plantilla propia que guardaba en `HOME` estrena una casa vacía. Cómo arreglarlo, qué no cubre y cómo volver atrás (`--no-confine`): [SEGURIDAD.md](docs/SEGURIDAD.md#juegos-confinados-linux). En Windows y macOS no cambia nada. **Sin probar aún con un Paper ni un Forge reales.**
- **Permiso aparte para instalar contenido y cambiar archivos.** Un operador nuevo ya no puede subir plugins, mods, datapacks ni archivos, ni instalarlos: hay que marcárselo en «Usuarios», con la contraseña del administrador. **Los operadores que ya tenías lo conservan** y Colmena avisa a los administradores hasta que lo confirmen o lo quiten. API: `can_modify` en los usuarios, y `403` para quien no lo tenga.
- **Aviso si falta `--trust-proxy`.** Detrás de un proxy (Caddy, nginx, `tailscale serve`, Cloudflare Tunnel) y sin esa opción, 20 contraseñas malas de cualquiera dejaban a todos sin poder iniciar sesión. Ahora se avisa en el registro y a los administradores, y la guía del iPhone la incluye.
- **Cookie de sesión con el prefijo `__Host-` al entrar por HTTPS**, para que otro subdominio no pueda cambiarla por la suya. **Quien entre por HTTPS tendrá que iniciar sesión otra vez** al actualizar. Documentado que el navegador manda la cookie a todos los puertos de un mismo nombre.
- **La vista previa de un modpack avisa de lo que no viene de una tienda:** cuántos archivos bajan de GitHub o GitLab, con sus repositorios, y cuántos mods van dentro del propio pack.
- **Tope de procesos por servidor** (4096 contando hilos en Linux, 512 en Windows): un plugin que los lanza sin fin ya no agota el equipo.
- **Servicio de Linux más cerrado:** sin acceso a dispositivos (`PrivateDevices`), sin ver los procesos de otros usuarios (`ProtectProc`) y solo con las familias de red que usa (`RestrictAddressFamilies`).
- **Relay:** unas pocas direcciones ajenas ya no pueden llenar una cuenta ni impedir que tu Colmena se reconecte. El 30 % de los cupos se reserva a direcciones que ya jugaron o desde las que ya entró una Colmena; quien entra por primera vez dispone de 28 de los 40.
- **Las direcciones de los avisos (webhooks) se guardan cifradas.** Las que ya tenías se cifran solas la primera vez que arranca esta versión, y el archivo de la base de datos se reescribe para que no queden restos (con una base grande puede tardar unos segundos). Una versión anterior de Colmena no sabrá leerlas.
- **«Abrir Colmena» (Windows) comprueba quién escucha en el puerto** antes de abrir el navegador: si no es un Colmena de tu cuenta, lo dice y no lo abre, porque podría ser una página que imite la entrada.
- **Versiones firmadas con minisign**, si quien mantiene el proyecto pone su clave: `SHA256SUMS.minisig2`, con el número de versión dentro de lo firmado. Cómo hacerlo: [FIRMA.md](docs/FIRMA.md).
- **Publicación:** cada archivo de una release lleva una procedencia firmada (`gh attestation verify`) y el trabajo que firma no usa la caché de otros. Las acciones de GitHub y el compilador del instalador van fijados a una versión exacta, y los instaladores de Linux solo descargan por HTTPS, también si los redirigen.

### Corregido
- **«Abrir Colmena» y `Abrir-Colmena.cmd` no hacían nada** con Windows PowerShell 5.1: el script no encontraba su propia carpeta.

## [0.1.0-beta.2] - 2026-12-25

Probada en un Ubuntu de casa: instalación del `.deb`, servidor Paper, consola, copias con restauración, portería, asistente con Ollama local y un modpack Forge de CurseForge al que entró un jugador real desde la misma red. **Sigue sin probarse por internet, en un VPS ni en un iPhone.**

### Corregido
- **Modpacks: solo lo del servidor.** Los mods que son solo de cliente ya no se instalan ni se piden a mano; antes podían tumbar el servidor («invalid dist DEDICATED_SERVER»). Uno que otro necesita en el servidor sí se conserva. La vista previa los separa (cliente y servidor, solo servidor, solo cliente, sin dato) y la revisión guarda la lista de lo que se dejó fuera y por qué.
- **Modpacks de CurseForge:** si el autor publica un paquete para servidores, se usa ese; si no se puede, se sigue con el normal y se avisa.
- **Alerta de mod de cliente:** dice qué mod es, si el registro lo nombra, y lleva a la revisión.
- **Crear con modpack:** el asistente solo buscaba en Modrinth; ahora se elige Modrinth o CurseForge (con aviso y enlace si falta tu clave) y se ven las descargas manuales del pack.
- **Puerto al crear:** ya no se propone uno que esté usando otro programa del equipo (nueva ruta `GET /api/minecraft/ports/suggest`, solo administrador).
- **Crear servidor:** «Con túnel» decía «próximamente»; ahora dice que se configura después en «Red y túnel».
- **Servidor de prueba:** la plantilla de desarrollo ya no aparece en las versiones publicadas (quien tenga una instancia creada la conserva).
- **Paquetes `.deb` y `.rpm`:** en una instalación nueva el servicio quedaba habilitado pero sin arrancar.

## [0.1.0-beta.1] - 2026-12-25

Primera **beta**: ya se puede usar para tus propios servidores de Minecraft Java y para probar con amigos. Pasó una revisión de seguridad completa y se probó a mano en Windows; **sigue sin probarse con jugadores reales por internet ni en un VPS**. Los ejecutables y el instalador no están firmados.

### Añadido
- **Mundos de Minecraft:** verlos por dimensiones, subirlos y bajarlos, empezar de nuevo un mundo o una dimensión, elegir la semilla y poner paquetes de datos; siempre con una copia antes de borrar.
- **Reinicio con aviso:** cuenta atrás en el chat o esperar a que no quede nadie, con cancelación, también como tarea programada (`smart_restart`); un reinicio fallido ya no desaparece sin avisar.
- **Actualizaciones seguras** de Minecraft y de plugins o mods, con vuelta atrás y aviso de lo que se pierde; **copia de pruebas** para ensayar un cambio; **recetas**; **TPS, MSPT y rendimiento** (spark).
- **Sello de plan** en las actualizaciones de contenido y de modpacks: lo que se aplica es lo que viste en la vista previa (409 `plan_changed` si cambió). Opcional para quien llame a la API; la interfaz lo envía siempre.
- **Límite de ritmo** (30 por minuto y usuario) en las consultas a Modrinth, CurseForge y Hangar, con aviso claro en la interfaz.
- **Interfaz completa en inglés**, con selector de idioma.
- **App instalable (PWA)** y vista móvil «Hoy» (encender y apagar, solicitudes de entrada, consola reciente). El service worker nunca guarda nada de `/api`. Guía: `docs/INSTALAR-IPHONE.md`.
- **Respaldo para instalar Java:** si la API de Adoptium falla o te bloquea, se usan los lanzamientos de GitHub de Temurin, con suma SHA-256 obligatoria.
- La **comprobación previa** propone arreglos y mira la memoria libre, el mundo, los ajustes que ya no se leen y hasta dónde se llega; **ficha para invitar** con los pasos y un texto listo para copiar.

### Arreglado
- En Windows, la comprobación previa no veía ocupado un puerto que otro programa tenía abierto solo por IPv4.
- Subir un mundo grande cuando ya existe uno ya no se ve como «No se pudo conectar con el servidor»: llega el aviso de confirmar el reemplazo.
- «Reiniciar mundo» ya no puede borrar carpetas como `cache` o `logs`, ni un alias corto como `COLMEN~1`; una unión rota marca solo ese mundo como dañado; si la marcha atrás falla no se borra el mundo viejo.
- Un jugador ya no puede falsear la medición de TPS escribiendo en el chat; un `level.dat` o un datapack malicioso ya no cuelga el listado de mundos.
- Un fallo intermitente al cerrar tareas en Windows.

### Seguridad
- **La carpeta de datos se cierra a las demás cuentas del equipo.** En Windows heredaba los permisos de la carpeta de fuera: con la versión portable en `C:\` o `D:\`, otra cuenta del PC podía leer la clave de sesión o cambiar un servidor. Ahora solo entran la cuenta que ejecuta Colmena, SYSTEM y los administradores; en Linux y macOS se corrige el modo si la carpeta ya existía más abierta. Si no se puede (FAT32, exFAT, red, carpeta compartida con otras cosas), Colmena arranca y lo avisa. La portable conviene tenerla dentro de tu carpeta de usuario: `colmena.exe` no queda cubierto.
- **Revisión de seguridad completa antes de la beta.** Un operador equivale a un administrador (puede subir un plugin, que es código): ahora crear o ascender a operador pide la contraseña del administrador, y la documentación lo dice con claridad; los roles son globales.
- Un lector ya no ve las claves de los plugins ni las direcciones IP completas de los jugadores en la consola y los archivos.
- Borrar usuarios y quitar la verificación en dos pasos obligatoria piden la contraseña del administrador.
- El instalador de Windows verifica con SHA-256 los scripts de apoyo y solo usa los de la carpeta local con `-Local` o `-Binario`.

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
