# Instalación

Colmena es un solo programa (`colmena`) con su interfaz web dentro. No necesita Docker, ni base de datos aparte, ni
Node. Todo se descarga de la [última versión](https://github.com/skulls562/colmena/releases/latest):

| Si quieres... | Usa... |
|---|---|
| Usarlo en tu PC con Windows | [Instalador de Windows](#windows) |
| Probarlo en Windows sin instalar nada ni ser administrador | [Versión portable](#versión-portable-windows) |
| Tenerlo en Ubuntu o Debian, siempre encendido | [Paquete .deb](#ubuntu-y-debian-paquete-deb) |
| Usarlo en otro Linux | [Programa suelto](#otros-linux-programa-suelto) |

> [!IMPORTANT]
> Se ha probado a mano en Windows y en un Ubuntu de casa, con un jugador real en la red local, pero **no por internet ni en
> un VPS**. Haz copias de los mundos que te importen.

## Antes de empezar

- **Windows 10 u 11 de 64 bits**, o **Linux amd64/arm64** (el `.deb` usa systemd). **macOS no está probado** y no hay
  descargas.
- Un navegador moderno. Colmena se abre en `http://127.0.0.1:8420`.
- Los servidores de cada juego los descarga cada plantilla al crear la instancia (con su huella SHA-256 comprobada);
  Colmena nunca incluye juegos.

### Comprobar que la descarga es auténtica

Cada versión trae un archivo `SHA256SUMS` con la huella de los demás:

```powershell
# Windows (PowerShell)
(Get-FileHash .\colmena-<versión>-windows-amd64-setup.exe -Algorithm SHA256).Hash.ToLower()
# compara con la línea del mismo archivo en SHA256SUMS
```

```sh
# Linux
sha256sum -c SHA256SUMS --ignore-missing
```

Esto detecta una descarga dañada o alterada en el camino, pero no un archivo cambiado en la propia página de descargas, porque
`SHA256SUMS` está al lado. Para eso, cada archivo lleva una **procedencia firmada** por GitHub, que dice de qué repositorio y
commit salió. Se comprueba con el [programa de GitHub](https://cli.github.com):

```sh
gh attestation verify colmena-linux-amd64 --repo skulls562/colmena
```

Además, `SHA256SUMS.minisig2` es la firma de quien mantiene el proyecto. Con
[minisign](https://jedisct1.github.io/minisign/) 2 o posterior y la clave de
[`internal/update/colmena.pub`](../internal/update/colmena.pub): `minisign -V -p colmena.pub -m SHA256SUMS`. `colmena update` lo hace solo.

Lo que sigue sin cubrir está en [SEGURIDAD.md](SEGURIDAD.md).

## Windows

### Instalador

1. Descarga `colmena-<versión>-windows-amd64-setup.exe`.
2. Ábrelo. Windows SmartScreen puede avisar de «editor desconocido» porque el instalador aún no está firmado con un
   certificado de código: es esperable. Elige *Más información → Ejecutar de todos modos* solo si comprobaste la huella.
3. Elige **para todos los usuarios** (pide administrador; instala en *Archivos de programa*) o **solo para mí** (sin
   administrador; instala en `%LOCALAPPDATA%\Programs\Colmena`).
4. Opciones del asistente:
   - *Iniciar Colmena al abrir sesión*: crea una **tarea programada** que lo arranca (oculto) cuando entras a Windows. No
     es un servicio de Windows: el programa todavía no implementa ese protocolo. Si tu cuenta no puede crear la tarea,
     el instalador usa un acceso directo en la carpeta *Inicio*.
   - *Permitir acceso desde la red local* (solo con administrador): Colmena escucha en toda la red y se crea una regla
     del Firewall solo para redes privadas y solo para la subred local. Léelo antes en
     [Abrirlo a la red local](#abrirlo-a-la-red-local-con-seguridad).
   - *Carpeta de los servidores* (solo la primera vez): la de Colmena u otra que elijas, por ejemplo en otro disco. En
     silencio, `/CARPETASERVIDORES="D:\Servidores"`. Ver [Elegir dónde van los servidores](#elegir-dónde-van-los-servidores-windows).
5. Abre **Colmena** desde el menú Inicio o el escritorio. Se abre [su ventana](#la-aplicación-de-windows).

Para desinstalar usa *Configuración → Aplicaciones*: apaga Colmena guardando los mundos y quita el programa. **No borra tus
datos** (servidores, mundos, cuentas) salvo que contestes que sí a la pregunta del final. En un desinstalado silencioso, solo se
borran con el parámetro `/BORRARDATOS`. Las carpetas que elegiste tú para tus servidores no se borran nunca.

### La aplicación de Windows

`colmena-app.exe` es una ventana con el panel dentro. Si Colmena está apagado, lo arranca.

- **Al cerrarla, tus servidores siguen encendidos** y Colmena queda junto al reloj. Clic derecho en su icono: *Abrir* o
  *Salir*, que pregunta si apagar también los servidores (guarda los mundos antes).
- La primera vez te pide crear la primera cuenta. Después recuerda tu sesión como un navegador, y caduca igual.
- Solo enseña el panel: los enlaces de fuera se abren en tu navegador. Antes de abrirlo comprueba que lo que escucha en el puerto es
  un Colmena de tu cuenta.
- Usa **WebView2**, de Microsoft, que ya viene con Windows 11 y con casi todos los Windows 10. Si falta, lo dice y abre el
  panel en tu navegador, que funciona igual.
- Los [avisos en el equipo](INSTALAR-IPHONE.md#avisos-en-el-teléfono) siguen necesitando un navegador: WebView2 no los tiene.
- Con `--https`, la ventana avisa la primera vez del certificado, como el navegador.
- Opciones: `--port 8420`, `--listen 0.0.0.0:8420`, `--data <carpeta>`, `--https`, `--browser` (en el navegador), `--quit` (cierra la
  ventana) y `--quit --stop` (además, apaga Colmena).

En Linux y macOS el panel se abre en el navegador.

### Versión portable (Windows)

1. Descarga `colmena-<versión>-windows-amd64-portable.zip` y descomprímelo **dentro de tu carpeta de usuario** (por ejemplo
   `Documentos\Colmena`). No en *Archivos de programa*: Colmena necesita escribir al lado.
2. Doble clic en **`Abrir-Colmena.cmd`**. Arranca Colmena oculta y abre [su ventana](#la-aplicación-de-windows).
3. Tus datos quedan en la carpeta `datos\` de al lado de `colmena.exe`. Para mudarte de PC, cierra Colmena y copia la carpeta
   entera.

**¿Y en `C:\Colmena` o en `D:\`?** Funciona, pero en la raíz de un disco Windows deja que las demás cuentas del PC cambien
lo que hay. Colmena cierra la carpeta `datos\` a las otras cuentas, pero **no** `colmena.exe`: si compartes el PC, no la pongas
ahí. En un pendrive (FAT32 o exFAT) o una unidad de red no se puede cerrar nada y Colmena lo avisa. Más en
[SEGURIDAD.md](SEGURIDAD.md#la-carpeta-de-datos).

Para cerrarla, clic derecho en el icono de junto al reloj, *Salir* y *Sí*: guarda los mundos y apaga todo. Ojo: si terminas el
proceso `colmena` en el Administrador de tareas con servidores encendidos, Windows los cierra de golpe (sin guardar el mundo).

## Linux

### Ubuntu y Debian: paquete .deb

```sh
sudo apt install ./colmena_<versión>_amd64.deb      # o _arm64.deb
```

Instala `/usr/bin/colmena`, crea el usuario de sistema `colmena` (sin shell ni contraseña) y la carpeta `/var/lib/colmena`, y
arranca el servicio `colmena.service`, endurecido y con reinicio automático. **Escucha solo en `127.0.0.1:8420`**; se cambia
en `/etc/default/colmena`, que no se pisa al actualizar.

Estado y registros: `systemctl status colmena` y `journalctl -u colmena -f`.

Para quitarlo: `sudo apt remove colmena`. Se detiene el servicio, pero **nunca** se borran `/var/lib/colmena` ni el usuario.

### Otros Linux: programa suelto

No hay paquete ni servicio: es el programa y lo arrancas tú, con tu usuario.

```sh
chmod +x colmena-linux-amd64          # o colmena-linux-arm64
./colmena-linux-amd64 serve
```

Se apaga con `Ctrl+C` y no vuelve a arrancar solo. Si quieres un servicio, tendrás que crearlo tú (puedes partir de
[`colmena.service`](../packaging/linux/colmena.service)).

### Límites de RAM y CPU en Linux

Colmena usa *cgroups v2* para limitar cada instancia. La unidad ya delega esa parte a Colmena (`Delegate=yes`). Si tu
sistema usa cgroups v1 o no delega controladores, Colmena funciona igual pero lo avisa en la instancia («sin cgroups v2,
los límites de RAM y CPU no se aplican»).

## Primer arranque

1. Arranca Colmena y abre `http://127.0.0.1:8420`. Verás «crear la primera cuenta».
2. Escribe un usuario (3 a 32 caracteres: minúsculas, números, `.`, `_`, `-`; o un correo) y una contraseña de **10 a
   128 caracteres** (no puede ser igual al usuario).
3. Listo: entras directo y puedes crear tu primera instancia desde *Nueva instancia*.

**Hazlo nada más arrancar, y antes de abrirlo a la red.** No se pide ningún código: hasta que exista esa primera cuenta,
el primero que llegue a la página (otra persona de tu red, de Internet si lo publicaste, u otra cuenta de tu PC) se queda
con el panel. En un servidor remoto, créalo desde la terminal antes de publicarlo.

### Crear la primera cuenta desde la terminal

Útil en un servidor remoto, o cuando hay un proxy delante:

```sh
sudo -u colmena colmena init --data /var/lib/colmena      # Linux con el .deb
./colmena-linux-amd64 init --username admin               # programa suelto (en Windows, colmena.exe init)
```

Pregunta la contraseña (sin mostrarla; la contraseña nunca va como opción para que no quede en el historial).

### Contraseña olvidada

```sh
sudo -u colmena colmena init --reset --username admin --data /var/lib/colmena
```

Cambia la contraseña de esa cuenta y cierra sus sesiones. Hay que hacerlo en el propio equipo: quien puede escribir en la
carpeta de datos ya es dueño de Colmena.

Las cuentas creadas con un correo también la pueden recuperar desde la pantalla de entrada, si hay envío de correos configurado.

### Dónde guarda todo

| Sistema | Carpeta de datos |
|---|---|
| Windows (instalador) | `%LOCALAPPDATA%\Colmena` |
| Windows portable | `datos\` junto a `colmena.exe` |
| Linux con el servicio | `/var/lib/colmena` |
| Linux a mano | `$XDG_DATA_HOME/colmena` o `~/.local/share/colmena` |

Lo mejor es dejar la de por defecto. Se cambia con `--data <carpeta>`: usa una **solo para Colmena**, nunca la raíz de un disco ni
una carpeta con otras cosas, porque Colmena la cierra a las demás cuentas del equipo y con otras cosas dentro no lo hace
([detalles](SEGURIDAD.md#la-carpeta-de-datos)). Dentro hay: `colmena.db` (cuentas, instancias y registro de auditoría), `session.key`
(clave que firma las sesiones; es secreta), `instances/` (una carpeta por servidor), `trash/` (instancias borradas, por si
te arrepientes) y `templates/` (tus propias plantillas, ver [PLANTILLAS.md](PLANTILLAS.md)).
**Haz copia de toda la carpeta** con Colmena parada para llevarte todo a otro equipo.

### Elegir dónde van los servidores (Windows)

- **Los nuevos:** al instalar, o en *Administración → Carpetas*. Cada uno crea ahí su propia carpeta. Los que ya tienes no se mueven.
- **Uno en concreto:** al crearlo, en las opciones avanzadas.
- **Mover uno que ya tienes:** apágalo y usa *Ajustes → Carpeta del servidor → Mover…*. Colmena lo copia, comprueba que cada
  archivo llegó igual y solo entonces borra lo de antes. Hace falta sitio para las dos copias mientras dura. Si se va la luz o algo falla, el
  servidor sigue entero en una de las dos y el resto se limpia al volver a arrancar.
- **Abrir carpeta** la enseña en el Explorador; solo sale si estás en el mismo equipo.

La carpeta tiene que ser nueva o estar vacía, en un disco fijo NTFS o ReFS. No valen la raíz de un disco, las de Windows y los
programas, AppData, OneDrive, una carpeta personal entera (sí una dentro de Documentos), la de datos o copias de Colmena, la de otro
servidor ni las de red. Colmena la cierra a las demás cuentas del equipo.

Un servidor borrado desde una carpeta elegida queda en `.colmena-papelera\`, a su lado. Esas carpetas **no van dentro de la de datos**:
cópialas aparte si te mudas de equipo. Si el disco no está conectado, el servidor no se enciende y lo dice. Un archivo
`.colmena\instancia.txt` marca de qué servidor es cada carpeta: no lo borres.

En Linux los servidores van siempre dentro de la carpeta de datos, que es lo único que el servicio puede escribir.

## Abrirlo a la red local con seguridad

Por defecto Colmena solo escucha en `127.0.0.1`: nadie más en tu red lo ve. Para abrirlo, indica dónde escuchar:

```sh
colmena serve --listen 0.0.0.0:8420          # toda la red; o una dirección concreta: --listen 192.168.1.20:8420
```

En Linux con el servicio, edita `/etc/default/colmena` (`COLMENA_LISTEN=0.0.0.0:8420`) y `sudo systemctl restart colmena`. En
Windows, marca la opción del instalador (solo al instalar para todos los usuarios). En la portable, cierra Colmena y añade
`--listen 0.0.0.0:8420` al final de la línea de `Abrir-Colmena.cmd`, para que siga usando su carpeta `datos`. Instalada solo para
ti: `"%LOCALAPPDATA%\Programs\Colmena\colmena-app.exe" --listen 0.0.0.0:8420`. Estas dos últimas no crean la regla del Firewall
del panel: si Windows pregunta, permite solo las redes privadas.

Cosas que tienes que saber antes:

1. **Va sin cifrar (HTTP) salvo que añadas `--https`** ([HTTPS propio](#https-propio)). Sin él, cualquiera en tu red que
   pueda ver el tráfico podría leer tu contraseña de acceso. Colmena avisa de esto en su registro cada vez que arranca así. En una red doméstica de confianza es razonable; en una red
   compartida (universidad, oficina, coworking) **no lo hagas**.
2. **Crea tu cuenta primero.** Mientras no exista, cualquiera que llegue a la página puede crearlo y quedarse con
   el panel. Créalo antes de usar `--listen`, o con `colmena init`.
3. **Entra por la dirección IP**, p. ej. `http://192.168.1.20:8420`. Si entras por un nombre (`http://servidor:8420`)
   Colmena responde `bad_host`: es una defensa contra ataques desde páginas web ajenas. Si quieres usar un nombre, ponlo
   con `--public-url`.
4. **Firewall.** En Linux abre el puerto solo a tu red (por ejemplo `sudo ufw allow from 192.168.1.0/24 to any port 8420`).
   En Windows, la opción del instalador para el panel crea una regla solo para redes privadas y la subred local. Los
   puertos de los **juegos** tienen su propia regla: TCP entrante, solo subred local, redes privadas y públicas (la de casa
   suele estar marcada como pública), solo para `colmena.exe` y el Java que descarga Colmena. La crea el instalador
   (pide permiso de administrador) o, si no, la aplicación la pide al encender el primer servidor; el desinstalador la quita.
5. **No lo expongas a Internet** (no reenvíes el puerto 8420 en el router). Si necesitas verlo desde fuera de casa,
   usa una VPN (WireGuard, Tailscale), un túnel SSH (`ssh -L 8420:127.0.0.1:8420 usuario@servidor`) o un proxy con HTTPS.
6. Hay límite de intentos de acceso (5 fallos por usuario y dirección cada 15 minutos) y todo queda en el registro de
   auditoría, pero eso no sustituye lo anterior.

## HTTPS propio

Cifra el panel sin poner nada delante. Está apagado por defecto y sirve para la red local o Tailscale:

```sh
colmena serve --listen 0.0.0.0:8420 --https
```

En Linux con el servicio, `COLMENA_ARGS=--https` en `/etc/default/colmena` y `sudo systemctl restart colmena`. En Windows
el instalador todavía no lo ofrece: cierra Colmena (*Salir* y *Sí*) y ábrela con `colmena-app.exe --https`. Con HTTPS, la dirección es `https://` y la de
`http://` deja de funcionar: cambia tus marcadores (y, en un Linux de escritorio, abre el panel desde el navegador, porque el icono
«Colmena» sigue apuntando a `http://`).

- **El navegador avisa la primera vez** de que no conoce el certificado: lo firma tu propia Colmena. Compara la huella SHA-256 del
  aviso (*detalles del certificado*) con la que Colmena enseña al arrancar y acéptalo solo si es la misma. Con el servicio:
  `journalctl -u colmena | grep Huella`. También sale de
  `openssl x509 -in <carpeta de datos>/colmena-https.crt -noout -fingerprint -sha256`.
- **Cuándo cambia la huella** (y vuelve a avisar): al renovarse, a los 11 o 12 meses, y si el equipo estrena una dirección IPv4 o
  un nombre. Para que no pase lo segundo, fija la IP del equipo en tu router. Los archivos son `colmena-https.crt` y
  `colmena-https.key`; bórralos con Colmena cerrada para empezar de nuevo.
- **Para entrar por un nombre** y no por la IP, añade `--public-url https://mi-equipo.local:8420`. Sin él responde `bad_host`.
- **No basta para el iPhone.** Safari deja usar el panel tras aceptar el aviso, pero la app instalable y los avisos en el
  teléfono piden un certificado de confianza. Usa `tailscale serve`: [Instalar en el iPhone](INSTALAR-IPHONE.md). En Chrome tampoco se
  instala como app con un certificado autofirmado.
- **No la expongas a Internet** por tener `--https`: para eso sigue haciendo falta un proxy, una VPN o un túnel.

Con un certificado tuyo no hay aviso. Ya activan HTTPS, sin `--https`:

```sh
colmena serve --listen 0.0.0.0:8420 --tls-cert /ruta/panel.crt --tls-key /ruta/panel.key --public-url https://panel.ejemplo.com:8420
```

El `.crt` lleva también los intermedios. Colmena tiene que poder leer los dos archivos (con el servicio, el usuario `colmena`, que
no ve `/home` ni `/root`) y los recarga solos, en un minuto, cuando otro programa los renueva. Con Tailscale puedes sacarlos con
`tailscale cert <equipo>.<red>.ts.net`.

No lo juntes con un proxy o con `tailscale serve` que apunten a `http://127.0.0.1:8420`: ya cifran ellos, y no podrían hablar con
Colmena.

## Usarlo desde el móvil como una app

En la biblioteca, **Úsalo en el celular** guía paso a paso: abrir Colmena a la red de casa, el código QR con la dirección, qué
hacer si no carga, el aviso del certificado, la pantalla de inicio y el uso fuera de casa. Por la wifi basta el navegador del
teléfono.

Con HTTPS (por ejemplo `tailscale serve`) puedes añadir Colmena a la pantalla de inicio del iPhone o de Android y usar la vista
**Hoy**, y recibir avisos si un servidor se cae, alguien pide entrar o falla una copia: [Instalar en el iPhone](INSTALAR-IPHONE.md).

## Detrás de un proxy con HTTPS

Para publicarlo con un nombre y certificado (Caddy, nginx...): deja Colmena escuchando solo en local, y dile cuál es su
dirección pública y que cree en el proxy de este mismo equipo:

```sh
colmena serve --listen 127.0.0.1:8420 --public-url https://juegos.ejemplo.com --trust-proxy
```

En Linux con el servicio, en `/etc/default/colmena`:

```
COLMENA_LISTEN=127.0.0.1:8420
COLMENA_ARGS=--public-url https://juegos.ejemplo.com --trust-proxy
```

- `--public-url` es la dirección que ve el navegador. Hace que Colmena acepte ese nombre en `Host`/`Origin`, marque la
  cookie de sesión como `Secure` si es `https`. El alta de la primera cuenta por la web no pide ningún código,
  así que con un proxy **crea la primera cuenta antes con `colmena init`**.
- `--trust-proxy` hace que Colmena crea el `X-Forwarded-For` que añade el proxy, **solo si el proxy está en este mismo
  equipo**. Sirve para que el límite de intentos y la auditoría vean la IP real de cada persona y no la del proxy.
  Nunca lo actives si Colmena es alcanzable directamente por otros equipos.
  - **Sin esta opción**, 20 contraseñas malas de cualquiera dejan a todos sin poder iniciar sesión durante 15 minutos: para
    Colmena todos vienen de la misma dirección. Colmena lo avisa en el registro y, a la dueña del equipo, en la página
    principal. Vale también para `tailscale serve` y Cloudflare Tunnel.
  - **Con ella**, un programa de este mismo equipo puede inventarse la dirección y probar más contraseñas de las que tocan.
    Es inherente: no la uses en un equipo con cuentas de gente en la que no confías.
- **Usa un nombre solo para el panel** (`panel.ejemplo.com`), sin otros servicios en él ni en otros puertos suyos: el
  navegador manda la cookie de sesión a todos los puertos de un mismo nombre. Con HTTPS la cookie se llama
  `__Host-colmena_session`, así que otro subdominio tampoco puede cambiarla por la suya.
- El proxy debe conservar el `Host` original y permitir **WebSocket** (la consola en vivo lo usa).

Caddy (HTTPS automático):

```
juegos.ejemplo.com {
    reverse_proxy 127.0.0.1:8420
}
```

nginx:

```nginx
server {
    listen 443 ssl;
    server_name juegos.ejemplo.com;
    # ssl_certificate ...; ssl_certificate_key ...;

    location / {
        proxy_pass http://127.0.0.1:8420;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 1h;
    }
}
```

## Entrar con Google (credencial propia)

Es opcional: sin credencial Colmena no enseña nada de Google. Si tu versión no trae una, o quieres usar la tuya, créala una vez
en <https://console.cloud.google.com> (gratis):

1. Crea un proyecto.
2. En «Google Auth Platform», rellena la marca (nombre de la app y tu correo), elige público «Externo» y **publica la app**
   («En producción»). En modo de prueba solo entran los usuarios que apuntes a mano y los permisos caducan a los 7 días.
3. En «Clientes», crea un cliente OAuth de tipo **«TV y dispositivos limitados»** (TVs and Limited Input devices). Los otros
   tipos no sirven.
4. Copia el ID y el secreto en Colmena: «Administración» → «Seguridad» → «Avanzado: credencial de Google».

Después cada persona vincula su cuenta en «Mi cuenta» y ya puede usar «Entrar con Google». Colmena no necesita ninguna dirección
pública ni HTTPS para esto, pero sí salida a Internet y la hora del equipo bien puesta.

### Elegir la cuenta sin escribir códigos

Las versiones publicadas llevan además una segunda credencial, de tipo **«App de escritorio»**. Con ella, en el navegador del
propio equipo de Colmena (o en la aplicación de Windows, que abre el navegador) basta con elegir la cuenta de Google. Desde
otro equipo, el móvil o una dirección pública sigue saliendo el código. Si configuras tu propia credencial en el panel, se usa
solo el código. Al compilar desde el código, las dos credenciales se pasan con `COLMENA_GOOGLE_CLIENT_ID` y `_SECRET`, y con
`COLMENA_GOOGLE_DESKTOP_CLIENT_ID` y `_SECRET`.

## Cuentas con correo (SMTP)

Para que se puedan crear cuentas con un correo, y recuperar su contraseña, Colmena tiene que poder mandar un código. Se configura
en «Administración» → «Seguridad» → «Envío de correos (SMTP)»: servidor, puerto (587 con STARTTLS o 465 con TLS), remitente y,
si el servidor los pide, usuario y contraseña. Solo se envía cifrado. Con Gmail hace falta una «contraseña de aplicación». Sin
esto, se crean cuentas con nombre de usuario o con Google.

## Actualizar

En una terminal del equipo donde corre Colmena:

```powershell
& "$env:LOCALAPPDATA\Programs\Colmena\colmena.exe" update     # Windows, instalada «solo para mí»
```

```sh
sudo colmena update                                           # Linux con el .deb
./colmena-linux-amd64 update                                  # programa suelto
```

Busca la última versión publicada, comprueba su **firma** y su huella, **prueba que arranca** y solo entonces cambia el programa. Si algo no
cuadra, no toca nada. No instala nunca una versión anterior y, desde una estable, no pasa a una de prueba.

- **Después, reinicia Colmena**: la que está abierta sigue siendo la vieja. Al cerrarse apaga los servidores de juego. Con el servicio de Linux:
  `sudo systemctl restart colmena`.
- **Con el `.deb`** no cambia el programa, que es del sistema: deja descargado el paquete nuevo, ya comprobado, y te dice la orden
  de `apt` para instalarlo.
- **En Windows «para todos los usuarios»** abre PowerShell como administrador; la ruta es `C:\Program Files\Colmena\colmena.exe`. En la
  portable, la de su carpeta.
- **Volver atrás:** la versión anterior queda al lado, como `colmena-anterior.exe` (con `-anterior` al final en Linux), hasta la siguiente
  actualización. Con Colmena cerrada, borra `colmena.exe` y quítale el `-anterior`. Si la nueva ya había cambiado la base de datos, puede que la
  vieja no la entienda: para eso es la copia de la carpeta de datos.
- **Solo cambia el programa** (`colmena`), no la ventana de Windows (`colmena-app.exe`), que apenas cambia. Si una versión cambia también esa, el servicio de Linux, los accesos directos o el instalador, sus notas dirán
  que uses una de las formas de abajo. Windows seguirá enseñando el número viejo en *Aplicaciones*.
- **«Esta Colmena no lleva la clave pública»** o **«no está firmada»**: esa versión se publicó sin firma. Usa una de las formas de abajo.

**Desde el panel.** Al pie del menú (en el móvil, en *Mi cuenta*), «Buscar actualizaciones». En Windows el botón «Actualizar» hace lo mismo
que `colmena update`, tras pedir tu contraseña; si Colmena está instalada para todos los usuarios y no puede escribir su programa, falla sin
cambiar nada: usa la orden.

En **Linux con el `.deb`** (o con `install.sh`), desde la 1.1, el mismo botón lo hace todo: descarga la versión nueva y la que tienes, comprueba
sus firmas, prueba que la nueva arranca, para el servicio (y con él los servidores de juego), guarda una copia de la base de datos, instala y
enciende. Si la nueva no se mantiene en marcha, vuelve la de antes con su base de datos y el panel lo dice. Después se encienden solo los servidores con
arranque automático.

- **La primera vez hay que hacerlo a mano**, porque las versiones anteriores a la 1.1 no traen esta pieza: `sudo colmena update` y la orden que te diga.
- **Quién lo hace:** no es Colmena, que sigue sin permisos, sino una unidad aparte del sistema, `colmena-update.service`
  ([qué puede y qué no](SEGURIDAD.md#actualizar-desde-el-panel-en-linux)). Su registro: `journalctl -u colmena-update`. También sirve sin el panel:
  `sudo systemctl start colmena-update`.
- **Para que no se pueda pedir desde el panel:** `sudo systemctl disable --now colmena-update.path`. Quedan el aviso y la orden, y las
  actualizaciones no lo vuelven a activar.
- **Con un `.rpm` hecho por ti, el programa suelto u otro gestor de paquetes** no hay botón: el panel muestra la orden o el enlace.

**El aviso.** Al abrir *Administración*, Colmena pregunta a GitHub si hay una versión más nueva y lo dice ahí, con la orden para tu equipo. Es una
consulta normal, que como cualquier otra enseña tu dirección IP; no manda datos tuyos ni instala nada. Se apaga en
*Administración → Seguridad*.

También puedes hacerlo a mano:

- **Instalador de Windows:** ejecuta el instalador de la versión nueva encima. Si Colmena está abierta, te pedirá cerrarla.
  Para tus servidores desde el panel antes.
- **.deb:** instala el paquete nuevo con `apt`.
- **Programa suelto:** cambia el archivo por el nuevo.
- **Portable:** cierra Colmena, reemplaza `colmena.exe` y `colmena-app.exe` por los nuevos y conserva la carpeta `datos\`.

Tus datos y cuentas se conservan en todos los casos. Haz una copia de la carpeta de datos antes de cambiar de versión.
Estas formas comprueban la huella, pero no la firma.

## Compilar desde el código

Solo hace falta para desarrollar, para macOS (**sin probar**) o para el [relay](RELAY.md). Necesitas [Git](https://git-scm.com),
[Go](https://go.dev/dl/) (la versión de `go.mod`, 1.27) y, para incluir la interfaz, [Node](https://nodejs.org) 20.19 o
superior (se prueba con Node 24):

```sh
git clone https://github.com/skulls562/colmena
cd colmena
cd web && npm ci && npm run build && cd ..     # genera web/build (si lo omites, sale una página de reserva)
```

- **Windows** (PowerShell, 10 u 11 de 64 bits):

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build.ps1
```

  En `dist\` queda la versión portable (`...-portable.zip`). Con [Inno Setup 6](https://jrsoftware.org/isdl.php), añadir
  `-Instalador` genera además el instalador.

- **Linux y macOS:**

```sh
sh scripts/build.sh
./dist/colmena-linux-amd64 serve               # o colmena-linux-arm64, colmena-darwin-arm64...
```

  `sh scripts/build.sh 1.0.0 --paquetes` genera además los paquetes (necesita [nfpm](https://nfpm.goreleaser.com)).

En macOS el aislamiento solo agrupa y cierra los procesos: no limita RAM ni CPU, no hay instalador y **no se ha probado en
un Mac real**.

## Problemas frecuentes

| Síntoma | Causa y solución |
|---|---|
| `no se pudo escuchar en 127.0.0.1:8420 (¿ya hay otro Colmena abierto?)` | El puerto está ocupado o Colmena ya está en marcha. Cierra la otra, o usa `--listen 127.0.0.1:8421`. Solo puede haber un Colmena por carpeta de datos. |
| `bad_host` (421) | Entraste por un nombre que Colmena no conoce. Usa la IP o `--public-url`. |
| `bad_origin` (403) | La petición viene de otro sitio o el proxy no conserva `Host`/`Origin`. Revisa el proxy. |
| `Client sent an HTTP request to an HTTPS server` | Colmena está con [HTTPS propio](#https-propio): entra con `https://`. |
| El navegador dice que el certificado no es de confianza | Es lo esperable con `--https`. Compara la huella antes de aceptarlo ([HTTPS propio](#https-propio)). |
| La consola en vivo no conecta detrás de un proxy | Falta permitir WebSocket (`Upgrade`/`Connection`) en el proxy. |
| «sin cgroups v2, los límites de RAM y CPU no se aplican» | Tu sistema no delega cgroups a Colmena. El servicio systemd incluido sí los delega (`Delegate=yes`); si lo lanzas a mano, Colmena funciona sin esos límites. |
| «La carpeta de datos no se pudo proteger» | Otras cuentas del PC pueden entrar en ella. El registro dice el motivo: mueve la carpeta a un disco NTFS dentro de tu usuario, o usa una solo para Colmena. Si nadie más usa el PC, puedes seguir igual. |
| `Access is denied` o «Acceso denegado» en Windows con una carpeta que antes funcionaba | La carpeta es de otra cuenta: reinstalaste Windows, conectaste el disco a otro PC o abriste Colmena una vez con otro usuario. Tus datos siguen ahí. Con Colmena cerrada, en una consola de administrador: `icacls "C:\ruta\datos" /setowner TU_USUARIO /T /C` y luego `icacls "C:\ruta\datos" /reset /T /C`. Al abrir Colmena, la vuelve a cerrar para ti. |
| Falta `colmena.exe` y hay un `colmena-anterior.exe` | Se fue la luz justo al actualizar. Quítale el `-anterior` al nombre y repite `colmena update`. |
| El panel dice que el actualizador del sistema no respondió (Linux) | Mira `systemctl status colmena-update.path`. Si se pidió muchas veces seguidas, systemd lo frena: `sudo systemctl reset-failed colmena-update.service` y `sudo systemctl restart colmena-update.path`. |
| El panel dice que la actualización se quedó a medias (Linux) | El motivo está en `journalctl -u colmena-update`. Instala a mano el `.deb` de la versión que quieras. Si es la de antes y dice que la base es de una versión más nueva, para el servicio y devuelve la copia: `sudo -u colmena colmena database --restore --data /var/lib/colmena`. |
| SmartScreen avisa en Windows | El instalador/ejecutable aún no está firmado. Comprueba su huella en `SHA256SUMS`. |
