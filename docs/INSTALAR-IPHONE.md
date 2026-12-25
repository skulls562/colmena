# Instalar Colmena en el iPhone (y en Android)

Colmena se puede añadir a la pantalla de inicio como una app más («PWA»). Abre a pantalla completa, con su icono, y trae
la vista **Hoy** pensada para usarla con un dedo. No hace falta tienda de aplicaciones, cuenta de desarrollador ni pagar nada.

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
   colmena --public-url https://<equipo>.<red>.ts.net --trust-proxy
   ```
   (ver «Detrás de un proxy con HTTPS» en [INSTALACION.md](INSTALACION.md#detrás-de-un-proxy-con-https)).

**`--https` no sirve para esto.** El [HTTPS propio](INSTALACION.md#https-propio) de Colmena usa un certificado que firma ella misma, y el
iPhone no instala la web ni permitirá avisos push con un certificado en el que no confía. Tailscale Serve sí da uno de confianza. No
uses los dos a la vez: con `serve`, deja Colmena sin `--https`.

No uses «Funnel» de Tailscale: publicaría Colmena en Internet. Con `serve` solo entran tus dispositivos.

## Instalar

1. En el iPhone abre **Safari** (otros navegadores de iOS no instalan webs) y entra en `https://<equipo>.<red>.ts.net`.
2. Inicia sesión.
3. Pulsa **Compartir** (el cuadrado con la flecha) → **Añadir a pantalla de inicio** → **Añadir**.
4. Abre «Colmena» desde el icono. En Android (Chrome): menú ⋮ → **Instalar aplicación**.

## Qué verás

- Abajo, una barra con **Instancias**, **Hoy**, **Administración** (si eres admin) y **Cuenta**.
- **Hoy**: tus servidores con **Encender / Apagar** (si hay jugadores conectados pide confirmación), la cola de **solicitudes de
  entrada** de la portería con **Aceptar / Rechazar**, las últimas ~20 líneas de la consola de la instancia que elijas (solo
  lectura) y el estado de las copias.
- Si pierdes la conexión con el servidor, una página dice «Sin conexión con el servidor» y reintenta sola.
- Cuando hay una versión nueva de la interfaz aparece un aviso «Hay una versión nueva» con el botón **Recargar**. Nunca se
  recarga sola.
- El idioma (español o inglés) se cambia en **Cuenta**.

## Qué guarda y qué no (privacidad)

El service worker solo guarda el esqueleto estático de la interfaz (JavaScript, estilos, fuentes e iconos) y la página sin
conexión. **Nunca** guarda `/api`, la consola en vivo ni ninguna respuesta con tus datos o con credenciales. No se envía nada a
servicios externos. Se desactiva si el navegador manda «No rastrear» o si escribes `localStorage.setItem('colmena.pwa','off')`
en la consola del navegador.

## Limitaciones de iOS

- **Sin avisos push todavía.** Las notificaciones (por ejemplo «alguien pide entrar») no están implementadas; por ahora abre
  Colmena para ver la cola en **Hoy**. Está en la lista de pendientes.
- iOS suspende las apps en segundo plano: la consola en vivo se reconecta al volver, y puede tardar unos segundos.
- iOS puede borrar los datos de una web instalada si no la usas en semanas; solo perderías la sesión (vuelves a iniciar).
- No hay instalación sin Safari, ni sin HTTPS.
- Cada actualización de la interfaz se aplica al pulsar **Recargar**; hasta entonces sigue la versión anterior.
