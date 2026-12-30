# Relay propio (avanzado y opcional)

> **Esto es opcional y avanzado. Colmena es 100 % gratis y funciona completo sin relay, sin VPS y sin dominio.** Esta guía es solo para quien **ya tiene su propio servidor** con dirección pública (un VPS, un servidor en casa de un familiar, el de su comunidad…) y quiere usarlo. Colmena no ofrece, no vende ni exige ningún relay, VPS ni dominio. Para jugar con tus amigos **gratis**, mira primero [las opciones sin relay](#opciones-gratuitas-sin-relay).

# Que tus amigos entren sin abrir puertos

Un **relay** es un programa pequeño (`colmena-relay`) que instalas en un servidor tuyo con dirección pública (por ejemplo un VPS que ya tengas). Tu Colmena se conecta a él desde casa, hacia
fuera, y tus amigos escriben en Minecraft una dirección como `amigos.juegos.ejemplo.com`. El relay lee a qué servidor van y les pasa por esa conexión.

- Sirve para **Minecraft Java**. Bedrock usa UDP y todavía no está.
- **No hay un relay público de Colmena**, ni gratis ni de pago. Cada quien instala el suyo (por qué, en [Antes de abrirlo a otros](#antes-de-abrirlo-a-otros)).
- El relay no decide quién entra. Eso lo hace la **portería** de tu Colmena, con tu lista.

## ¿Lo necesitas?

| Situación | Qué hacer |
|---|---|
| Tu casa tiene IP pública y puedes abrir un puerto en el router | **Sin relay**: ver [Sin túnel](#sin-túnel-ip-pública-y-reenvío-de-puerto) |
| Tu operador usa CG-NAT o no controlas el router | **Sin relay y gratis**: Playit.gg, Tailscale o ZeroTier (ver [abajo](#opciones-gratuitas-sin-relay)) |
| Ya tienes tu propio servidor con IP pública y quieres usarlo | Un relay (esta guía) |
| Solo juegan en tu casa | Nada: usa la dirección de la red local |

Para saber si tienes IP pública, compara la dirección WAN que enseña tu router con la que dice una web de «cuál es mi IP». Si no coinciden, o la del router empieza por `100.64` a
`100.127`, `10.`, `172.16` a `172.31` o `192.168.`, no la tienes.

## Qué hace falta

Solo si decides montar un relay. Nada de esto se necesita para usar Colmena.

1. **Un servidor con Linux y systemd y dirección pública** (por ejemplo un VPS que ya tengas; Debian, Ubuntu u otro; amd64 o arm64). No hace falta uno potente: el relay usa poca CPU y memoria. Lo que importa es que esté **cerca** de ti y de tus
   amigos, porque cada paquete da ese rodeo, y cuánto **tráfico** incluye al mes. Como punto de partida calcula entre 50 y 100 KB/s por jugador y mira después el consumo real con `colmena-relay accounts`.
2. **Un dominio** (o subdominio) en el que puedas crear registros DNS. Hay servicios de DNS gratuitos, pero eso lo eliges y lo gestionas tú.

## Paso a paso

En los ejemplos, el dominio es `juegos.ejemplo.com` y la IP del VPS, `203.0.113.10`. Cámbialos por los tuyos.

### 1. DNS

Crea dos registros (y sus equivalentes `AAAA` si el VPS tiene IPv6):

| Tipo | Nombre | Valor |
|---|---|---|
| `A` | `relay.juegos.ejemplo.com` | `203.0.113.10` |
| `A` | `*.juegos.ejemplo.com` | `203.0.113.10` |

- El asterisco es el **comodín**: hace que `amigos.juegos.ejemplo.com`, y cualquier otro nombre, lleguen al relay. También cubre las invitaciones, que llevan un código delante
  (`k7f3q2ztab.amigos.juegos.ejemplo.com`), **siempre que no crees un registro propio para `amigos.juegos.ejemplo.com`**.
- Usa un subdominio dedicado (`juegos.`), no la raíz de un dominio donde tengas web o correo.
- En Cloudflare, déjalos en «Solo DNS» (nube gris). Su proxy normal no deja pasar Minecraft.

Compruébalo: `nslookup loquesea.juegos.ejemplo.com` debe dar la IP del VPS. Puede tardar unos minutos.

### 2. Cortafuegos

Abre en el VPS, y en el panel de tu proveedor si tiene cortafuegos aparte, dos puertos TCP:

| Puerto | Para |
|---|---|
| `25565` | Los jugadores |
| `7443` | Tu Colmena |

```sh
sudo ufw allow 25565/tcp
sudo ufw allow 7443/tcp
```
No cierres el de SSH. Si siempre te conectas desde la misma IP, limita el `7443` a ella.

### 3. Instalar

El relay no se publica ya compilado: [compílalo desde el código](INSTALACION.md#compilar-desde-el-código) en el VPS (o
compílalo en otro Linux y copia allí la carpeta `dist/`). Desde la carpeta del repositorio:

```sh
sh scripts/build.sh
sudo COLMENA_BASE_URL=file://$PWD/dist COLMENA_RELAY_DOMAIN=juegos.ejemplo.com sh dist/install-relay.sh
```

Comprueba la huella de lo que descarga, crea el usuario de sistema `colmena-relay` (sin shell ni contraseña), la clave del relay en `/var/lib/colmena-relay` y un servicio
systemd endurecido: sin privilegios, con el sistema en solo lectura y con tope de memoria. Volver a compilar y repetir la orden **actualiza** y conserva la clave y las cuentas.

```sh
systemctl status colmena-relay
journalctl -u colmena-relay -f
```

**Guarda una copia de `/var/lib/colmena-relay` en un sitio seguro.** Dentro está la clave que tu Colmena reconoce; si la pierdes, hay que emparejar otra vez.

<details><summary>A mano, sin el instalador</summary>

```sh
colmena-relay init --data ./relay --domain juegos.ejemplo.com
colmena-relay serve --data ./relay
```
Todas las órdenes aceptan `--data` o la variable `COLMENA_RELAY_DATA`.
</details>

### 4. Emparejar tu Colmena

En el VPS:
```sh
sudo -u colmena-relay colmena-relay code create --label Casa
```
Sale una palabra larga que empieza por `colmena-`. Pégala en Colmena, en el túnel (o `POST /api/tunnel`). Sirve **una vez** y vence en una hora (`--expires 10m` a `168h`).

El código lleva la dirección del relay y la huella de su clave. Por eso Colmena reconoce a *tu* relay desde la primera conexión sin depender de certificados de terceros, y se niega a hablar
con otro que se ponga en su lugar. **Trátalo como una contraseña** hasta que lo uses.

### 5. Publicar un servidor

En el acceso de tu servidor de Minecraft, activa la **portería** y publícalo con un nombre, por ejemplo `amigos`. Pasa a tus amigos `amigos.juegos.ejemplo.com`. La primera vez verán «Servidor
privado»; tú verás su solicitud, la apruebas, y vuelven a entrar.

Un nombre es de la cuenta que lo usó primero, también cuando está desconectada: nadie puede quedarse con la dirección que ya tienen tus amigos.

## Gestionar cuentas

Cada Colmena emparejada es una cuenta con sus límites. Todo con `sudo -u colmena-relay` delante:

```sh
colmena-relay accounts                          # cuentas, túneles, conexiones y MB
colmena-relay accounts set ID --conns 20 --kbps 1024
colmena-relay accounts disable ID               # suspender; en unos segundos se corta
colmena-relay accounts enable ID
colmena-relay accounts remove ID                # borra la cuenta, sus nombres y su registro
```

| Límite por cuenta | De serie | Opción |
|---|---|---|
| Túneles (nombres) | 3 | `--tunnels` |
| Jugadores a la vez | 40 | `--conns` |
| Conexiones de una misma dirección | 6 | `--per-ip` |
| Ancho de banda, sumando los dos sentidos | 2048 KB/s | `--kbps` |

Las mismas opciones valen en `code create`. Los límites de **todo el relay** están en `/var/lib/colmena-relay/relay.json` (reinicia el servicio al cambiarlos): 500 conexiones, 12 a la vez y 60
nuevas por minuto por dirección, saludo de 1 KB en 5 segundos y corte tras 2 minutos de silencio. Para ti y tus amigos sobran.

**El 30 % de los jugadores de cada cuenta (12 de 40) se reserva a direcciones que ya jugaron en ella al menos un minuto**, para que unas pocas direcciones ajenas no dejen fuera a tus amigos. Quien entra por primera vez
usa el resto: si esperas a más de 28 personas nuevas a la vez, sube `--conns`. Dura lo que se guardan las direcciones (`keep_ip_hours`); con `0` no hay reserva. Del mismo modo, parte de los turnos para conectar una Colmena se
reserva a las casas desde las que ya entró alguna, hasta que se reinicie el relay. No protege de un ataque que llene las 500 conexiones de todo el relay.

Si dejas el relay a más gente, baja los límites de cada cuenta de modo que
la suma quepa en tu VPS.

Desinstalar: `sudo sh dist/uninstall-relay.sh` (con `--purge` borra también la clave y las cuentas).

## Qué ve y qué guarda el relay

- **Ve** la dirección de cada jugador, su nombre al entrar y el tráfico. Con las cuentas de Minecraft comprobadas (`online-mode=true`) el juego cifra la partida después de entrar; **con
  `online-mode=false` no va cifrada**, y quien controle el relay podría leerla.
- **Guarda** de cada conexión: cuenta, túnel, principio, final y bytes. La dirección del jugador se borra a las 48 horas (`keep_ip_hours`; con `0` no se guarda nunca) y el resto a los 30 días (`keep_days`).
  **No guarda nombres ni contenido.** La dirección de cada Colmena conectada solo está en memoria. De las credenciales y los códigos solo guarda la huella.
- **Hay que fiarse de quien lo administra.** Es él quien le dice a tu Colmena de dónde viene cada jugador, así que podría hacerse pasar por la dirección de un amigo aprobado. Con
  `online-mode=true` aún le faltaría su cuenta de Minecraft; **con `online-mode=false` entraría como él.** Usa un relay tuyo o de alguien de confianza.

## Antes de abrirlo a otros

Un relay para ti y tus amigos es poco riesgo. Uno abierto a desconocidos es un servicio en Internet con tu nombre detrás. Ten en cuenta que:

- **El programa no para un ataque DDoS.** Sus límites frenan a quien abusa de conexiones, no a quien llena la línea del VPS. De eso solo protege tu proveedor: mira qué incluye y qué hace si te atacan (muchos
  apagan la máquina).
- **Pagas tú el tráfico**, también el que no esperabas. Pon un aviso de gasto o elige un plan con tope.
- **Respondes tú** ante tu proveedor y, según tu país, ante la ley por lo que se publique desde ahí, y eres responsable de las direcciones de los jugadores, que son datos personales.
- **No abras uno gratis y sin moderar.** Da códigos solo a gente que conozcas, atiende las quejas y suspende al que abuse. Es la razón por la que este proyecto no ofrece uno.
- No es asesoramiento legal. Si vas a dejarlo a mucha gente, consulta las normas de tu país.

### Plantilla de términos de uso

Un mínimo para adaptar, si das códigos a otras personas. Rellena lo que va entre corchetes.

> **Uso del relay [juegos.ejemplo.com]**
>
> 1. Lo mantiene [nombre] como un favor, sin garantías: puede fallar, cambiar o cerrarse sin aviso. No se cobra por él.
> 2. Solo sirve para dar acceso a servidores de Minecraft Java propios o que tengas permiso para administrar.
> 3. No se permite: contenido ilegal; acoso; suplantar a personas o marcas; atacar a otros o usarlo para esconderse; saltarse los límites; revender el acceso; compartir tu código o tu vinculación.
> 4. Eres responsable de tu servidor, de quien juega en él y de cumplir las condiciones de Minecraft (EULA).
> 5. Hay límites de conexiones y de tráfico, y pueden cambiar.
> 6. Una cuenta que incumpla esto, o que ponga en riesgo a las demás, se suspende sin aviso previo.
> 7. Abusos y dudas: [correo]. Se contesta en [plazo].

### Plantilla de privacidad

> - **Qué se registra:** por cada conexión, la cuenta, el nombre del túnel, la hora de inicio y fin, los bytes y la dirección IP del jugador.
> - **Para qué:** que el servicio funcione y frenar abusos. Nada más.
> - **Cuánto tiempo:** la IP, [48 horas]; lo demás, [30 días]. Después se borra solo.
> - **Qué no se registra:** nombres de jugadores, mensajes ni nada de la partida.
> - **Con quién se comparte:** con nadie, salvo obligación legal. El servidor está en [proveedor, país].
> - **Quién más ve los datos:** el dueño del servidor de Minecraft ve en su Colmena el nombre y la IP de quien intenta entrar.
> - **Tus derechos y contacto:** escribe a [correo] para consultar o borrar lo que te afecte.

## Sin túnel: IP pública y reenvío de puerto

Si tu casa tiene IP pública, no hace falta relay y la conexión es más directa:

1. Activa la **portería** en el acceso del servidor. Colmena abre el puerto de los jugadores y esconde el servidor real.
2. En el router, reenvía el puerto TCP del servidor (`25565`) a la dirección local del equipo donde corre Colmena. Dale a ese equipo una dirección fija.
3. Permite ese puerto en el cortafuegos del equipo. En Windows, acepta el aviso para Colmena.
4. Pasa a tus amigos tu IP pública, o un nombre de DNS dinámico si cambia.

Reenvía **solo el puerto de los jugadores**. Nunca el de Colmena (`8420`) ni el puerto interno del juego. Con esta opción tus amigos conocen la IP de tu casa, y un ataque DDoS iría contra tu conexión.

## Opciones gratuitas sin relay

Para jugar con amigos **sin pagar nada**, sin VPS y sin dominio, además de la IP pública con reenvío de puerto (arriba):

- **Playit.gg** (receta abajo): túnel externo y gratuito.
- **Tailscale o ZeroTier**: una red privada gratuita (para grupos pequeños) a la que se une cada amigo instalando el programa; entran con la dirección privada de tu equipo.

Son servicios ajenos a Colmena, con sus propias condiciones y límites.

## Playit y otros túneles

[Playit](https://playit.gg) es un servicio ajeno, con plan gratuito, que hace lo mismo sin VPS ni dominio. Desde *Red y túnel* (o *Ajustes*, en otros juegos) el dueño del servidor puede pulsar **Conectar con Playit**: aprueba el enlace en su cuenta, crea en playit.gg el túnel hacia el puerto que indica Colmena y la dirección aparece sola. También puedes usar su programa por tu cuenta y pegar la dirección. En los dos casos:

> **Se salta el control de la portería.** El programa de Playit corre en tu equipo y es él quien llama a tu servidor, así que Colmena no ve la dirección real de esos jugadores, sino una de tu propio equipo (`127.…`). Aprobar una de
> esas ya no es aprobar a una persona en su casa: **puede entrar otro que llegue por Playit con el mismo nombre**. Y si lo apuntas al puerto interno del juego, ni siquiera pasa por la portería (con la IP real encendida, el juego corta esas conexiones).

Si lo usas, deja `online-mode=true` y la **lista blanca** de Minecraft (modo `whitelist`), que comprueban la cuenta y no la dirección. Con el botón integrado, Colmena descarga y mantiene en marcha el agente oficial, pero la cuenta y el túnel en playit.gg son tuyos y Colmena no responde del servicio. No lo uses a la vez que la portería.

Cloudflare Tunnel y Tailscale Funnel no sirven para esto: están pensados para web, y tus amigos tendrían que instalar algo. Tailscale o WireGuard sí valen para un grupo pequeño que acepte instalarlo.

## Problemas habituales

| Qué pasa | Qué mirar |
|---|---|
| Colmena dice que no puede conectar con el relay | `systemctl status colmena-relay`, el puerto `7443` abierto y que `relay.<dominio>` dé la IP del VPS |
| «La clave del relay no es la del emparejamiento» | Reinstalaste el relay sin su carpeta, o alguien se hace pasar por él. Si fuiste tú, desvincula y empareja otra vez |
| Minecraft dice «Can't resolve hostname» | Falta el comodín en el DNS o aún no se propagó |
| Se corta sin mensaje | El jugador escribió la IP del VPS en vez del nombre: el relay cierra lo que llega sin un nombre suyo |
| «Este servidor no está disponible ahora» | Colmena está apagada o sin conexión, el nombre no es ese, o se llenó el cupo de la cuenta |
| «El servidor está apagado» | El túnel va bien; enciende el servidor |
| «Ese nombre ya lo tiene otra persona» | Elige otro, o borra la cuenta vieja con `accounts remove` si era tuya |
| Un amigo aprobado vuelve a salir como desconocido | Le cambió la IP. Aprueba la solicitud nueva tras confirmar con él que es él |
