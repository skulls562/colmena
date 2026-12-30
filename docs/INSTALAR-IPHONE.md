# Instalar Colmena en el iPhone (y en Android)

Colmena se puede añadir a la pantalla de inicio como una app más («PWA»). Abre a pantalla completa, con su icono, y trae
la vista **Hoy** pensada para usarla con un dedo. No hace falta tienda de aplicaciones, cuenta de desarrollador ni pagar nada.
Si solo quieres abrirla por la wifi de casa en el navegador, en la biblioteca tienes el botón **Úsalo en el celular** con los pasos
y un código QR.

## Qué necesitas

**HTTPS.** El iPhone solo deja instalar una web con un service worker si va por HTTPS (o `localhost`). Con `http://192.168.x.x`
puedes usar la interfaz en el navegador, pero no instalarla. La forma gratuita y sin abrir puertos es **Tailscale**:

1. Instala Tailscale en el equipo de Colmena y en el iPhone (cuenta gratuita) e inicia sesión en los dos.
2. En el equipo de Colmena, con Colmena escuchando en local (`127.0.0.1:8420`):
   ```
   tailscale serve --bg 8420
   ```
   Tailscale te da una dirección `https://<equipo>.<red>.ts.net` con certificado válido, solo visible dentro de tu red de Tailscale.
3. Dile a Colmena cuál es esa dirección, para que acepte las peticiones que llegan con ese nombre:
   ```
   colmena serve --public-url https://<equipo>.<red>.ts.net --trust-proxy
   ```
   En Windows la aplicación no tiene estas opciones: cierra Colmena (*Salir* y *Sí*) y, en PowerShell,
   `& "C:\Program Files\Colmena\colmena.exe" serve --public-url https://<equipo>.<red>.ts.net --trust-proxy`. Deja la ventana
   abierta; no se guardan, así que hay que repetirlo tras reiniciar el equipo.

   En Linux con el servicio va en `/etc/default/colmena`: `COLMENA_ARGS=--public-url https://<equipo>.<red>.ts.net --trust-proxy`, y luego
   `sudo systemctl restart colmena` (ver [Detrás de un proxy con HTTPS](INSTALACION.md#detrás-de-un-proxy-con-https)).

**`--https` no sirve para esto.** El [HTTPS propio](INSTALACION.md#https-propio) de Colmena usa un certificado que firma ella misma, y el
iPhone no instala la web ni permite avisos con un certificado en el que no confía. Tailscale Serve sí da uno de confianza. No
uses los dos a la vez: con `serve`, deja Colmena sin `--https`.

No uses «Funnel» de Tailscale: publicaría Colmena en Internet. Con `serve` solo entran tus dispositivos.

## Instalar

1. En el iPhone abre **Safari** (otros navegadores de iOS no instalan webs) y entra en `https://<equipo>.<red>.ts.net`.
2. Inicia sesión.
3. Pulsa **Compartir** (el cuadrado con la flecha) → **Añadir a pantalla de inicio** → **Añadir**.
4. Abre «Colmena» desde el icono. En Android (Chrome): menú ⋮ → **Instalar aplicación**.

## Avisos en el teléfono

Apagados hasta que los actives, en cada dispositivo por separado. Colmena te avisa, aunque la tengas cerrada, si **un servidor se
cae**, si **alguien pide entrar** en la portería o si **falla una copia**.

1. En el iPhone o el iPad (iOS 16.4 o posterior), abre Colmena **desde su icono**: en una pestaña de Safari no hay avisos. En
   Android y en el PC vale el navegador.
2. Ve a **Mi cuenta → Avisos → Avisos en este dispositivo**, pulsa **Activar avisos** y acepta el permiso.
3. Pulsa **Enviar uno de prueba**. Si falta algo (HTTPS, un certificado de confianza, instalarla, el permiso), esa misma sección lo dice.

- **Solo de lo que tu cuenta puede ver**, comprobado al mandar cada aviso.
- **Sin avalanchas:** si algo se repite (un servidor que se cae en bucle), llegan cada vez más espaciados, de uno por minuto a uno por
  hora como mucho, y el último siempre llega.
- **Se apagan** con **Desactivar** o al cerrar la sesión en ese dispositivo. Cambiar la contraseña o la verificación en dos pasos
  los apaga en los demás. Si pierdes el teléfono, cambia la contraseña: que la sesión caduque sola no basta.
- El equipo de Colmena necesita salida a Internet. No hay que abrir puertos: ni Google ni Apple se conectan a tu Colmena, y al tocar el aviso
  hace falta tener Tailscale encendido en el teléfono para que se abra.

## Qué verás

- Abajo, una barra con **Instancias**, **Hoy**, **Jugadores**, **Copias** y **Archivos**; arriba quedan la búsqueda, **Nueva
  instancia**, **Administración** (si eres la dueña del equipo) y **Mi cuenta**.
- **Hoy**: tus servidores con **Encender / Apagar** (si hay jugadores conectados pide confirmación), la cola de **solicitudes de
  entrada** de la portería con **Aceptar / Rechazar**, las últimas ~20 líneas de la consola de la instancia que elijas (solo
  lectura) y el estado de las copias.
- Si pierdes la conexión con el servidor, una página dice «Sin conexión con el servidor» y reintenta sola.
- Cuando hay una versión nueva de la interfaz aparece un aviso «Hay una versión nueva» con el botón **Recargar**. Nunca se
  recarga sola.
- El idioma (español o inglés) se cambia en **Mi cuenta → Perfil**.

## Qué guarda y qué no (privacidad)

El service worker solo guarda el esqueleto estático de la interfaz (JavaScript, estilos, fuentes e iconos) y la página sin
conexión. **Nunca** guarda `/api`, la consola en vivo ni ninguna respuesta con tus datos o con credenciales. No se envía nada a
servicios externos, salvo los avisos si los activas: los lleva el servicio del fabricante de tu navegador (Apple, Google, Mozilla o
Microsoft), que sabe cuándo te llega uno pero no puede leerlo, porque va cifrado. El nombre del servidor y del jugador sí se ven en la
pantalla bloqueada del teléfono. El service worker, y con él los avisos, se desactiva si el navegador manda «No rastrear» o si escribes `localStorage.setItem('colmena.pwa','off')`
en la consola del navegador.

## Limitaciones de iOS

- iOS suspende las apps en segundo plano: la consola en vivo se reconecta al volver, y puede tardar unos segundos.
- iOS puede borrar los datos de una web instalada si no la usas en semanas; solo perderías la sesión y los avisos (vuelves a iniciar y a activarlos).
- No hay instalación sin Safari, ni sin HTTPS.
- Cada actualización de la interfaz se aplica al pulsar **Recargar**; hasta entonces sigue la versión anterior.
