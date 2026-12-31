# Bot de Discord compartido (avanzado y opcional)

Un solo bot de Discord para varias Colmena. Una persona lleva la **central** (`colmena-bot`), que tiene el token, y las Colmena de los
demás la llaman hacia fuera: no crean ningún bot ni abren puertos.

> **No hay ninguna central oficial.** Colmena no trae ninguna fijada y, mientras no pongas una, el bot compartido no se ofrece. Si no
> conoces a quien la lleva, crea [tu propio bot](INSTALACION.md#bot-de-discord-opcional): es gratis y nadie más ve nada.

- [Qué ve y qué puede hacer la central](#qué-ve-y-qué-puede-hacer-la-central)
- [Usar una central](#usar-una-central)
- [Llevar una central](#llevar-una-central)

## Qué ve y qué puede hacer la central

Quien lleva la central, o quien entre en su equipo, **puede**:

- Ver las órdenes de Discord y sus respuestas: el nombre de tu cuenta, los de los servidores y de los **jugadores**, su estado, su versión, su
  memoria y sus **direcciones** para entrar desde fuera. La de tu red de casa no se le manda: mírala en Colmena.
- **Encender, apagar y reiniciar** servidores en nombre de cualquiera que se haya unido, con los permisos de esa persona.
- Escribir en Discord como el bot.

**No puede** ver ni pedir nada de quien no se ha unido, ni ver tu contraseña, ni usar la consola, los archivos, las copias o la
administración: el bot no tiene esas órdenes. Cada Colmena vuelve a comprobar los permisos en cada orden.

Discord también ve las órdenes y las respuestas, igual que con un bot propio. La central guarda, de cada persona unida, su
identificador de Discord, a qué Colmena va y desde cuándo; y de cada Colmena, su clave pública y su última conexión. No guarda las órdenes,
las respuestas, los nombres ni las direcciones IP.

## Usar una central

### La dueña del equipo

Quien lleva la central te da tres datos: la **dirección** (`wss://…/colmena`), la **clave pública** y, si quiere, la **invitación** al
Discord donde está el bot. Ninguno es secreto, pero pídeselos por un canal en el que sepas que es esa persona: la clave es lo que
impide que otro se haga pasar por la central.

1. **Administración → Conexiones → Bot de Discord → Central del bot compartido (avanzado)**: pega los datos y guarda. Pide tu contraseña.
2. Elige **Compartido**, lee el aviso y pulsa **Usar el bot compartido**.

Si tu Colmena ya venía con una central, el primer paso está hecho. Puedes poner otra; la tuya gana.

### Cada persona

1. **Mi cuenta → Conexiones → Discord → Pedir un código**, con tu contraseña.
2. Entra en el Discord del bot, si todavía no estás en ninguno donde esté.
3. Escribe la orden que te enseña Colmena: `/vincular codigo:…`. El código vale una vez y 10 minutos.

Escribe el código solo en la orden del bot, no en un mensaje. Cada cuenta de Discord se une a una sola Colmena por central.

### Dejarlo

- Quitar tu vínculo: **Mi cuenta → Conexiones → Discord**, o `/desvincular` en Discord, que funciona aunque tu Colmena esté apagada.
  Cambiar la contraseña también lo quita.
- Dejar de usarlo en todo el equipo: elige **Apagado** o **Mi propio bot**. Desde ese momento tu Colmena no habla con la central.
  Los vínculos se conservan por si vuelves, y la central sigue recordando los identificadores; para borrarlos, que cada quien se
  desvincule antes.
- Los vínculos de tu propio bot y los del compartido van aparte: al cambiar de uno a otro hay que unirse otra vez.

### Si algo no va

| Aviso | Qué hacer |
|---|---|
| Se conectará cuando alguien pida un código | Nada: sin nadie unido, Colmena no se conecta |
| El bot compartido no contesta | Se reintenta solo, cada vez más espaciado (de segundos a 5 minutos). Si dura, avisa a quien lo lleva |
| No admite a esta Colmena | Te suspendieron: pregunta a quien lo lleva |
| Usa otra versión | Actualiza Colmena o pide que actualicen la central |
| No es la central esperada | La dirección o la clave están mal, o alguien se hace pasar por ella. No se le envió nada |
| Otra Colmena usa la misma identidad | Hay una copia de tu carpeta de datos en marcha: apágala |

## Llevar una central

Piénsalo antes. Los demás te confían sus servidores, eres responsable de los datos que pasan por tu equipo y, si alguien entra en él, entra
también en esa confianza. Empieza con gente que conozcas.

Hace falta un equipo con Linux y systemd (247 o posterior) siempre encendido y una dirección `wss://` que llegue a él. La guía usa Tailscale
Funnel, que es gratis y no abre puertos en el router.

### Lo que solo puedes hacer tú

Ningún instalador hace estos tres pasos por ti: **crear la aplicación de Discord**, **poner el token** y **decidir si publicas la central en Internet**.

### 1. Crear la aplicación de Discord

1. En el [portal de desarrolladores](https://discord.com/developers/applications), pulsa **New Application** y ponle nombre. No uses el de Colmena
   como si fuera un servicio oficial.
2. En **Bot**, pulsa **Reset Token** y cópialo. Quien lo tenga controla el bot: no lo mandes por ningún chat.
3. En **Bot**, deja apagados los tres **Privileged Gateway Intents**: no hacen falta. Desactiva **Public Bot** si solo tú vas a añadirlo a servidores de Discord.
4. En **General Information**, pon la dirección de tu [política de privacidad](#plantilla-de-privacidad).
5. Añade el bot al Discord donde se usará, con `https://discord.com/oauth2/authorize?client_id=ID&scope=bot+applications.commands&permissions=0`,
   cambiando `ID` por el **Application ID**. No pide permisos. Crea ahí una invitación que no caduque: es la que das a los demás.

Usa una aplicación nueva, no la de tu bot propio: dos programas con el mismo token se estorban.

### 2. Instalar

La central no se publica ya compilada: [compílala desde el código](INSTALACION.md#compilar-desde-el-código). Necesitas saber ya la
dirección pública; con Tailscale es el nombre completo del equipo (`tailscale status --json`, campo `DNSName`, sin el punto final). Desde la carpeta del repositorio:

```sh
sh scripts/build.sh
sudo COLMENA_BASE_URL=file://$PWD/dist COLMENA_BOT_ADDRESS=wss://equipo.red.ts.net/colmena sh dist/install-bot.sh
```

Comprueba las huellas, crea el usuario de sistema `colmena-bot` (sin shell ni contraseña), la clave de la central y el servicio, y enseña la **dirección** y la **clave
pública**. La dirección forma parte de lo que se firma: si va con puerto, ponlo (`wss://equipo.red.ts.net:8443/colmena`). Repetir la
orden actualiza y conserva todo.

### 3. Poner el token

```sh
sudo nano /etc/colmena-bot/discord-token
sudo systemctl start colmena-bot
journalctl -u colmena-bot -f
```

Pega el token, solo, y guarda. El archivo es de `root` con permisos `600`, y systemd le pasa una copia al servicio. **No lo pongas en una orden ni en una variable:**
quedaría en el historial y otros usuarios podrían verlo; el programa no lo acepta así. Mientras el archivo esté vacío, el servicio no arranca.

### 4. Decidir si la publicas

Hasta aquí la central solo escucha en `127.0.0.1:7480`: nadie llega a ella. Publicarla es **abrir un programa de tu equipo a todo Internet**, y
es tu decisión. Antes, mira qué publicas ya:

```sh
tailscale funnel status
tailscale serve status
```

> **Funnel abre un puerto entero.** Si en el `443` ya sirves algo solo para tu red de Tailscale (un panel, por ejemplo), activar Funnel ahí lo
> publicaría también. En ese caso usa el `8443` o el `10000`, y crea la central con ese puerto en la dirección.

```sh
sudo tailscale funnel --bg --https=443 http://127.0.0.1:7480     # o --https=8443
tailscale funnel status
```

La primera vez, Tailscale te pide activar Funnel y HTTPS en su web. El nombre de tu equipo queda en registros públicos de certificados. Para
cerrarla: la misma orden terminada en `off`, por ejemplo `sudo tailscale funnel --https=443 off`.

Otro proxy sirve si termina el TLS **en ese mismo equipo**, deja pasar WebSocket y **añade** a `X-Forwarded-For` la dirección de quien llama: los límites por
dirección usan el último valor.

### 5. Dar los datos

Da a cada persona la dirección, la clave pública y la invitación. `sudo -u colmena-bot colmena-bot info` repite las dos primeras.

Si compilas Colmena para otros, puedes fijarlas dentro con `COLMENA_BOT_ADDRESS`, `COLMENA_BOT_KEY` y `COLMENA_BOT_INVITE` al llamar a `scripts/build.sh` o `scripts/build.ps1`.
Vacías, no se ofrece ninguna. Al publicar desde GitHub se leen de las variables del repositorio con esos nombres. Aunque vaya dentro, nadie se conecta hasta
que la dueña de cada equipo lo elige.

### Mantenerla

```sh
sudo -u colmena-bot colmena-bot accounts               # Colmena vinculadas, sin nombres
sudo -u colmena-bot colmena-bot accounts disable ID    # suspender una (enable la vuelve a admitir)
sudo -u colmena-bot colmena-bot accounts remove ID     # olvidarla, con sus vínculos
sudo -u colmena-bot colmena-bot unlink PERSONA         # quitar a alguien, por su identificador de Discord
sudo -u colmena-bot colmena-bot block PERSONA          # dejar de atenderle (unblock lo deshace)
```

- **Copia de seguridad:** guarda `/var/lib/colmena-bot` en un sitio seguro. Dentro está la clave privada: si la pierdes, todas las Colmena tienen que
  cambiar la clave pública y todo el mundo tiene que unirse otra vez.
- **Si se filtra el token:** pulsa **Reset Token** en el portal, pon el nuevo en el archivo y `sudo systemctl restart colmena-bot`. No hace falta volver a unirse.
- **Si alguien entró en el equipo:** apágala, cambia el token e instala en otro equipo con **clave nueva**. Avisa a todos: con la clave vieja, esa persona
  puede hacerse pasar por la central.
- **Si el servicio se para con el código 78,** Discord no acepta el token o la aplicación. No se reintenta solo, porque insistir haría que Discord bloquease tu
  equipo: arréglalo y arráncalo a mano.
- **Límites:** caben 300 Colmena a la vez, y el servicio tiene topes de memoria, procesador y tareas.
- **Red:** el servicio solo habla con Internet y con su propio equipo; no llega a tu red de casa ni a la de Tailscale. Si tu DNS es el del router, el
  instalador dice cómo permitir solo ese.
- **Desinstalar:** `sudo sh dist/uninstall-bot.sh`; con `--purge` borra también la clave, los vínculos y el token. Cierra Funnel aparte.

### Plantilla de privacidad

Un mínimo para adaptar. Rellena lo que va entre corchetes. No es asesoramiento legal.

> - **Quién lo lleva:** [nombre], como un favor y sin garantías. Contacto: [correo].
> - **Qué pasa por él:** las órdenes que escribes al bot y sus respuestas, con nombres de servidores y jugadores y direcciones. No se guardan.
> - **Qué se guarda:** tu identificador de Discord, a qué Colmena estás unido y desde cuándo.
> - **Cuánto tiempo:** hasta que te desvincules con `/desvincular` o desde tu Colmena.
> - **Con quién se comparte:** con Discord, que transporta los mensajes, y con la Colmena a la que te uniste. Con nadie más, salvo obligación legal.
> - **Qué puede hacer quien lo lleva:** encender, apagar y reiniciar en tu nombre los servidores que tú puedas manejar.
> - **Tus derechos:** escribe a [correo] para consultar o borrar lo tuyo.
