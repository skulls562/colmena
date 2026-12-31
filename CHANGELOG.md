# Registro de cambios

Todos los cambios importantes de Colmena se anotan aquí. El formato sigue
[Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) y el proyecto usa
[versionado semántico](https://semver.org/lang/es/).

Al publicar una versión, la sección `## [Sin publicar]

## [1.5.0] - 2026-12-31

### Añadido
- Perfiles: **Exportar** uno como archivo para pasárselo a otra persona o equipo e **Importar** (eligiéndolo o soltándolo) ese archivo o un `.mrpack` de Modrinth, con vista previa de lo que entra y lo que no. El archivo solo lleva la lista (ni jar, ni rutas, ni cuentas); de un `.mrpack` solo se lee el índice y nunca se descargan sus direcciones.
- Copias en la nube también en **Dropbox** y **OneDrive**, además de Google Drive (una nube por cuenta). Se conectan sin secretos: Dropbox pegando un código y OneDrive escribiendo uno en la página de Microsoft, con permiso solo sobre la carpeta de la aplicación. La app de cada uno viene al compilar o se pega en Administración; guía en `docs/NUBES.md`. Falta probarlo con cuentas reales.
- La sincronización entre equipos sigue siendo solo de Google Drive: Dropbox y OneDrive no dan una fecha fiable para saber qué equipo tiene el turno, y Colmena lo dice en vez de intentarlo.

### Seguridad
- Un `.mrpack` pequeño pero tramposo ya no puede llenar la memoria del equipo al leerlo, tampoco al instalar un modpack.
- Un archivo de perfil con versiones inventadas ya no gasta el cupo de consultas de Modrinth.

## [1.4.0] - 2026-12-31

### Añadido
- Pantalla «Perfiles»: crear, renombrar, borrar y guardar lo de un servidor como perfil; editor con la tienda a un lado y el perfil al otro (arrastrar con ratón o dedo, o con botones y teclado) y «Poner en un servidor» con vista previa.
- En «Instalados», el icono de cada mod y un interruptor para activarlo o desactivarlo.
- Abejas animadas («Buzzy Bees», de sovietshnuckums) y más movimiento al pasar y pulsar; con «reducir movimiento» no se anima nada.
- Iconos originales de cada mod, plugin y modpack en la tienda, en lo instalado y en los conjuntos. Los trae el servidor solo de las tiendas oficiales: el navegador no habla con nadie más.
- Conjuntos de mods y plugins: listas propias que mezclan Modrinth, CurseForge y Hangar, se guardan desde un servidor o se arman a mano y se ponen en otro, añadiendo o sustituyendo, con vista previa y vuelta atrás.
- Activar y desactivar plugins y mods sin borrarlos, uno o varios a la vez, con lo que necesitan y con vuelta atrás.
- Descargar un servidor como un solo archivo e importarlo en otro equipo, sin contraseñas ni claves.
- macOS en beta: paquete `.tar.gz` para Apple Silicon e Intel, con instalador sin permisos de administrador y arranque al iniciar sesión. Sin firma de Apple y sin probar en un Mac real.

- Prestar un servidor a un amigo que también use Colmena, para que lo tenga encendido en su equipo y luego lo devuelva. Viene apagado («en pruebas») y falta probarlo entre dos equipos reales; guía en `docs/PRESTAR.md`.
- Bot de Discord compartido (avanzado): la dueña del equipo elige entre apagado, su propio bot o el de una central ajena. No se ofrece mientras no haya una central puesta, y avisa antes de lo que esa central puede ver y hacer. Quien quiera llevar una tiene `colmena-bot`, con instalador y guía en `docs/BOT-COMPARTIDO.md`.

### Seguridad
- Importar trata el archivo como no confiable: no toma ajustes de arranque ni de Java, apaga el control remoto de `server.properties` y rechaza enlaces, rutas que salen de la carpeta y archivos comprimidos tramposos.
- Poner o deshacer un conjunto ya no puede perder un jar: ni con nombres raros, ni si se actualizó solo, ni si el cambio falla y tampoco se puede volver atrás.
- Los iconos enormes que trae un jar se redibujan con un tope por usuario.

## [1.2.0] - 2026-12-30

### Seguridad
- Vincular Discord pide tu contraseña (y el segundo paso si lo tienes) y limita cuántos códigos se piden.
- La primera cuenta solo se crea desde el propio equipo (o por túnel SSH, o con `colmena init`).
- El actualizador de Linux rechaza un programa que otro grupo pueda escribir, y la vuelta atrás se detiene si un paso falla.
- Pedir códigos de registro ya no deja a nadie sin poder recuperar su contraseña.
- La cookie de sesión funciona al entrar por HTTP en la red local aunque haya dirección pública HTTPS.
- Los listados de la nube tienen límite de ritmo, y renovar un acceso de Google ya no frena a las demás cuentas.

### Arreglado
- **Sincronizar:** los secretos del servidor ya no pasan sin cifrar por el disco al subir; una descarga que reintenta no llega dañada; una clave de recuperación lista no se sustituye sin comprobarla en Drive; y un dato viejo ya no hace creer que la carpeta se copió.
- En Windows, desinstalar con `uninstall.ps1` fallaba siempre sin `-Destino`.
- **Instalar en Linux con `install.sh` no funcionaba:** la descarga no traía las unidades de systemd. Ahora van en la release, con el desinstalador, y `colmena update` avisa si a tu instalación le faltan.
- «Hoy» ya no dice que no hay servidores o solicitudes cuando en realidad falló la consulta; avisa y deja reintentar.
- Jugadores conserva la lista ante un fallo puntual, y la ficha y la página de error distinguen «no existe» de otros fallos.
- En el móvil la barra inferior ya no tapa los avisos, y el buscador no sale cortado.
- La pestaña Jugadores solo aparece en servidores de Minecraft.
- El instalador por script de Windows (`install.ps1`) tampoco encontraba sus archivos en la release.
- En Mac, sincronizar ya no puede pisar archivos que solo se distinguen por las mayúsculas.

### Añadido
- Subir tus propios plugins y mods, con botón o arrastrando.
- En el móvil, una sola barra inferior dentro de un servidor, y las solicitudes de entrada en Jugadores.
- El color de acento de tu cuenta se usa en la interfaz.
- Soporte de Mac en preparación: rclone para macOS y pruebas automáticas en Mac.

### Cambiado
- El bot de Discord contesta en español o inglés según el idioma de cada persona.
- En la app se dice «servidor» y «pedir permiso para entrar» en vez de «instancia» y «portería»; el inglés está completo.
- Los fallos se muestran como fallos, con «Reintentar», en vez de «Llega pronto».

## [1.1.0] - 2026-12-30

### Al empezar
- Al crear la primera cuenta, Colmena ofrece usar las texturas originales de Minecraft (aceptando su EULA) o dejarlo para luego; quien actualiza y nunca decidió lo ve una vez. Se quitan cuando quieras en Administración › Contenido.

### Añadido
- **Actualizar desde el menú en Linux** (`.deb` e `install.sh`): «Buscar actualizaciones» → «Actualizar», con tu contraseña. Comprueba la firma, guarda la base de datos, instala y se reinicia sola; si la versión nueva no se mantiene en marcha, vuelve la de antes. Colmena sigue sin permisos de administrador: lo hace una pieza aparte del sistema que no recibe nada de la web ([SEGURIDAD.md](docs/SEGURIDAD.md#actualizar-desde-el-panel-en-linux)). **El paso a esta versión todavía es a mano**, con `sudo colmena update`.
- **Bot de Discord (opcional):** enciende, apaga y mira tus servidores y quién está conectado. La dueña del equipo pone el token de su bot en Administración › Conexiones y cada quien une su Discord desde «Mi cuenta» con un código. Cada uno puede lo mismo que en la web.
- **Panel de control en Discord:** `/panel` muestra cada servidor con su estado, quién está, la dirección para entrar y memoria y TPS, con un menú y botones para encender, apagar y reiniciar (apagar y reiniciar piden confirmación). El mensaje se actualiza solo cuando termina. Se puede **fijar** en un canal: cada botón comprueba los permisos de quien lo pulsa.
- **Más datos en `/panel`:** versión y tipo de cada servidor (Paper, Forge…), jugadores sobre el máximo y desde cuándo está en marcha. La dirección de fuera sale primero «para tus amigos» y la de casa va marcada «en tu red».
- **Avisos por mensaje directo de Discord** (apagados hasta que los activas en el panel): servidor listo, apagado o caído, y quién entra o sale, solo de los servidores que puedes ver y sin inundar.
- **Cubos de Jugadores, Copias y Archivos con las texturas del juego** (cabeza de Steve, cofre y librería) cuando la dueña del equipo tiene activadas las originales. Si las activaste antes, apágalas y vuelve a activarlas en Administración › Contenido para que se descarguen las que faltan.
- **Cabezas con la skin de cada jugador** de Minecraft en la sección Jugadores. Para sacarlas, Colmena pregunta a Mojang por cada nombre; viene encendido y la dueña del equipo lo apaga en Administración › Conexiones. Sin skin, sin red o apagado, se ve la cabeza dibujada de siempre.
- **Cada cuenta con sus servidores:** quien crea un servidor es su dueño y nadie más lo ve en Colmena, tampoco la dueña del equipo.
- **Compartir un servidor** con otra cuenta del equipo: qué partes ve, si solo mira o lo usa, y si puede instalar y cambiar archivos. Se quita cuando quieras, y quien lo recibe puede salirse.
- **Todas las cuentas son iguales:** cada una crea los servidores que quiera, sin topes, y los comparte con quien quiera. La primera es la **dueña del equipo**: además maneja lo que vale para toda la máquina (actualizar, red, correo, Google, carpeta de datos) y puede quitar cuentas, diciendo cuántos servidores se van con ellas. No ve ni toca los servidores de nadie.
- **Auditoría de cada servidor**, para su dueño.
- **Crear cuenta desde la entrada:** con un usuario o un correo y una contraseña, o con Google. Sin código desde el propio equipo; desde la red, un túnel o un proxy está cerrado hasta que la dueña del equipo lo permita en Administración › Seguridad, con su contraseña. Como mucho 20 cuentas nuevas al día, contra las altas en masa.
- **Copias en la nube:** sube a tu Google Drive las copias comprobadas, cifradas, y tráelas de vuelta en este equipo o en otro (crea el servidor de nuevo). Con una clave de recuperación que solo tú tienes. Sin contraseñas ni claves conocidas dentro. Cada cuenta conecta su propio Drive y tiene su propia clave; la que hubiera pasa a la cuenta que la usaba.
- **El mismo servidor en varios equipos tuyos (en pruebas, apagado por defecto):** actívalo en la pestaña Copias de un servidor y úsalo en otro equipo desde «Tus servidores en la nube». Solo se enciende en uno a la vez; si está en otro, Colmena lo dice. Si el otro lleva más de 5 minutos sin dar señales, su dueño puede tomar el control confirmándolo. Nunca se pisa un mundo: lo que no coincide queda aparte, como otro servidor. No sustituye a las copias.

### Seguridad
- **Probar una versión nueva ya no deja una puerta abierta:** mientras `colmena update` comprobaba que arranca, esa Colmena de un momento, sin cuentas y con los permisos de quien actualizaba, atendía en un puerto del equipo. Ahora no atiende a nadie.
- **Al actualizar no se baja la guardia:** si exigías la verificación en dos pasos a varios administradores, se sigue exigiendo a esas cuentas (ahora, a todas), y un aviso nombra a las que antes no podían crear servidores y ahora sí.
- **Sincronizar entre equipos:** lo que Colmena guarda en el disco para comparar, con las variables secretas, va cifrado y queda fuera de las copias.
- **Borrar es borrar:** quitar un servidor suelta su turno en la nube, y quitar una cuenta o desvincular su Google borra su permiso de Drive y lo que quedaba de la sincronización. Traer un servidor de la nube sin ser la dueña del equipo ya no arrastra variables que cambian el programa.

### Cambiado
- **Textos más cortos y llanos** en la app, el panel de Discord (sin emojis de adorno) y las páginas públicas; los avisos de seguridad, datos y legales siguen.
- **Los cubos ya no se ven aplastados:** tienen las proporciones de un bloque del inventario y se dibujan a la resolución de la pantalla.
- **Cara de panal:** colores de miel, cera y polen en toda la aplicación (con el color de acento que elija cada cuenta), y entrada, «Mi cuenta» y «Administración» rehechas en secciones compactas. «Mi cuenta» solo ofrece lo que puede funcionar en cada caso.
- **Entrada nueva:** el formulario a un lado y, en pantallas anchas, el panel con servidores de ejemplo al otro.
- **Sin arte de juego en las portadas:** cada servidor lleva un color y el icono de su tipo, o su imagen propia. El mapa del mundo ya no se usa como portada. El estado sin servidores y las cabeceras son compactos.
- **Primer arranque sin código:** la primera cuenta, la dueña del equipo, se crea solo con usuario y contraseña. Créala enseguida: hasta entonces, quien llegue a la página se queda con el panel. El archivo `codigo-inicial.txt` de versiones anteriores se borra solo.
- **Al actualizar:** la cuenta de administrador más antigua pasa a ser la dueña del equipo y se queda con los servidores que ya había. Las demás cuentas, también las otras administradoras, siguen entrando y conservan lo que podían hacer en esos servidores, porque se comparten con ellas; un aviso lleva a repasarlo. Se guarda antes una copia de la base de datos (`colmena.db.antes-de-actualizar`).
- **Ya no hay administradores:** nadie cambia el rol, la contraseña ni la verificación en dos pasos de otra cuenta. Si alguien olvida la contraseña, se cambia desde el equipo con `colmena init --reset`. Cada quien crea su propia cuenta.
- **Los roles «visor» y «operador» desaparecen:** ahora eso se elige en cada servidor al compartirlo.
- **Avisos (webhooks)** y carpetas nuevas: cada cuenta tiene sus propios avisos, y la carpeta de un servidor nuevo se llama solo con su id.
- **Carpetas del equipo y opciones de Java:** elegirlas es solo de la dueña del equipo, porque con ellas se alcanzan los archivos de las demás cuentas.
- **Gráficas de cada servidor:** sección nueva «Gráficas» en los de Minecraft (antes no se veía el historial), periodo de 1 hora además de 24 horas y 7 días, huecos cuando no hay datos (servidor apagado), promedio y máximo, y una frase que explica cada una.

### Corregido
- Copias sin Google Drive o sin clave ya no enseña un error con «Reintentar» bajo el aviso de la nube.
- El nombre del servidor del selector de Inicio ya no se corta en pantallas medianas.
- En inglés se traducen la descripción de las plantillas y las acciones de la auditoría; en español la auditoría enseña nombres en vez de códigos.
- Sin envío de correos, el registro y la entrada ya no ofrecen cuentas con correo.
- Nombres con barras y rutas absolutas en Archivos se explican con su propio mensaje.
- Los errores empiezan con mayúscula y la consola anuncia «1 aviso» y no «1 avisos».
- Colmena toma el candado de la carpeta de datos antes de abrir y migrar la base, también en `colmena init` y `colmena init --reset`: piden cerrar Colmena antes.
- Al apagar, Colmena deja de atender la web antes de cerrar los juegos y la sincronización: ya no se puede encender un servidor a medio cierre.
- Sincronizar: este equipo ya no sale como «el otro equipo que no da señales» justo después de activarlo, encender o apagar, y una primera toma sin confirmar ya no se queda sin poder encender.
- Sincronizar, cuando Drive tarda en enseñar lo que acaba de subir este mismo equipo: ya no se puede encender el servidor en dos equipos por una toma repetida, ni volver a un punto anterior, ni quedarse sin guardar más. Si todavía no se ve lo último, lo dice y pide esperar un minuto.
- Al apagar, Colmena espera a que terminen las peticiones que ya estaban en marcha antes de cerrar la base de datos, y deja a medias sin daño el borrado de una cuenta con muchos servidores.
- **Horas de las tareas:** si el equipo de Colmena está en otra zona que tu navegador, se enseñaban horas que no eran las de ejecución. Ahora se dice en qué zona van, y cuánto es en la tuya, con un botón para pasar el servidor a tu hora. Ninguna tarea guardada cambia sola.
- Compartir con «Mirar» ya no dice que esa persona puede encender.
- Copias: las que hace Colmena se nombran en el idioma de la interfaz, el botón dice «Restaurar» si el servidor ya está apagado, y las traídas de la nube dicen que su hora va en UTC.

## [1.0.0] - 2026-12-26

La primera versión estable: tu servidor de Minecraft Java en tu propio equipo, desde el navegador. Gratis y de código abierto.

- **Servidores** Vanilla, Paper y similares, Fabric, Forge y NeoForge, creados respondiendo pocas preguntas.
- **Plugins, mods y modpacks** de Modrinth, Hangar y CurseForge (con tu clave).
- **Panel** con consola en vivo, jugadores, portería, archivos y medidores de CPU, memoria y disco. En español y en inglés (faltan algunos textos).
- **Tus mundos a salvo:** copias restaurables, tareas programadas y actualizaciones con vuelta atrás.
- **Jugar fuera de casa** con Playit, Tailscale o ZeroTier, o abriendo un puerto.
- **Windows:** instalador o versión portátil, con ventana propia. **Linux:** paquete `.deb` o programa suelto, para amd64 y arm64.
- **Actualizaciones:** «Buscar actualizaciones» en el menú y `colmena update`, que comprueba la firma antes de cambiar nada.

**Ten en cuenta:** se ha probado a mano en Windows y en un Ubuntu de casa, no por internet ni en un VPS. Los ejecutables no llevan certificado de Windows (SmartScreen puede avisar) y macOS no está probado. Haz copias de los mundos que te importen.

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
