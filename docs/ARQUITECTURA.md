# Arquitectura

Este documento describe **lo que hace el código hoy**. Lo que todavía no existe está en
[Pendiente](#pendiente-explícito), no mezclado con lo demás. Para el modelo de amenazas y lo que el aislamiento no
protege, mira [SEGURIDAD.md](SEGURIDAD.md).

## Visión general

- **Un solo ejecutable en Go** (`cmd/colmena`), sin Docker ni base de datos aparte. Compila para Windows y Linux (amd64 y
  arm64) y también para macOS, donde el aislamiento es mínimo (ver [Aislamiento](#aislamiento-de-procesos)).
- Un solo proceso hace todo: sirve la API y la interfaz, vigila los servidores de juego, hace las copias y ejecuta las
  tareas programadas. No hay modos «panel» y «agente» separados ni varias máquinas: eso no existe.
- La interfaz web (SvelteKit + TypeScript) va incrustada con `embed`. Los datos viven en **SQLite** (`colmena.db`, sin CGO)
  y en archivos dentro de la carpeta de datos.
- La API es REST (JSON) más un WebSocket por instancia para la consola en vivo. Su contrato está en [API.md](API.md), y
  una prueba comprueba que cada ruta del código está documentada con su rol.
- **`cmd/colmena-app`** es la ventana de Windows (WebView2): otro proceso, que arranca `colmena serve` si hace falta y enseña el panel. No
  tiene lógica propia ni permisos especiales: habla con el panel como un navegador.
- Una **instancia** es una carpeta (`instances/<id>/` o, en Windows, la que se elija), su configuración guardada en SQLite y un supervisor de proceso.
  Lo que sabe de cada juego viene de una **plantilla** YAML ([PLANTILLAS.md](PLANTILLAS.md)); el código no conoce ningún
  juego salvo a través de un **proveedor**, una pieza de Go que la plantilla elige por su nombre. Vienen incluidas la del
  servidor de demostración (`testgame`) y la de Minecraft Java (`minecraft-java`).

## Comandos

`colmena serve` (por defecto) abre Colmena; `colmena init` crea la primera cuenta, la dueña del equipo, desde la terminal (`--reset` cambia la
contraseña de un usuario y `--disable-2fa` quita además su segundo factor), con Colmena cerrada; `colmena folder --set <ruta>` elige la carpeta de los
servidores nuevos en Windows con Colmena cerrada; `colmena update` pone la última versión publicada (`--service` es lo que ejecuta `colmena-update.service`, y `colmena database` copia o
devuelve la base de datos para ella); `colmena version`
(con `--check` prueba antes que arranca sin abrir ningún puerto: lo usa la `colmena update` de una versión anterior, así que no se cambia). Opciones de `serve`: `--data`,
`--listen` (por defecto `127.0.0.1:8420`), `--public-url`, `--trust-proxy`, `--https`, `--tls-cert`,
`--tls-key`, `--no-confine` y `--debug`.

## Módulos de `internal/`

| Paquete | Qué hace |
|---|---|
| `app` | Une todo: abre la carpeta de datos (con un candado para que solo haya un Colmena por carpeta), arranca el servidor HTTP y ordena el apagado. |
| `api` | Rutas REST, WebSocket de consola, interfaz embebida, roles, cabeceras de seguridad, comprobación de `Host` y `Origin`, auditoría. |
| `auth` | Cuentas, contraseñas (Argon2id), sesiones firmadas, límite de intentos, verificación en dos pasos (TOTP) y registro de cuentas. |
| `store` | Única capa que escribe SQL: usuarios, sesiones, instancias, copias, tareas programadas, métricas y auditoría. |
| `instance` | Ciclo de vida de cada servidor: instalar, encender, parar con calma o a la fuerza, reintentar tras una caída, reservar puertos, papelera de instancias borradas. |
| `isolate` | Lanza el proceso del juego con su árbol de subprocesos controlado y límites de recursos (cada sistema tiene su implementación). |
| `console` | Interpreta la salida del juego con los patrones de la plantilla, guarda las últimas líneas y las reparte en vivo. |
| `template` | Carga y valida plantillas YAML; es la **única fuente** de los comandos que Colmena ejecuta. |
| `install` | Ejecuta los pasos de instalación de una plantilla dentro de la carpeta de la instancia (descargas con SHA-256 obligatorio, zip seguro, archivos de configuración). |
| `mc/feed` | Consultas a las fuentes oficiales: HTTPS, copia en disco con caducidad, reintentos, tope de tamaño y, sin conexión, lo último guardado. |
| `mc/versions` | Qué versiones hay de cada servidor de Minecraft y qué se descarga para cada una, con su huella y el Java que pide. |
| `mc/java` | Encuentra el Java instalado (sin ejecutarlo), descarga Temurin si falta y decide las opciones de arranque según la memoria. |
| `mc/props` | `server.properties`: lectura y escritura que conservan comentarios y orden, catálogo en español y validación. |
| `mc/server` | El proveedor `minecraft-server` (instalar y arrancar), `colmena.lock.json`, el resumen y la comprobación previa. |
| `mc/worlds` | Los mundos: enseñarlos, subirlos, bajarlos, empezarlos de nuevo, su semilla y sus paquetes de datos. `mc/worlds/nbt` lee unos pocos valores de un archivo NBT con topes de tamaño y profundidad. |
| `mc/preflight` | La comprobación previa ampliada: la de `mc/server` más memoria, mundo, ajustes viejos y alcance, con arreglos del catálogo de acciones. |
| `mc/restart` | Apagar o reiniciar con cuenta atrás en el chat o cuando no quede nadie, con cancelación. Lo usan la API y el programador. |
| `mc/tick` | TPS y MSPT, preguntados al servidor con `Instance.Ask`, que no enseña ni la orden ni la respuesta. |
| `mc/content` | Plugins y mods de una instancia: dependencias, instalar, actualizar, quitar, deshacer, subir y revisar. Lee las fichas de los jar sin ejecutarlos. |
| `mc/modrinth`, `mc/hangar`, `mc/curseforge` | Las tiendas. Cada una implementa `content.Source`. La de CurseForge guarda además la clave del usuario. |
| `mc/modpack` | Modpacks `.mrpack`, de CurseForge y paquetes de servidor: leerlos, enseñar qué traen y ponerlos en una instancia. |
| `mc/library` | Monta las tiendas y lo anterior con sus cachés y límites. |
| `mc/players` | La gente de un servidor: lee `ops.json`, `whitelist.json`, `banned-players.json` y `usercache.json` sin fiarse de ellos, el historial de entradas y el ping de estado, y el **catálogo cerrado de acciones** (op, vetos, lista blanca, hora, clima, apagar…) con su comando exacto y su confirmación. |
| `mc/doctor` | El vigilante de errores: lee la consola, `crash-reports/` y `logs/latest.log`, agrupa lo que ve en incidentes explicados en español con arreglos propuestos del catálogo (nunca aplicados solos) y, si se activa, vuelve a encender un servidor caído con tope de intentos. |
| `mc/planner` | La guía para armar un servidor: recetas propias comprobadas en Modrinth. No crea nada hasta que se aprueba. |
| `mc/heads`, `mc/textures`, `mc/items` | Cabezas con la skin de cada jugador (Mojang, con caché y límite), texturas originales opcionales y catálogo de objetos de Minecraft. |
| `gate` | La **portería**: abre el puerto de los jugadores mientras el servidor está encendido, deja pasar parejas de nombre y dirección aprobadas y anota las demás. `gate/mcwire` es lo mínimo del protocolo de Minecraft. |
| `tunnel` | El cliente del túnel: emparejar, mantener la conexión con el relay y entregar cada jugador a la portería. `tunnel/link` es el protocolo y `tunnel/relay`, el servidor que usa `cmd/colmena-relay`. |
| `playit` | Enlaza cada instancia con Playit.gg: baja y supervisa el agente oficial y recoge la dirección del túnel. |
| `files` | Explorador de archivos de una instancia: leer, editar, subir, mover, comprimir, extraer, descargar y papelera. |
| `backup` | Copias de seguridad locales (zip, tar.gz o tar.zst según la plantilla): crear, comprobar, restaurar, fijar, retención. |
| `cloud`, `tandem` | Copias cifradas por cuenta en Google Drive, Dropbox u OneDrive (vía rclone `crypt` descargado con SHA-256) y sincronización entre equipos (solo Google Drive; en pruebas, con turno y copias aparte ante conflictos). `cloudauth` es el OAuth de Dropbox y OneDrive, sin secreto de app. |
| `friend`, `loan` | Prestar un servidor a otra persona (en pruebas, apagado): identidad, firma y cifrado por cuenta con la biblioteca de Go, cuarentena de los programas que llegan y devolución sin pisar nada. Decide antes que `tandem` si un servidor se enciende. Ver [PRESTAR.md](PRESTAR.md). |
| `google`, `mail` | Acceso con Google (código de dispositivo y app de escritorio con PKCE) y envío de correos SMTP siempre cifrado (STARTTLS/TLS). |
| `discord` | Bot de Discord opcional: Gateway hacia fuera, órdenes de barra (`/panel`, `/estado`, `/jugadores`, `/encender`, `/apagar`, `/vincular`, `/desvincular`), panel fijable y avisos por mensaje directo. `Bot` habla con Discord con el token propio; `Shared` hace lo mismo a través de una central ajena, con sus vínculos aparte. |
| `discord/hublink`, `discord/hub` | Bot compartido por varias Colmena ([BOT-COMPARTIDO.md](BOT-COMPARTIDO.md)): el protocolo entre una Colmena y la central, con identidad por clave, y la central (`cmd/colmena-bot`), que solo transporta: los permisos los decide cada Colmena. |
| `schedule` | Tareas programadas por intervalo, reloj (cron) o sucesos del juego, con pasos (encender, parar, copia, comando de lista cerrada, esperar, avisar) y webhooks por cuenta. |
| `task` | Trabajos largos por instancia (copias, descargas, compresiones): uno a la vez por instancia, con avance y cancelación. |
| `archive`, `safepath`, `glob` | Zip y tar sin confiar en el archivo (rutas, enlaces y tamaños), validación de rutas relativas y exclusiones de copias. |
| `push` | Avisos a los navegadores (Web Push, sin bibliotecas): cifrado RFC 8291, firma VAPID, a quién le toca cada uno y su ritmo. |
| `netguard` | Descargas a direcciones que elige un usuario sin poder alcanzar este equipo ni la red local (SSRF). |
| `firewall`, `host`, `listen` | Regla del Firewall de Windows para puertos de juego en red local, uso de CPU/RAM/disco del equipo y ayuda para escuchar puertos. |
| `update` | Busca versiones nuevas en las releases de GitHub, comprueba la firma minisign de `SHA256SUMS` (con la versión dentro de lo firmado) y la huella, prueba que la nueva arranca y cambia el programa con vuelta atrás. En Linux el panel solo lo encarga (`handoff.go`) y lo hace una unidad root sin parámetros (`service.go`), que vuelve atrás si la nueva no atiende: [por qué es seguro](SEGURIDAD.md#actualizar-desde-el-panel-en-linux). La clave pública es `colmena.pub`. Ver [FIRMA.md](FIRMA.md). |
| `disk`, `fault`, `testgame` | Espacio libre, errores que se pueden mostrar al usuario y el servidor de juego falso para pruebas. |

## Flujos principales

**Primer arranque.** Sin usuarios, `POST /api/setup` crea la primera cuenta (la dueña del equipo) con usuario y contraseña, una sola vez
(la comprobación y el alta van en la misma transacción). `colmena init` hace lo mismo desde la terminal. La carpeta de
datos se cierra al abrir a las demás cuentas del equipo (`internal/app/protect*.go`).

**Entrar.** `POST /api/login` comprueba contraseña y, si la cuenta tiene verificación en dos pasos, un código (de la
aplicación o de recuperación). La cookie de sesión va firmada, es `HttpOnly` y `SameSite=Strict`. Los cambios delicados de
la propia cuenta, y quitar otra, vuelven a pedir la
contraseña de quien actúa y su código. Nadie cambia la contraseña, el rol ni el segundo factor de otra cuenta.

**Crear y encender una instancia.** Cualquier cuenta elige una plantilla y valores; `instance` los valida, reserva
puertos y guarda la configuración. La instalación corre en segundo plano (`install`) y la instancia queda *lista*. Al
encender, `instance` pide a `isolate` lanzar el comando de la plantilla (sin shell, con los valores solo en los huecos
declarados). La salida va a `console`, que detecta «listo», jugadores y avisos con los patrones de la plantilla.

**Crear un servidor de Minecraft.** El paso `provider` pregunta la versión a su fuente, consigue el Java exacto que pide,
descarga el servidor comprobando su huella y, con Fabric, Quilt, Forge o NeoForge, ejecuta su instalador oficial con
`isolate` y opciones fijas. Lo instalado queda en `colmena.lock.json`, dentro de la instancia para que las copias lo lleven.
Al encender, el proveedor lee ese archivo, vuelve a fijar el puerto y compone la orden de Java; no usa la red.

**Plugins y mods.** Lo instalado se anota en la sección `content` de `colmena.lock.json` (origen, versión, huellas, dependencias y quién lo instaló) y el modpack, en
`modpack`; cada módulo escribe solo su sección. Un cambio se planea entero, se descarga y comprueba en `.colmena/tmp`, guarda en
`.colmena/content/history` lo que va a quitar y solo entonces mueve los archivos; si algo falla, vuelve atrás. Los 10 últimos se pueden deshacer. Corre como tarea
de la instancia y con ella reservada, así que no coincide con un encendido ni con una copia. El juego puede escribir en su carpeta: todo lo que
se lee de ahí se vuelve a comprobar.

**Cambiar un mundo.** Reiniciar o subir uno es una tarea con la instancia reservada y apagada: se comprueba todo (lo subido se extrae aparte, en `.colmena/tmp`), se hace una copia de la instancia entera con `backup.Take` y solo entonces se
mueven carpetas, todas o ninguna. Lo que se quita se borra de verdad al final, y para volver atrás está la copia.

**Portería.** Con `gate`, `instance` reserva un segundo puerto y le da ese al proveedor, que escribe `server-ip=127.0.0.1`; el de los jugadores lo abre `gate` justo antes de lanzar el juego y lo cierra
cuando termina. Si no puede abrirlo, el servidor no se enciende: falla cerrado. Las listas viven en SQLite (`access_*`) y se consultan en memoria; quitar a alguien lo echa en ese momento. Al dejar la portería vuelve
la dirección que hubiera en `server-ip`.

**IP real.** Es opcional y solo existe con `gate`, porque quien llegue al puerto del juego puede inventar su dirección. El proveedor confirma en `install.Command.RealIP` que ese software la entiende y que dejó puesta la opción
(`mc/server/realip.go`; `colmena.lock.json` recuerda que la puso Colmena), y con esa respuesta la portería antepone una cabecera PROXY v2 (`mcwire.ProxyHeader`). Las preguntas de estado de Colmena también la llevan. Quien llega
por el túnel aparece con el puerto 0: el suyo no viaja.

**Túnel.** Colmena llama al relay por TLS 1.3 fijando su clave (la trae el código de emparejamiento), se presenta con su credencial y abre yamux encima. Por cada jugador el relay abre un canal que empieza con una cabecera
PROXY v2 (dirección real y nombre del túnel). `tunnel` la lee y pasa la conexión a `gate` dentro del mismo proceso: el puerto público nunca interpreta esa cabecera. El relay elige el túnel por el nombre del saludo de
Minecraft y cierra sin contestar lo que no trae uno suyo.

**Apagar.** Una parada limpia envía el comando o la señal que dice la plantilla; si no responde a tiempo, se fuerza el
cierre de todo el árbol. Si el proceso cae solo, se reintenta según la política de la instancia (número de intentos y segundos de
espera); tras 5 minutos estable, la cuenta de reintentos vuelve a cero. Al cerrar Colmena se paran los juegos de uno en uno antes de salir.

**Copias y tareas.** Una copia es un trabajo de `task` (uno por instancia a la vez). Se escribe en un archivo parcial y
solo se confirma al terminar, con su SHA-256; se puede comprobar después. Restaurar es transaccional: si se corta la luz,
al arrancar Colmena termina o deshace lo que quedó a medias (`Recover`). El programador (`schedule`) llama a las mismas
acciones que la API y registra cada ejecución, también las que se perdieron por estar Colmena apagada.

## Aislamiento de procesos

`isolate` define una interfaz (`Isolator`/`Process`) y hay una implementación por sistema:

| Sistema | Implementación | Qué da |
|---|---|---|
| Windows | **Job Object** por instancia | Límite de RAM y tope duro de CPU, cierre de todo el árbol (también si Colmena muere), parada con Ctrl+C a la consola del juego. |
| Linux | **Grupo de procesos + cgroup v2** por instancia (si el sistema delega cgroups) | Límite de RAM (`memory.max`), CPU (`cpu.max`) y procesos (`pids.max`), detección de falta de memoria, cierre del árbol con `cgroup.kill`, `SIGKILL` al juego si Colmena muere. Sin cgroups sigue funcionando sin límites y lo avisa. Además, **Landlock** confina cada juego a su carpeta (abajo). |
| macOS y otros Unix | **Grupo de procesos** | Cierra el grupo con señales (`SIGINT`/`SIGKILL`) y mide uso con `ps`. **No limita RAM ni CPU** y lo avisa en la instancia. Un subproceso que cree su propio grupo escaparía del cierre, y si Colmena muere de golpe el juego puede seguir vivo. Compila y pasa `go vet`, pero no se ha probado en un Mac real. |

**El usuario del sistema con que corre el juego**, hoy:

- **Windows:** el del usuario que ejecutó Colmena. El juego puede leer y escribir lo mismo que ese usuario.
- **Linux con el servicio systemd:** el usuario `colmena`, sin shell ni contraseña, con la unidad endurecida
  (`ProtectSystem=strict`, `ProtectHome`, `PrivateDevices`, `ProtectProc`, `NoNewPrivileges`, sin capacidades, escritura solo
  en `/var/lib/colmena`). No lleva `RestrictNamespaces`: systemd anula con ella `clone3()`, y cada juego nace dentro de su
  cgroup con esa llamada; sin ella perdería sus límites.
  **Todas las instancias comparten ese usuario y esa carpeta**; las separa el confinamiento.
- **Linux a mano:** el usuario que ejecutó Colmena.

**Confinamiento (Linux).** Landlock solo lo puede aplicar un proceso sobre sí mismo, y es de cada hilo. Colmena se ejecuta a sí misma
como ayudante oculto (`__colmena-confine`), que en un único hilo se encierra, vuelve a pedir que lo maten si muere Colmena (esa petición
también es del hilo) y hace `exec` del juego. PID, grupo, cgroup y tuberías son los de siempre, así que la parada, los límites y la
medición no cambian. Por un descriptor aparte cuenta por qué falló, si falla: nunca lanza el juego sin confinar. Landlock solo sabe
sumar permisos; para esconder un archivo dentro de una carpeta permitida se permite lo demás, entrada a entrada. Qué ve cada juego, qué
núcleo hace falta y qué no cubre, en [SEGURIDAD.md](SEGURIDAD.md#juegos-confinados-linux). En Windows y macOS no hay equivalente.

No hay contenedores, ni espacios de nombres, ni aislamiento de red.

## Seguridad en el código

- **Cerrado por defecto:** escucha solo en `127.0.0.1`; si se abre a la red sin cifrar lo avisa.
- **HTTPS propio (`internal/app/tls.go`), opcional:** autofirmado ECDSA P-256 que no es una autoridad, con las IPv4 y el nombre del
  equipo. Dura 397 días y se cambia 30 antes, también en marcha. Un nombre nuevo solo se mira al arrancar y conserva los
  anteriores, para que la huella cambie lo menos posible. Solo HTTP/1.1, por los WebSocket.
- **Navegador:** cookie `HttpOnly` + `SameSite=Strict`, `Origin` obligatorio en lo que cambia algo, `Host` limitado
  (defensa contra DNS rebinding), CSP estricta y sin recursos externos.
- **Cuentas:** cada servidor tiene un dueño (`instances.owner_id`) y se comparte por filas de `grants` (áreas, nivel y permiso de archivos); ser la dueña del equipo no abre ninguno. Una sola regla (`store.User.CapsOn` y `ReachOn`, aplicada por `permit`) comprobada en cada ruta y en cada mensaje de consola; Argon2id;
  límites de intentos por usuario y dirección, y por cuenta para el segundo factor; la dueña del equipo puede exigir la
  verificación en dos pasos (a ella, a las demás o a todas); solo hay una dueña del equipo y no se puede quitar.
- **Lo que se ejecuta** sale solo de la plantilla. Los valores del usuario rellenan huecos declarados, no pasan por un
  shell, y los comandos de las tareas programadas son de lista cerrada por plantilla.
- **Archivos:** todo acceso pasa por `safepath` y `os.Root`, que impide salir de la carpeta de la instancia aunque haya
  enlaces simbólicos o un zip trucado. Las descargas son HTTPS con SHA-256 obligatorio y `netguard` contra SSRF.
- **Secretos de plantilla:** se ocultan en API, consola y auditoría, pero **no están cifrados en disco**.
- **Auditoría:** 90 días, sin contraseñas ni códigos. La dueña del equipo ve la del equipo (entradas, cuentas y ajustes en `/api/audit`); lo que pasa en cada servidor (comandos, archivos, copias) solo lo ve su dueño en `/api/instances/{id}/audit`.

## Fuentes de Minecraft y Java

Comprobadas contra la red real el 24-dic-2026 y repetibles con `go test -tags net ./internal/mc/...`. Las pruebas normales
usan respuestas reales recortadas (`internal/mc/mctest/testdata`).

| Qué | Fuente | Huella | Qué cuenta como estable |
|---|---|---|---|
| Vanilla y Java que pide cada versión | `piston-meta.mojang.com` (manifiesto v2) | SHA-1 | Las `release` |
| Paper, Folia, Velocity | `fill.papermc.io` (GraphQL para listar, REST v3 para la compilación; las dos funcionan) | SHA-256 | Canal `STABLE` o `RECOMMENDED` |
| Purpur | `api.purpurmc.org/v2` | **MD5**, lo único que publica: detecta una descarga dañada, no una manipulada; de eso protege HTTPS | Hasta la que anuncia como actual |
| Fabric | `meta.fabricmc.net/v2` + instalador de su Maven | SHA-256 | Su marca `stable` |
| Quilt | `meta.quiltmc.org/v3` + instalador | SHA-256 | Su marca `stable`; cargador más alto sin sufijo |
| NeoForge | `maven.neoforged.net` | SHA-256 | Sin `-beta` ni `-alpha`; desde 1.20.2 |
| Forge | `promotions_slim.json` + `maven.minecraftforge.net` | SHA-256 | Las `recommended`; desde 1.12.2 |
| Java | `api.adoptium.net/v3` (Temurin; JRE o, si no hay, JDK); si falla, respaldo en `api.github.com/repos/adoptium/temurin<N>-binaries/releases/latest` (JDK) | SHA-256 (`.sha256.txt` o `digest` del lanzamiento) | La última de cada versión |

Los instaladores de los cargadores de mods, y Paper al arrancar por primera vez, descargan sus propias bibliotecas: Colmena
comprueba la huella del instalador, y la de lo que baje depende de él. Velocity se sabe resolver pero aún no tiene plantilla. **Sin comprobar:** macOS, Linux con musl (Alpine) y ARM64
(las descargas existen, pero no se han ejecutado ahí).

### Tiendas de contenido

| Tienda | API | Huella | Comprobado |
|---|---|---|---|
| Modrinth | `api.modrinth.com/v2`, sin clave, 300 peticiones por minuto (Colmena se queda en 240 y atiende a `X-Ratelimit-*`) | SHA-512 | Con la red real el 24-dic-2026 |
| Hangar | `hangar.papermc.io/api/v1`, sin clave | SHA-256 | Con la red real el 24-dic-2026. Muchos plugins alojan sus archivos fuera: esos son «descarga manual» |
| CurseForge | `api.curseforge.com/v1`, con la clave del usuario | SHA-1, la mejor que publica | **Solo con respuestas simuladas** según su documentación: no había clave para probarla de verdad |

No se comprueban los rangos de versiones que declaran los mods, solo las versiones de Minecraft con que se publicaron. En Quilt para Minecraft 1.20.1 o anterior, Fabric API se
instala tal cual, sin cambiarla por Quilted Fabric API.

## Pendiente explícito

- **Usuario por instancia en Linux.** Hoy todas las instancias comparten el usuario `colmena` (ver arriba). La meta es
  lanzar cada juego con su propio usuario sin privilegios, para cubrir lo que Landlock no alcanza; para eso hay que
  crear usuarios dinámicos, repartir la propiedad de cada carpeta y decidir cómo se delegan los cgroups. Hasta entonces,
  quien necesite aislamiento fuerte entre juegos que no se fían entre sí debe usar una máquina virtual o un contenedor por
  grupo de confianza.
- **Minecraft:** Bedrock, también por el túnel (necesita UDP). La dirección real solo se pasa a Paper, Purpur y Folia y con la portería: con el túnel solo, o con otro software, el juego ve `127.0.0.1`. La comprobación previa no sabe si se llega
  desde Internet sin el túnel: haría falta preguntar a un servicio de fuera, y no se hace.
- **Renovar los Java descargados:** Colmena baja el último parche de cada versión la primera vez y no lo actualiza después
  (para forzarlo, borra su carpeta en `runtimes/` y reinstala).
- **Más destinos de copia** (S3, disco remoto): `cloud` ya sube cifrado a Google Drive, Dropbox y OneDrive vía rclone `crypt`; cada proveedor es un caso de su `Backend`. Sincronizar entre equipos con Dropbox u OneDrive necesitaría una fecha puesta por el servidor, que rclone no entrega.
- **Aislamiento real en Windows y límites de recursos en macOS**, firma de ejecutables y servicio de Windows nativo.
