# API de Colmena (v0)

Contrato entre el servidor (`internal/api`) y cualquier cliente. Todo cuelga de `/api`. Cuerpos y respuestas en JSON
UTF-8. Una prueba (`TestDocumentacionCubreTodasLasRutas`) falla si una ruta del servidor no aparece aquí.

## Reglas generales

- **Sesión**: cookie `colmena_session` (`HttpOnly`, `SameSite=Strict`, `Path=/`, `Secure` con HTTPS). Entrando por HTTPS
  (el propio de `--https` o la dirección de `--public-url`) se llama `__Host-colmena_session`, y la otra no vale. No hay token que guardar en JavaScript: usa
  `fetch` normal (mismo origen).
- **Origen**: `POST`, `PUT`, `PATCH`, `DELETE` y la apertura del WebSocket exigen el encabezado `Origin` y que coincida con el
  servidor (con HTTPS propio, también el `https://`). El navegador lo envía solo. Con `curl` hay que añadir `-H "Origin: http://127.0.0.1:8420"`.
  Con el proxy de desarrollo de Vite basta `proxy: {'/api': {target: 'http://127.0.0.1:8420', ws: true}}` sin
  `changeOrigin`.
- **Host**: solo se atienden `localhost`, direcciones IP y los nombres permitidos con `--public-url` (evita DNS rebinding).
- **Cuerpos**: `Content-Type: application/json`, máximo 64 KiB (salvo donde se indique), campos desconocidos rechazados.
  Las órdenes `POST` sin datos no necesitan cuerpo; donde se documenta uno, manda al menos `{}`.
- **Fechas**: RFC 3339 en UTC en los recursos; `ts` en milisegundos Unix (entero) en consola y métricas.
- **Dueño**: cada servidor es de la cuenta que lo creó, y solo ella lo ve. Para cualquier otra, **también para la dueña del equipo**, no existe: la misma respuesta `404` que un id inventado. Puede compartirlo (ver *Compartir un servidor*).
- **Nivel en un servidor**: `viewer` (mirar) < `operator` (encender, apagar, consola, jugadores, copias) < `operator con permiso`
  (además instala, sube y cambia archivos) < `dueño` (todo: editar, borrar, programar, restaurar, compartir). Quien cambia
  archivos cambia los programas que ejecuta el servidor y, con eso, puede ejecutar cualquiera en el equipo con el usuario de
  Colmena: compártelo así solo con gente de plena confianza.
- **Cuentas**: todas son iguales. Cada una crea los servidores que quiera, sin topes, y los comparte con quien quiera. No hay
  rol de administración.
- **`dueña del equipo`** (rol `owner`): la primera cuenta. Además de lo suyo, maneja lo que vale para toda la máquina (actualizar,
  red y dirección pública, credencial de Google, carpeta de los servidores y demás ajustes) y puede quitar cuentas. No ve los
  servidores de nadie, ni pone topes, ni cambia contraseñas ni roles ajenos. Las demás cuentas son `member`.
- **`dueño y dueña del equipo`**: el servidor es suyo y además es la dueña del equipo. Hace falta para elegir carpetas del equipo
  o abrirlas.
- **`sesión`**: basta con haber entrado, aunque falte activar la verificación en dos pasos que exige el rol.

### Errores

Cualquier respuesta 4xx/5xx tiene esta forma. `message` está en español y se puede mostrar tal cual; `field` solo
aparece cuando el error es de un campo concreto.

```json
{"error": {"code": "invalid_request", "message": "el puerto debe estar entre 1024 y 65535", "field": "ports.game"}}
```

| HTTP | `code` | Cuándo |
|---|---|---|
| 400 | `invalid_request` | Cuerpo o parámetros no válidos |
| 401 | `unauthorized` | Sin sesión, sesión vencida o credenciales incorrectas |
| 401 | `totp_required` | Al entrar: la contraseña es buena y falta `code` |
| 401 | `totp_invalid` | Al entrar: el código no es válido o ya se usó |
| 403 | `forbidden` | Lo que te dieron en ese servidor, o tu cuenta, no alcanza. `message_code` dice qué: `api.view_only`, `api.no_modify`, `api.no_area`, `api.owner_only`, `api.owner_admin` |
| 403 | `bad_origin` | `Origin` no permitido |
| 403 | `totp_setup_required` | El rol exige verificación en dos pasos y la cuenta no la tiene: solo valen las rutas `sesión` |
| 404 | `not_found` | No existe |
| 409 | `conflict` | Estado incompatible (p. ej. encender algo encendido), puerto ocupado, ya hay usuarios, otra tarea en marcha, el archivo ya existe o está en uso |
| 413 | `too_large` | Cuerpo demasiado grande |
| 415 | `unsupported_media_type` | Falta `Content-Type: application/json` (o `multipart/form-data` al subir) |
| 415 | `not_text` | El archivo no es texto UTF-8; hay que descargarlo |
| 421 | `bad_host` | `Host` no permitido |
| 429 | `too_many_requests` | Demasiados intentos; mira `Retry-After` (segundos) |
| 500 | `internal` | Error del servidor (el detalle queda en su registro) |
| 503 | `unavailable` | No responde un servicio de Internet del que se depende (Mojang, PaperMC…) y no hay nada guardado |
| 507 | `no_space` | No cabe en el disco |

## Áreas por servidor

Al compartir, el nivel dice **cuánto** puede hacer la otra cuenta (mirar, usar, cambiar archivos) y las áreas, **en qué**.
Un permiso efectivo exige las dos cosas: las áreas solo restan. Áreas: `view` (ver el servidor), `power` (encender,
apagar, programaciones), `console` (leer la consola; con `operator`, además, escribir), `files` (archivos, mundos,
contenido, actualizaciones), `backups` (copias; descargarlas pide también `files`) y `players` (jugadores, entrada y
direcciones de fuera). Cualquier área incluye `view`. Su dueño las tiene siempre todas; ser la dueña del equipo no da ninguna.

En la columna *Área* de las rutas: `global` no toca ningún servidor y `filtered` contesta solo lo que la cuenta ve.

- Sin `view`, cualquier ruta de ese servidor contesta el mismo `404` que una de un id que no existe.
- Con `view` y sin el área, `403 forbidden` (`message_code: api.no_area`).
- `Instance.caps` lleva las áreas de quien pregunta, y `Instance.access`, su nivel (`viewer`, `operator`, `editor` u `owner`). Sin `players`, `players` llega vacío.
- Cambios de verdad en `minecraft/updates` (también `revert`), `recipes/{recipe}/apply`, `performance/install` y
  `staging/{copy}/promote` piden además `power`, porque apagan el servidor.
- Lanzar una programación pide el área de cada paso (`command`: `console`; `backup`: `backups`; encender y apagar:
  `power`; `notify`: todas). Una desactivada solo la lanza su dueño. Sin `console` no se ven sus comandos, y
  sin ser su dueño, sus avisos.
- Acciones de Minecraft: las de jugadores y la lista blanca piden `players` (`op` y `deop`, `console`); encender y
  apagar, `power`; ajustes y arreglos, `files`; el resto, `console`. Sin `console`, `actions/run` contesta `output: []`.
- Tareas: cada una pide el área de su clase (copias: `backups`; archivos, contenido, actualizaciones, pruebas,
  modpacks y mudanzas: `files`; perfil: `console`; otra: todas), en la lista, el detalle, al cancelar y por el WebSocket.
- WebSocket: líneas (también las atrasadas) con `console`, solicitudes de entrada con `players`, tareas según su área.
  Escribir pide `operator` y `console`. Se vuelve a mirar en cada mensaje y en cuanto cambia una cuenta; sin `view`
  se cierra con `4404`.
- Sin `players`: sin `GET minecraft/invite` ni direcciones de fuera en `overview`. Sin `files`: sin semilla ni
  comprobaciones de `server.properties`. Sin `backups`: sin `last_backup_at`. Sin `console`: los incidentes llegan sin
  detalle, datos, ejemplos ni arreglos. `performance` enseña `file` y `link` solo con `console` y `files`.
- `POST minecraft/preflight` admite 20 por minuto y usuario.

## Rutas

| Método y ruta | Rol mínimo | Área | Respuesta |
|---|---|---|---|
| `GET /api/health` | público | global | `200` Health |
| `POST /api/setup` | público, solo sin usuarios | global | `201` User + cookie |
| `POST /api/login` | público | global | `200` User + cookie |
| `POST /api/register` | público, desde este equipo o con el alta abierta; solo con la primera cuenta ya creada | global | `201` User + cookie (ver *Crear cuenta*) |
| `POST /api/register/code` | público | global | `202` `{sent}`. Cuerpo `{username, password}` con un correo: le manda el código |
| `POST /api/recover/code` | público | global | `202` `{sent}`, haya cuenta o no. Cuerpo `{username}` (ver *Correo*) |
| `POST /api/recover` | público | global | `204`. Cuerpo `{username, code, password}` |
| `POST /api/register/google` | público | global | `200` GoogleStart + cookie del intento. Cuerpo opcional `{app?, drive?}` |
| `POST /api/register/google/poll` | público | global | `200` GoogleStep |
| `POST /api/register/google/finish` | público | global | `200` GoogleStep con `done` + cookie de sesión |
| `POST /api/logout` | sesión | global | `204` |
| `POST /api/login/google` | público | global | `200` GoogleStart + cookie del intento (ver *Entrar con Google*) |
| `POST /api/login/google/poll` | público | global | `200` GoogleStep; con `done`, también la cookie de sesión |
| `POST /api/login/google/finish` | público | global | `200` GoogleStep. Cuerpo `{password?, code?}` |
| `GET /api/google/go?k=` | público, solo desde este equipo | global | `303` a Google (ver *Entrar con Google*) |
| `GET /api/google/callback` | público, solo desde este equipo | global | `303` a la interfaz, o una página «vuelve a Colmena» |
| `GET /api/me/google` | sesión | global | `200` `{linked, email?, drive?}` |
| `POST /api/me/google` | sesión | global | `200` GoogleStart. Cuerpo `{password, code?, drive?}` |
| `POST /api/me/google/poll` | sesión | global | `200` GoogleStep |
| `POST /api/me/google/confirm` | sesión | global | `200` `{linked, email, drive}` |
| `DELETE /api/me/google` | sesión | global | `204`, también si no estaba vinculada |
| `GET /api/me` | sesión | global | `200` User |
| `POST /api/me/password` | sesión | global | `204` + cookie nueva (cierra las demás sesiones) |
| `POST /api/me/totp` | sesión | global | `200` `{secret, otpauth_url}` |
| `POST /api/me/totp/confirm` | sesión | global | `200` `{recovery_codes}` |
| `POST /api/me/totp/disable` | sesión | global | `204` |
| `POST /api/me/totp/recovery-codes` | sesión | global | `200` `{recovery_codes}` |
| `PATCH /api/me/profile` | sesión | global | `200` User (ver *Perfil*) |
| `GET /api/me/avatar` | sesión | global | `200` PNG, o `404` |
| `PUT /api/me/avatar` | sesión | global | `204`. Cuerpo: la imagen tal cual (PNG, JPG o GIF, 5 MB); 5 por minuto |
| `DELETE /api/me/avatar` | sesión | global | `204` |
| `POST /api/me/shares/reviewed` | sesión | global | `204`. Quita los avisos `review_shares` y `review_accounts` de la cuenta propia |
| `GET /api/me/push` | sesión | global | `200` `{public_key}` (ver *Avisos push*) |
| `PUT /api/me/push` | sesión | global | `204` (activa este navegador) |
| `DELETE /api/me/push` | sesión | global | `204`, también si no estaba. Cuerpo `{endpoint}` |
| `POST /api/me/push/test` | sesión | global | `204` cuando el servicio de avisos lo acepta. Cuerpo `{endpoint}`; 5 por minuto |
| `GET /api/templates` | viewer | global | `200` Template[]. En versiones publicadas no lista `testgame` |
| `GET /api/instances` | viewer | filtered | `200` Instance[] |
| `POST /api/instances` | viewer | global | `201` Instance |
| `GET /api/instances/{id}` | viewer | view | `200` Instance |
| `PATCH /api/instances/{id}` | dueño | view | `200` Instance |
| `DELETE /api/instances/{id}` | dueño | view | `204` |
| `GET /api/instances/{id}/audit?limit=100` | dueño | view | `200` AuditEntry[] de ese servidor, sin las direcciones de las demás personas |
| `GET /api/instances/{id}/shares` | dueño | view | `200` Share[]: con quién se comparte (ver *Compartir un servidor*) |
| `PUT /api/instances/{id}/shares` | dueño | view | `200` Share[]. Comparte con una cuenta o cambia lo que puede hacer |
| `DELETE /api/instances/{id}/shares/me` | viewer | view | `204`. Deja de ver un servidor que te compartieron; `409` en el propio |
| `DELETE /api/instances/{id}/shares/{user}` | dueño | view | `204`. Deja de compartirlo con esa cuenta |
| `POST /api/instances/{id}/start` | operator | power | `202` Instance |
| `POST /api/instances/{id}/stop` | operator | power | `202` Instance |
| `POST /api/instances/{id}/restart` | operator | power | `202` Instance |
| `POST /api/instances/{id}/sleep` | operator | power | `202` Instance. La apaga guardando el mundo y deja su puerto atendido para que se encienda al entrar alguien autorizado; enciende «encender al entrar» si estaba apagado. `409` si la instancia no lo admite |
| `POST /api/instances/{id}/kill` | operator | power | `202` Instance |
| `POST /api/instances/{id}/install` | dueño | files | `202` Instance (reintenta la instalación) |
| `POST /api/instances/{id}/folder/move` | dueño y dueña del equipo | files | `202` Task (ver *Carpetas de los servidores*) |
| `POST /api/instances/{id}/folder/open` | dueño y dueña del equipo | files | `204`. Abre su carpeta en el Explorador; solo desde el mismo equipo (`409`) |
| `GET /api/instances/{id}/metrics?range=24h` | viewer | view | `200` MetricsHistory (`range`: `1h`, `24h` o `7d`) |
| `GET /api/host/firewall` | dueña del equipo | global | `200` `{"supported","allowed","asked","local"}`: si desde la red local se puede entrar a los juegos (solo Windows) |
| `POST /api/host/firewall` | dueña del equipo | global | `202`. Pide permiso de administrador en el equipo de Colmena y crea la regla del Firewall (TCP entrante, subred local, puertos de juego). Solo desde el mismo equipo (`409`) |
| `GET /api/host` | viewer | global | `200` HostUsage: uso del equipo entero, `{"cpu","ram_used_mb","ram_total_mb","disk_used","disk_total"}` (disco en bytes, el de la carpeta de datos; `cpu` -1 o un total 0, no se sabe) |
| `GET /api/instances/{id}/host` | viewer | view | `200` HostUsage con el disco donde vive esta instancia |
| `GET /api/instances/{id}/playit` | dueño | players | `200` Playit: `{"supported","status","error","claim_url","address","local_port"}`; `status`: `off`, `waiting`, `downloading`, `no_tunnel`, `online` o `error` (`rejected`, `expired`, `download`, `start`, `revoked`, `api`). Nunca lleva la clave |
| `POST /api/instances/{id}/playit` | dueño | players | `200` Playit. Empieza el enlace (devuelve `claim_url` para aprobar) o reintenta tras un error; `409` si no hay agente para este sistema |
| `DELETE /api/instances/{id}/playit` | dueño | players | `200` Playit. Para el agente y olvida la clave y la dirección. No borra nada en la cuenta de Playit |
| `GET /api/instances/{id}/console` | viewer | view | WebSocket |
| `GET /api/instances/{id}/files?path=.` | viewer | files | `200` Listing |
| `DELETE /api/instances/{id}/files?path=mods/a.jar` | operator con permiso | files | `200` TrashEntry (va a la papelera) |
| `GET /api/instances/{id}/files/content?path=config/a.txt` | viewer (operator si hay claves) | files | `200` Text |
| `PUT /api/instances/{id}/files/content` | operator con permiso | files | `200` FileEntry |
| `GET /api/instances/{id}/files/download?path=mods` | viewer (operator si hay claves) | files | `200` archivo, o zip si es una carpeta |
| `POST /api/instances/{id}/files/upload?path=mods&overwrite=false` | operator con permiso | files | `201` FileEntry[] |
| `POST /api/instances/{id}/files/mkdir` | operator con permiso | files | `201` FileEntry |
| `POST /api/instances/{id}/files/move` | operator con permiso | files | `200` FileEntry |
| `POST /api/instances/{id}/files/copy` | operator con permiso | files | `202` Task |
| `POST /api/instances/{id}/files/compress` | operator con permiso | files | `202` Task |
| `POST /api/instances/{id}/files/extract` | operator con permiso | files | `202` Task |
| `POST /api/instances/{id}/files/fetch` | operator con permiso | files | `202` Task (descarga desde una URL) |
| `GET /api/instances/{id}/trash` | viewer | files | `200` TrashEntry[] |
| `POST /api/instances/{id}/trash/{item}/restore` | operator con permiso | files | `200` FileEntry |
| `DELETE /api/instances/{id}/trash` | dueño | files | `202` Task (borra la papelera para siempre) |
| `GET /api/instances/{id}/tasks` | viewer | view | `200` Task[] |
| `GET /api/instances/{id}/tasks/{task}` | viewer | view | `200` Task |
| `POST /api/instances/{id}/tasks/{task}/cancel` | operator (dueño si es una restauración o una mudanza) | view | `204` |
| `GET /api/instances/{id}/backups` | viewer | backups | `200` Backup[] |
| `POST /api/instances/{id}/backups` | operator | backups | `202` Task (`ref` = id de la copia) |
| `GET /api/instances/{id}/backups/settings` | dueño | backups | `200` BackupSettings |
| `PUT /api/instances/{id}/backups/settings` | dueño | backups | `200` BackupSettings |
| `GET /api/instances/{id}/backups/{backup}` | viewer | backups | `200` Backup |
| `PATCH /api/instances/{id}/backups/{backup}` | operator (dueño para quitar `pinned`) | backups | `200` Backup |
| `DELETE /api/instances/{id}/backups/{backup}` | dueño | backups | `204` |
| `POST /api/instances/{id}/backups/{backup}/verify` | operator | backups | `202` Task |
| `POST /api/instances/{id}/backups/{backup}/restore` | dueño | backups | `202` Task |
| `GET /api/instances/{id}/backups/{backup}/download` | operator | backups+files | `200` archivo |
| `POST /api/instances/{id}/backups/{backup}/upload` | operator | backups | `202` Task (`backup_upload`): comprueba la copia y la sube cifrada |
| `GET /api/instances/{id}/cloud` | viewer | backups | `200` `{ready, sync, backups: CloudCopy[]}` (ver *Copias en la nube*) |
| `POST /api/instances/{id}/cloud/{copy}/fetch` | dueño | backups | `202` Task (`backup_fetch`): la añade a las copias de aquí |
| `GET /api/instances/{id}/sync` | viewer | view | `200` Sync (ver *Sincronización entre equipos*) |
| `PUT /api/instances/{id}/sync` | dueño | backups | `200` Sync: empieza a sincronizarlo con la nube de su dueño. Sin cuerpo |
| `DELETE /api/instances/{id}/sync` | dueño | backups | `200` Sync: deja de sincronizarlo en este equipo; no borra nada |
| `POST /api/instances/{id}/sync/start` | dueño | power | `202` Task (`backup_sync_start`). Cuerpo `{force}`: `takeover` u `offline` |
| `GET /api/sync` | viewer | global | `200` `{[instancia]: Sync}` de los servidores que ve la cuenta y se sincronizan |
| `GET /api/loans` | viewer | global | `200` `{on, servers: {[instancia]: Loan}}` (ver *Prestar un servidor*) |
| `POST /api/loans/receive?accept=true` | viewer | global | `202` `{instance, task, returned}` (`backup_loan_receive`): lo que mandó un amigo. multipart, un solo campo `file` |
| `GET /api/friends` | viewer | global | `200` `{me: {code, number}, friends: Friend[]}`; `404` `loan.off` si prestar está apagado |
| `POST /api/friends` | viewer | global | `201` Friend. Cuerpo `{name, code}`; repetir un código cambia el nombre |
| `DELETE /api/friends/{friend}` | viewer | global | `204`; `409` si hay un servidor a medias con esa persona |
| `GET /api/instances/{id}/loan` | viewer | view | `200` Loan |
| `POST /api/instances/{id}/loan` | dueño | backups+files | `202` Task (`backup_loan_lend`): deja de encenderse aquí. Cuerpo `{friend}` |
| `GET /api/instances/{id}/loan/file` | dueño | backups+files | `200` archivo cifrado para la otra persona, de uno prestado o devuelto |
| `POST /api/instances/{id}/loan/return` | dueño | backups+files | `202` Task (`backup_loan_return`): quien lo pidió prestado lo devuelve. Sin cuerpo |
| `POST /api/instances/{id}/loan/recover` | dueño | backups+files | `202` Task (`backup_loan_recover`): vuelve a poder encenderse aquí. Sin cuerpo |
| `POST /api/instances/{id}/loan/review` | dueño | files | `200` Loan. Cuerpo `{approve: [{path, sha256}]}`: lo que falte se descarta |
| `GET /api/cloud/device` | viewer | global | `200` `{name, limit_kb}`: cómo se llama este equipo en la nube de la cuenta y su tope de subida (0, automático) |
| `PUT /api/cloud/device` | viewer | global | `200` igual. Cuerpo `{name, limit_kb}` |
| `GET /api/cloud/servers` | viewer | global | `200` CloudServer[]: los servidores sincronizados que hay en la nube de la cuenta |
| `POST /api/cloud/servers/{server}/use` | viewer | global | `202` `{instance, task}` (`backup_sync_use`): lo trae a este equipo. Sin cuerpo |
| `DELETE /api/cloud/servers/{server}` | viewer | global | `204`: manda a la papelera de Drive todo lo de ese servidor |
| `GET /api/cloud` | viewer | global | `200` `{google, dropbox, onedrive, provider?, drive, email, key}` |
| `POST /api/cloud/connect/{provider}` | viewer | global | `200` CloudStart: empieza a conectar `dropbox` u `onedrive`. Pide la prueba de identidad |
| `POST /api/cloud/connect/{provider}/finish` | viewer | global | `200` como `GET /api/cloud`. Cuerpo `{code}`: el que da Dropbox |
| `POST /api/cloud/connect/{provider}/poll` | viewer | global | `200` `{status, interval?}`: `pending` o `done` (OneDrive). Sin cuerpo |
| `POST /api/cloud/key` | viewer | global | `200` `{key}`: crea la clave de recuperación. Pide la prueba de identidad |
| `POST /api/cloud/key/show` | viewer | global | `200` `{key}`. Pide la prueba de identidad |
| `PUT /api/cloud/key` | viewer | global | `200` como `GET /api/cloud`. Cuerpo `{key}` y la prueba de identidad |
| `DELETE /api/cloud/drive` | viewer | global | `200` como `GET /api/cloud`: olvida el permiso de la nube, sea cual sea |
| `GET /api/cloud/backups` | viewer | global | `200` CloudCopy[] de todos los servidores |
| `POST /api/cloud/backups/{server}/{copy}/recover` | viewer | global | `202` `{instance, task}`: crea un servidor nuevo con esa copia. Cuerpo `{name?}` |
| `GET /api/instances/{id}/export` | dueño | backups+files | `200` zip con el servidor entero, apagado (ver *Descargar e importar un servidor*) |
| `POST /api/instances/import?accept=true&name=` | viewer | global | `202` `{instance, task}` (`backup_import`): crea un servidor tuyo con ese zip. multipart, un solo campo `file` |
| `GET /api/instances/{id}/schedules` | viewer | power | `200` Schedule[] |
| `POST /api/instances/{id}/schedules` | dueño | power | `201` Schedule |
| `GET /api/instances/{id}/schedules/{schedule}` | viewer | power | `200` Schedule |
| `PATCH /api/instances/{id}/schedules/{schedule}` | dueño | power | `200` Schedule |
| `DELETE /api/instances/{id}/schedules/{schedule}` | dueño | power | `204` |
| `POST /api/instances/{id}/schedules/{schedule}/run` | operator | power | `202` Run |
| `GET /api/instances/{id}/schedules/{schedule}/runs` | viewer | power | `200` Run[] (las últimas 50) |
| `GET /api/minecraft/software` | viewer | global | `200` Software[] |
| `GET /api/minecraft/versions?software=paper` | viewer | global | `200` Versions |
| `GET /api/minecraft/heads/{name}` | viewer | global | `200` PNG de 64×64 con la cabeza del jugador sacada de su skin; `204` si no hay (ver *Cabezas de jugadores*) |
| `GET /api/instances/{id}/minecraft/overview` | viewer | view | `200` Overview |
| `GET /api/instances/{id}/minecraft/properties` | viewer | files | `200` Properties |
| `PUT /api/instances/{id}/minecraft/properties` | operator | files | `200` Properties |
| `POST /api/instances/{id}/minecraft/preflight` | viewer | view | `200` Check[] (no cambia nada) |
| `GET /api/webhooks` | viewer | global | `200` Webhook[] |
| `POST /api/webhooks` | viewer | global | `201` Webhook |
| `DELETE /api/webhooks/{webhook}` | viewer | global | `204` |
| `GET /api/settings/security` | dueña del equipo | global | `200` Security |
| `PUT /api/settings/security` | dueña del equipo | global | `200` Security (si quita algún rol de la lista o `require_confinement`, o activa `signup_open`, pide la prueba de identidad, ver *User*) |
| `GET /api/settings/folders` | dueña del equipo | global | `200` FolderSettings (ver *Carpetas de los servidores*) |
| `PUT /api/settings/folders` | dueña del equipo | global | `200` FolderSettings. Cuerpo `{"dir": "D:\\Servidores"}`; vacía vuelve a la de siempre |
| `GET /api/folders?path=D:\` | dueña del equipo | global | `200` FolderList: las carpetas de una ruta de este equipo; sin `path`, los discos |
| `GET /api/settings/updates` | dueña del equipo | global | `200` Updates |
| `PUT /api/settings/updates` | dueña del equipo | global | `200` Updates. Cuerpo `{"check": false}`. En el `GET`, `?ask=no` no pregunta a GitHub y `?ask=now` pregunta aunque el aviso esté apagado |
| `POST /api/settings/updates/apply` | dueña del equipo | global | `200` Updates. Pide la prueba de identidad (ver *User*) y no acepta nada más. Misma comprobación que `colmena update`. En Windows responde al terminar, con `installed`, y hay que reiniciar Colmena. En Linux con el ayudante del sistema responde enseguida con `progress`, y Colmena se reinicia sola. `409` si no se puede desde el panel (`api.update_manual`), si ya hay una en marcha (`api.update_busy`) o si el ayudante no respondió (`api.update_no_helper`) |
| `GET /api/settings/loans` | dueña del equipo | global | `200` `{"on": false}`: si las cuentas de esta Colmena pueden prestarse servidores |
| `PUT /api/settings/loans` | dueña del equipo | global | `200` igual. Cuerpo `{on}` |
| `GET /api/settings/heads` | dueña del equipo | global | `200` `{"enabled": true}`: si las cabezas de los jugadores usan su skin |
| `PUT /api/settings/heads` | dueña del equipo | global | `200` igual. Cuerpo `{"enabled": false}`; apagado, ningún nombre sale hacia Mojang |
| `GET /api/settings/cloud/{provider}` | dueña del equipo | global | `200` `{source, client_id}`: la app de `dropbox` u `onedrive` |
| `PUT /api/settings/cloud/{provider}` | dueña del equipo | global | `200` igual. Cuerpo `{client_id}` y la prueba de identidad |
| `DELETE /api/settings/cloud/{provider}` | dueña del equipo | global | `200` igual: vuelve a la incluida. Pide la prueba de identidad en el cuerpo |
| `GET /api/settings/google` | dueña del equipo | global | `200` `{source, client_id, secret_set}` |
| `PUT /api/settings/google` | dueña del equipo | global | `200` igual. Cuerpo `{client_id, client_secret}` y la prueba de identidad |
| `DELETE /api/settings/google` | dueña del equipo | global | `200` igual: vuelve a la credencial incluida. Pide la prueba de identidad en el cuerpo |
| `GET /api/settings/smtp` | dueña del equipo | global | `200` `{configured, host, port, security, username, from, password_set}` |
| `PUT /api/settings/smtp` | dueña del equipo | global | `200` igual. Cuerpo `{host, port, security, username, password, from}` y la prueba de identidad |
| `DELETE /api/settings/smtp` | dueña del equipo | global | `200` igual: quita el envío. Pide la prueba de identidad en el cuerpo |
| `GET /api/settings/discord` | dueña del equipo | global | `200` `{mode, hub, token_set, connected, idle, name, invite_url, problem, problem_code}` (ver *Bot de Discord*). El token nunca se devuelve |
| `PUT /api/settings/discord` | dueña del equipo | global | `200` igual. Cuerpo `{mode, token}` y la prueba de identidad: `{token}` pone el bot propio y lo arranca; `{mode}` cambia entre `off`, `shared` y `own` (con el token ya guardado). `409` si se pide `shared` sin central |
| `DELETE /api/settings/discord` | dueña del equipo | global | `200` igual: borra el token y, si estaba en marcha, para el bot propio. Pide la prueba de identidad en el cuerpo |
| `PUT /api/settings/discord/hub` | dueña del equipo | global | `200` igual. Cuerpo `{address, key, invite_url}` y la prueba de identidad: la central del bot compartido. No lo enciende |
| `DELETE /api/settings/discord/hub` | dueña del equipo | global | `200` igual: quita esa central y vuelve a la incluida al compilar; si no hay, el bot compartido se apaga. Pide la prueba de identidad en el cuerpo |
| `GET /api/me/discord` | sesión | global | `200` `{enabled, mode, bot_name, linked, discord_name, linked_at}` y, con el bot compartido, `hub`, `invite_url` y `problem_code` |
| `POST /api/me/discord/code` | viewer | global | `200` `{code, expires_at}` para `/vincular`; anula el anterior. `409` sin bot configurado; `503` si la central del bot compartido no contesta |
| `DELETE /api/me/discord` | sesión | global | `204`: quita el vínculo y el código pendiente, también si no había |
| `GET /api/users` | dueña del equipo | global | `200` User[] |
| `DELETE /api/users/{id}` | dueña del equipo | global | `204` (pide la prueba de identidad en el cuerpo, ver *User*; sin cuerpo da `415`) |
| `GET /api/users/{id}/avatar` | dueña del equipo | global | `200` PNG, o `404` |
| `GET /api/audit?limit=100` | dueña del equipo | global | `200` AuditEntry[] (más nuevo primero, `limit` 1–500) |

Las acciones `start|stop|restart|kill` responden enseguida (`202`) con el estado de transición; el resultado final llega
por el WebSocket o con un `GET` posterior.

## Recursos

### Health
```json
{"status": "ok", "version": "0.1.0", "setup_required": false, "signup": true, "google": false, "google_picker": false, "email": false}
```
`google` dice si se puede ofrecer Google; sin ello la interfaz no enseña ningún botón. `google_picker`: esta petición viene
de este mismo equipo y se puede elegir la cuenta sin código. `email`: hay envío de correos configurado.
`signup`: quien pregunta puede crear una cuenta desde donde está (ver *Crear cuenta*); si es `false`, la interfaz no lo ofrece.
Si `setup_required` es `true`, la interfaz debe mostrar la creación de la primera cuenta, la dueña del equipo.

### Credenciales
`POST /api/login` recibe `{username, password, code?}`; `POST /api/setup`, `{username, password}`.
```json
{"username": "admin", "password": "...", "code": "123456"}
```
Usuario: 3–32 caracteres `a-z 0-9 . _ -`, o un correo de hasta 254 (se guarda en minúsculas). Contraseña: 10–128 caracteres.
Límite: 5 fallos por usuario y dirección (20 por dirección) cada 15 minutos. Detrás de un proxy todos comparten la
dirección del proxy, salvo que se arranque con `--trust-proxy` y el proxy (en el mismo equipo) añada `X-Forwarded-For`. Si falta
la opción, Colmena lo dice en el `warning` de la dueña del equipo.

**Configuración inicial.** Mientras no hay usuarios, `setup` crea la primera cuenta, la dueña del equipo, con solo usuario y
contraseña (no admite un correo: todavía no hay cómo comprobarlo; con Google sí, ver *Crear cuenta*):
quien llegue primero se queda con el panel. Lo protegen las comprobaciones de `Host` y `Origin` (otra web abierta en tu
navegador no puede hacerlo). Vale una sola vez, también si llegan dos peticiones a la vez. Otra forma: `colmena init` en el
equipo.
Contraseña olvidada: con Colmena cerrada, `colmena init --reset --username <usuario>` (con `--disable-2fa` quita además la verificación en dos pasos).
### Crear cuenta
`POST /api/register` recibe `{username, password, code?}`, con las mismas reglas que las demás cuentas. Si `username` es un
correo hace falta el `code` que manda `register/code` (ver *Correo*). La cuenta nace con rol `member`, con los mismos poderes que cualquiera sobre sus
servidores, y no ve los de nadie. Contra las altas en masa se admiten como mucho 20 cuentas nuevas en 24 horas (`409`,
`message_code: store.too_many_users`); nadie tiene que revisar nada y el cupo se abre solo. Un nombre cogido responde `409` con
`field: username`, sin más datos. Límite: 5 cada 15 minutos por dirección y 30 en total (`429`). Antes de que exista la primera
cuenta responde `409`. Queda en la auditoría como `register`.

**Solo desde este equipo**, salvo que `signup_open` (ver *Security*) lo abra: `register`, `register/code`, `register/google` y
`register/google/finish` responden `403` con `message_code: api.signup_closed` a quien llega de la red, de un túnel o de un proxy. Un proxy de
este mismo equipo tampoco cuenta: si se declaró con `--public-url` o `--trust-proxy`, o se vio pasar uno desde el arranque, no se cree a ninguna
conexión local. La primera cuenta no pasa por aquí.

Con Google (también para la primera cuenta, cuando no hay ninguna): `register/google` abre el intento y `register/google/poll` responde `need` (con `need: ["password"]` y el
correo) cuando se aprueba, o `exists` si esa cuenta de Google ya tiene usuario. `register/google/finish` recibe
`{password}` y crea la cuenta, ya vinculada, con el correo como usuario (o, si ese nombre está cogido, uno parecido). Los
intentos de registrarse no sirven para entrar ni al revés: «Entrar con Google» nunca crea cuentas. Con `{"drive": true}`, si
la nube del equipo está libre, pide además el permiso de Drive y la cuenta nace conectada.

### Correo
Lo configura la dueña del equipo (`/api/settings/smtp`). `security` es `starttls` o `tls`: sin cifrado y certificado válido no
se envía nada. La contraseña se guarda cifrada y no se devuelve; cambiar de servidor o de usuario obliga a escribirla. Sin
envío, `register/code`, `register` con un correo y `recover` dan `409` `mail.off`.

Los códigos son de 6 cifras, valen 10 minutos, una sola vez y admiten 5 fallos. Se guardan solo en memoria. Se mandan como
mucho 3 correos al mismo buzón, 5 por dirección y 30 en total cada 15 minutos, y se prueban 20 códigos por dirección.

Recuperar solo vale para cuentas cuyo correo se comprobó (creadas con código o con Google). `recover/code` responde igual haya
cuenta o no. `recover` cambia la contraseña y cierra las sesiones; no inicia ninguna, así que la verificación en dos pasos se
sigue pidiendo.

### Verificación en dos pasos (TOTP)
Códigos de 6 cifras cada 30 s (RFC 6238, SHA-1), con un paso de margen a cada lado. Cada código vale una vez.

1. Activar: `POST /api/me/totp` `{password}` → `{"secret": "JBSW...", "otpauth_url": "otpauth://totp/Colmena:admin?..."}`. La
   interfaz dibuja el QR con `otpauth_url` **en el navegador**: no lo mandes a ningún servicio.
2. Confirmar: `POST /api/me/totp/confirm` `{code}` → `{"recovery_codes": ["abcde-fgh23", ...]}`. Son 10, de un solo uso, y no
   se vuelven a mostrar. Se cierran las demás sesiones.
3. Entrar: `POST /api/login` sin `code` responde `401 totp_required`; se repite la petición con `code`, que admite también un
   código de recuperación. Límite: 10 códigos fallidos por cuenta cada 15 minutos, desde cualquier dirección.

`disable` y `recovery-codes` reciben `{password, code}`. Dentro de una sesión, una contraseña o un código incorrectos dan
`400 invalid_request` con `field` `password` o `code` (no un `401`). `POST /api/me/password` recibe
`{password, new_password, code?}` y responde con una cookie nueva.
```json
{"error": {"code": "totp_required", "message": "escribe el código de tu aplicación de verificación", "field": "code"}}
```

### Security
```json
{"totp_required_roles": ["owner"], "require_confinement": false, "confinement": {"level": "full"}, "signup_open": false}
```
`confinement` es de solo lectura: hasta dónde se [confina a los juegos](SEGURIDAD.md#juegos-confinados-linux) en este equipo. `level` es
`full`, `partial` (el núcleo no impide vaciar archivos ajenos), `missing` (el núcleo no puede), `off` (`--no-confine`) o `unsupported`
(Windows y macOS); `detail`, si está, el motivo. Con `require_confinement`, un juego que no quede confinado no enciende: activarlo donde
no se puede da `409`. En el `PUT` es opcional; sin él, se queda como está.

Para quitar roles de la lista: `{"totp_required_roles": [], "admin_password": "...", "admin_code": "123456"}`.
Los usuarios de esos roles sin verificación en dos pasos solo pueden usar las rutas `sesión` hasta activarla
(`403 totp_setup_required` en las demás). Quien lo cambia debe tenerla ya activa si incluye su propio rol (`409`).

### Cabezas de jugadores
`{name}` es un nombre de Minecraft Java (`^[A-Za-z0-9_]{3,16}$`; otro da `400`). La cabeza es la cara más la capa del sombrero. Colmena pregunta a Mojang (`api.mojang.com`, `sessionserver.mojang.com` y `textures.minecraft.net`) y guarda la respuesta en la carpeta de datos: una cabeza 24 horas, un «no tiene» 6 horas y un fallo 5 minutos. Como mucho 40 jugadores nuevos por minuto. `204` (sin cuerpo) es que no hay cabeza que enseñar: el jugador no existe o no tiene skin, no hay red, Mojang limita o el ajuste está apagado. Se apaga con `PUT /api/settings/heads`.

### Updates
```json
{"check": true, "others_running": 2, "current": "0.1.0", "latest": "0.2.0", "url": "https://github.com/skulls562/colmena/releases/tag/v0.2.0", "command": "sudo /usr/local/bin/colmena update", "failed": false}
```
`latest` es la versión publicada más nueva que la que corre, o `""` si no hay (siempre en una compilada a mano). `url` y `command` solo
van con ella; sin `command`, este programa no puede actualizarse solo y hay que descargarla. `failed`: no se pudo preguntar. Con
`check` en `false` no se pregunta. `others_running`: cuántos servidores de otras cuentas están encendidos y se apagarían, sin decir de quién (no va si es 0). Si está encendido, la consulta a `api.github.com` sale al hacer este `GET`, como mucho una vez cada
6 horas (15 minutos tras un fallo). `apply`: se puede instalar desde el panel. `restarts`: al hacerlo, Colmena se reinicia sola (Linux).
`progress` (`{"state", "version"}`) es cómo va o cómo acabó lo último que se pidió así, durante un día: `running`, `none` (no había nada nuevo),
`busy` y `failed` (no se cambió nada), `reverted` (la nueva no funcionó y volvió la de antes) o `broken` (a medias: mirar el equipo). Si salió bien, no va:
`current` ya es la nueva. Mientras se reinicia, la API no contesta.

### Avisos push
Web Push: cada usuario decide en cada navegador. Hasta la primera petición no hay ni clave. `public_key` es la clave VAPID de esta
instalación (P-256 sin comprimir, base64url), la que pide `pushManager.subscribe`. Lo que este devuelve se manda con `PUT`:
```json
{"endpoint": "https://web.push.apple.com/...", "keys": {"p256dh": "BCVx...", "auth": "BTBZ..."}, "lang": "es"}
```
- `endpoint` tiene que ser de un servicio conocido (Google, Mozilla, Apple o Microsoft), por HTTPS y en su puerto; si no, `400`.
- Repetir el `PUT` es la forma de mantenerlo al día. El mismo navegador con otra cuenta deja de ser de la anterior. Hasta 10 por cuenta.
- Se borran todos los de la cuenta cuando se cierran sus sesiones (cambio de contraseña, de rol o de verificación en dos pasos), y
  el de un navegador, cuando su servicio responde `404` o `410`. `logout` no lo hace: la interfaz manda antes el `DELETE`.
- Se avisa de una caída (`crash`), una petición de entrada en la portería (`access`) y una copia que falla (`backup`), a quien en ese
  momento puede hacer `GET` de la instancia, de sus solicitudes o de sus copias. Lo repetido se espacia: de uno por minuto a uno por
  hora, sin perder el último.
- Prueba: `404` si ese navegador no está activado en tu cuenta, `409` si su servicio lo rechaza y `503` si no se pudo llegar a él.

El service worker recibe, cifrado, `{kind, lang, instance, name, player, pending}`; los cuatro últimos solo si hacen falta.

### Bot de Discord
El bot solo abre conexiones hacia Discord: no hay que publicar el equipo. `invite_url` aparece cuando Discord ya dijo qué aplicación es;
pide `permissions=0` con los alcances `bot` y `applications.commands`. `problem_code` es `token`, `refused`, `key` (no se puede leer el
token guardado) o `connection`. El código de `/vincular` vale una vez y 10 minutos. Órdenes: `/estado`, `/jugadores`, `/encender`,
`/apagar`, `/vincular` y `/desvincular`; cada una pide lo mismo que su ruta de la API, leído en ese momento. `/panel` es el panel de control: ver pide
`GET /api/instances/{id}`; los jugadores, `…/minecraft/players`; dirección, memoria y TPS, `…/minecraft/overview` (con sus recortes);
encender, apagar y reiniciar, `POST …/start` (las tres piden lo mismo). Fijado en un canal, se pinta con lo que puede ver quien lo fijó y
sin nombres, y cada botón se comprueba con quien lo pulsa. El mensaje se actualiza solo durante los 15 minutos que vale la pulsación.
Los avisos por mensaje directo (listo, apagado, caído, entradas y salidas) se activan en el panel; de lo mismo, uno al minuto y cada vez
más espaciados, y como mucho 20 por persona cada 10 minutos. El vínculo se quita al quitar
la cuenta o cambiar su contraseña.

`mode` es `off`, `own` (bot propio) o `shared` (bot compartido, [BOT-COMPARTIDO.md](BOT-COMPARTIDO.md)); nunca corren dos a la vez. `hub`
es `{address, key, invite_url, custom}`, o `null` si no hay central, y entonces el compartido no se ofrece. `address` es
`wss://equipo/colmena`; `key`, la clave pública de la central; `invite_url`, una invitación `https://discord.gg/…` opcional al Discord donde
está el bot; `custom` dice si la puso la dueña o viene con Colmena. Con el compartido, `idle` es que no hay nadie vinculado ni código
pendiente, y por eso no está conectado. Sus `problem_code` son `hub_offline`, `hub_refused`, `hub_version`, `hub_identity` y `hub_replaced`.
Los vínculos de cada bot van aparte: al cambiar de uno a otro hay que vincularse otra vez, y al volver siguen los de antes. Cambiar la clave
pública de la central borra los del compartido. Con el compartido, `/panel` no lleva la dirección de la red de casa.

### User
```json
{"id": "u7k2m9x4qa", "username": "ana", "role": "member", "created_at": "2026-12-23T20:00:00Z",
 "totp": {"enabled": true, "required": false, "recovery_codes_left": 10},
 "usage": {"servers": 1, "running": 1, "ram_mb": 2048}}
```
- `role`: `owner` (la dueña del equipo, hay una sola) o `member`. Ninguno da acceso a los servidores de las demás cuentas. Los
  mismos valores van en `totp_required_roles`.
- `usage`: cuántos servidores tiene, cuántos encendidos y la RAM que suman sus límites. Nunca sus nombres.

Ninguna cuenta tiene topes. Solo la dueña del equipo elige carpetas del equipo y las variables de plantilla marcadas `trusted`
(Template), que cambian el programa que se ejecuta y con eso alcanzan los archivos de las demás cuentas.

En las respuestas sobre la cuenta propia (`GET /api/me`, `login` y `setup`), la dueña del equipo recibe además `warning` si
Colmena no pudo cerrar la carpeta de datos a las demás cuentas del equipo o si hay un proxy delante y falta `--trust-proxy`: un
texto listo para mostrar. Sin problemas, no está. `email_verified` (solo en la cuenta propia y solo si es `true`): el usuario es un correo comprobado con un código, así que puede
recuperar la contraseña si hay envío de correos. `review_shares` (solo tras actualizar una instalación con varias cuentas)
avisa de que se quedó con los servidores que ya había y conviene mirar con quién se comparten. `review_accounts` (igual, solo para la
dueña del equipo) son los nombres de las cuentas que antes solo miraban o manejaban servidores y ahora pueden crear los suyos.

`DELETE /api/users/{id}` quita la cuenta y también sus servidores (sus carpetas van a la papelera). Si tiene alguno, hay que decir
cuántos con `servers`; si falta o no coincide, `409` con `field: servers`, `message_code: api.user_servers` y el número en
`message_params.count`. La dueña del equipo no se puede quitar (`409`, `message_code: store.machine_owner`).

**Nadie crea una cuenta con una contraseña que sabe, ni cambia la de otra**: cada quien se registra. La propia se cambia en
`/api/me/password`, que pide la actual (`409` si no). Olvidada, se pone otra desde el equipo con `colmena init --reset`.

#### Prueba de identidad de quien actúa
Para que una sesión robada no baste para dejarse una puerta abierta, estas acciones piden la contraseña **actual de quien las
hace** y, si su cuenta tiene verificación en dos pasos, un código válido (de la aplicación o de recuperación):

- `DELETE /api/users/{id}`: siempre (quitar otra cuenta). Cuerpo `{servers?, admin_password, admin_code?}`.
- `PUT /api/instances/{id}/shares`: cuando lo que se da incluye `files` o `modify`. Ahí los campos se llaman `password` y `code`, porque quien actúa es su dueño.
- `PUT /api/settings/security`: cuando la nueva lista deja de exigir la verificación en dos pasos a algún rol que hoy la exige (incluida `[]`), cuando apaga `require_confinement` o cuando activa `signup_open`; los campos `admin_password` y `admin_code?` van junto a `totp_required_roles`. Añadir exigencias no la pide.

La prueba va en el cuerpo JSON, con estos campos aparte de los de la acción. `DELETE /api/users/{id}` sin cuerpo da `415`.

```json
{"admin_password": "mi contraseña actual", "admin_code": "123456"}
```

Errores de la prueba, para que la interfaz los marque junto a su campo (siempre `400 invalid_request`, nunca `401`, porque
la sesión sigue siendo válida; el mensaje está en español y se puede mostrar tal cual):

| `field` | Motivo |
|---|---|
| `admin_password` | falta o no es la contraseña de quien actúa |
| `admin_code` | su cuenta tiene verificación en dos pasos y falta el código, o no es válido o ya se usó |

Con `429 too_many_requests` y `Retry-After` si hay demasiados intentos (comparte el límite con el inicio de sesión). Un
fallo no cambia nada, pero un código de la aplicación aceptado se gasta aunque la acción falle después por otro motivo
(validación, nombre repetido): hay que esperar al siguiente de 30 s o usar un código de recuperación. La interfaz sabe si
pedir `admin_code` por `totp.enabled` de `GET /api/me`. Los intentos fallidos quedan en la auditoría sin la contraseña ni el código.

### Perfil
Cada `User` lleva `profile`: `{"display_name": "Ana", "accent": "agua", "lang": "es", "home": "today", "avatar": 1798000000000}`.
Es solo adorno: la auditoría, la entrada y las confirmaciones usan siempre `username`.

`PATCH /api/me/profile` recibe los que cambien de `{display_name?, accent?, lang?, home?}`; vacío vuelve a lo de siempre.
`display_name`: hasta 40 caracteres, sin controles ni marcas invisibles o de dirección. `accent`: `cesped`, `agua`, `lava` o
`amatista`. `lang`: `es` o `en`. `home` (dónde se abre al entrar): `library`, `today` o `instance:<id>` de un servidor que se
vea; en la cuenta propia llega vacío si dejó de verse. `avatar` es cuándo se subió la foto (`0`, sin foto); se guarda
recortada a 256×256.

### Entrar con Google
Hay dos maneras, y después de aprobar el camino es el mismo (`poll`, `finish`, `confirm`). Sin credencial (`health.google` es
`false`), empezar da `409` `google.off`.

**Elegir la cuenta** (`health.google_picker`). Cuando el navegador está en el mismo equipo (conexión de loopback, `Host` y
`Origin` de este equipo, sin cabeceras de proxy y sin HTTPS), `GoogleStart` es `{url, interval, expires_at}`. La interfaz abre
`url` (`/api/google/go`, un pase de un solo uso), que pone la cookie `colmena_google_cb` y lleva a Google con código de
autorización y PKCE. Google vuelve a `/api/google/callback` en el mismo `Host`; esa vuelta se admite una sola vez, solo con la
cookie y el `state` de ese navegador y en 5 minutos, y no abre sesión: deja la identidad para el siguiente `poll`. La aplicación
de Windows manda `app: true` y abre `url` en el navegador del sistema (Google no admite ventanas incrustadas). Usa un segundo
cliente, de tipo «App de escritorio», incluido al compilar; con una credencial propia en el panel no se usa.

**Con código** (cualquier otro origen). Colmena enseña un código, la persona lo escribe en `google.com/device` y el navegador
pregunta a Colmena hasta que Google responde. `GoogleStart` es `{user_code, verification_url, interval, expires_at}`. `verification_url` es siempre
`https://www.google.com/device` o `https://google.com/device`. El intento va en una cookie `colmena_google`
(`HttpOnly`, `Strict`, `__Host-` con HTTPS); el `device_code` y los tokens de Google no salen nunca del servidor. Se admiten
5 inicios por dirección cada 15 minutos.

`GoogleStep` es `{status, interval?, need?, email?, user?}`. El navegador espera `interval` segundos entre preguntas (puede
crecer). `status`:

| `status` | Significado |
|---|---|
| `pending` | falta aprobar el código |
| `denied`, `expired` | se acabó el intento; `expired` también si es de otro navegador o sesión, o ya se usó |
| `unlinked` | esa cuenta de Google no está vinculada a ninguna (al entrar). Nunca se crean cuentas |
| `need` | faltan los datos de `need` (`password`, `code`): mandarlos a `finish`. No dice de quién son |
| `done` | sesión abierta; `user` es la cuenta propia |
| `confirm` | al vincular: enseñar `email` y confirmar |

Para entrar, un navegador que ya entró con contraseña en esa cuenta (cookie `colmena_known_<id>`, 180 días, deja de valer al
cambiar la contraseña) solo necesita Google, más el código de la verificación en dos pasos si la tiene. Uno nuevo pide además la
contraseña: así, aprobar un código que empezó otra persona no le da la cuenta. Una vez aprobado quedan 5 minutos; 5 fallos matan
el intento, que comparte el límite de intentos del inicio de sesión. `finish` sin intento aprobado da `409` `google.attempt`.

Vincular pide la contraseña (y el código) al empezar; los errores van en `field` `password` o `code`. Una cuenta de Google ya
vinculada a otro usuario da `409` `google.taken`. `drive: true` pide además el permiso de Drive, el de esa cuenta;
`drive` en la respuesta es `off`, `ok` o `broken`. Desvincular borra lo local: el permiso se quita en
<https://myaccount.google.com/permissions>.

`/api/settings/google` es la credencial propia: `source` es `builtin`, `custom` o `none`. El secreto se guarda cifrado y no se
vuelve a enseñar. Cambiarla o quitarla deja los vínculos y pone en `broken` los permisos de Drive guardados.

### Copias en la nube
Cada cuenta tiene su nube y su clave, y usa **una nube a la vez**: Google Drive (`POST /api/me/google` con `drive: true`),
Dropbox u OneDrive (`POST /api/cloud/connect/{provider}`). Con otra ya conectada da `409` `cloud.other_provider`. Los permisos
son los mínimos: `drive.file`, la carpeta de la aplicación de Dropbox y `Files.ReadWrite.AppFolder` en OneDrive: Colmena solo ve
lo que ella misma creó. Van cifradas, archivos y nombres, con [rclone](https://rclone.org)
`crypt`; Colmena baja la versión fijada de rclone de su página oficial y comprueba su huella SHA-256 antes de usarla.

- `provider` es `drive`, `dropbox` u `onedrive`, y falta si no hay ninguna conectada. `google`, `dropbox` y `onedrive` dicen
  cuáles tienen app con la que conectar.
- `drive` (el estado de la conexión, sea cual sea la nube) es `off`, `ok` o `broken`; `key` es `none`, `ready` o `unreadable` (cambió `session.key`: hay que volver a escribirla).
  Sin las dos cosas, subir, listar o traer da `409`.
- La clave de recuperación son 26 letras y números. Este equipo la usa sola; hace falta escribirla para abrir las copias en
  otro. Sin ella **no hay forma** de abrirlas. Para recuperar en otro equipo, además, debe usarse la misma credencial del
  proveedor (la de la versión, o la propia).
- Solo se sube una copia que supera la comprobación. Antes se le quitan los archivos que son claves (`*.key`, `*.pem`, `*.jks`,
  `.env`, `playit.toml`...) y se vacían las contraseñas y claves de los archivos de ajustes; las variables secretas de la
  plantilla no viajan. Restaurar sobre el mismo servidor conserva los archivos omitidos.
- Lo que se baja se comprueba entero (rutas, enlaces, tamaños, huellas) antes de admitirlo.

Las rutas `/api/cloud...` son siempre las de la cuenta que pregunta: no hay forma de ver la clave ni las copias de otra,
tampoco la dueña del equipo. La nube de un servidor (`/api/instances/{id}/cloud` y `.../upload`) es la **de su dueño**, la
use quien la use; quien lo tiene compartido ve y sube según lo que se le dejó, y solo el dueño las trae de vuelta.

- Con copias ya en ese Drive, crear una clave da `409` `cloud.key_elsewhere`: hay que escribir la que las abre.
- Una clave que no abre lo que hay da `409` `cloud.wrong_key` (al escribirla, al listar o al subir) y no se sube nada con ella.
- Al quitar una cuenta se borran de este equipo su permiso de Drive y su clave; los archivos siguen en su Drive.
- La clave única de versiones anteriores pasa sola, al arrancar, a la cuenta que la tenía.

CloudStart es `{url?, user_code?, verification_url?, interval?, expires_at}`. Dropbox da `url`: se abre, se autoriza y se pega el
código en `.../finish` (OAuth con PKCE, sin dirección de vuelta ni secreto). OneDrive da `user_code` y `verification_url`: se
escribe el código allí y se pregunta en `.../poll` cada `interval` segundos (flujo de código de dispositivo, cliente público).
Los tokens se guardan como el de Drive y no salen en ninguna respuesta. Errores: `cloud.app_missing` (falta la app),
`cloud.attempt` (el intento caducó o se anuló), `cloud.paste_code`, `cloud.scope`, `cloud.denied`, `cloud.expired`,
`cloud.link_broken` (hay que volver a conectar) y `cloud.provider_unreachable`. Cómo crear las apps: [NUBES.md](NUBES.md).

**Sincronizar entre equipos solo funciona con Google Drive**: el turno se decide con fechas que pone Google, y Dropbox y
OneDrive solo dan las que envía cada equipo. Con ellos, activar o usar la sincronización da `409` `sync.provider`, el `sync` de
`GET /api/instances/{id}/cloud` es `false` y no se puede conectar uno de ellos (`cloud.sync_on`) mientras haya servidores
sincronizados; se comprueba al empezar y otra vez al guardar la conexión.

CloudCopy es `{id, server, label, created_at, size}`: `id` es el de la copia de la que salió y `server`, el de la instancia.

### Descargar e importar un servidor
Un zip con los archivos del servidor y `colmena-servidor.json` (`{format: "colmena-servidor", schema: 1, name, created_at, server}`),
para llevarlo a otra Colmena.

- Descargar es del dueño y pide el servidor apagado (`409`); queda reservado mientras dura.
- No salen claves: ni las variables secretas, ni los archivos que son claves (como en las copias en la nube), y se vacían las
  contraseñas de los archivos de ajustes de hasta 1 MB. Lo que guarde un complemento en una base de datos o en un archivo de
  otro tipo **sí** va dentro.
- No salen ni entran `libraries`, `versions`, `cache`, `logs`, los `.jar`, scripts y bibliotecas de la raíz, ni lo que cambia qué se
  arranca: Colmena vuelve a descargar el servidor. Tampoco los enlaces ni los nombres que Windows no admite.
- Importar trata el archivo como ajeno. Comprueba todas las rutas antes de crear nada; no crea enlaces ni archivos ejecutables;
  limita el número de archivos (200 000), el tamaño del envío (el de las subidas), lo descomprimido (200 veces lo que ocupa, a partir
  de 1 GB) y lo que cabe en disco. Solo hay una importación a la vez.
- Del archivo **no** se toman las opciones que cambian cómo se ejecuta (opciones de Java), la memoria, los límites, el
  arranque ni el reinicio automáticos, ni las condiciones aceptadas: hay que mandar `accept=true`. En `server.properties` se
  apagan `rcon`, `query`, `jmx` y la gestión remota, se vacían `rcon.password` y `server-ip`, y un `level-name` que salga de la
  carpeta vuelve a `world`.
- Los complementos y mods son programas y los operadores y la lista blanca viajan con el servidor: importar solo archivos de
  gente de confianza.
- Descargar e importar comparten un tope de 6 veces por minuto y cuenta (`429`). Quedan en la auditoría (`server.export`,
  `server.import`, `server.import_end`).

### Sincronización entre equipos
En pruebas y apagada mientras no se active en cada servidor. El mismo servidor en varios equipos de la misma persona (misma
cuenta de Google y misma clave), a través de su nube cifrada. Cada equipo lee y escribe solo archivos nuevos: nada de lo que ya
hay en la nube se cambia.

- **Solo se enciende en uno.** Encender (`start`, `restart`, una tarea programada, el arranque automático o alguien que entra)
  responde como siempre; si el turno no es de este equipo, el servidor sigue `stopped` mientras una tarea `backup_sync_start` lo
  consigue, trae lo último y lo enciende. Si no puede, la tarea falla con uno de estos `error_code`: `sync.elsewhere` (funciona en
  otro equipo), `sync.stale` (otro lo tenía y lleva más de 5 minutos sin dar señales: vale `force: "takeover"`), `sync.checking`
  (todavía no se sabe), `sync.offline` (no se puede mirar: vale `force: "offline"`), `sync.not_visible`, `sync.behind`,
  `sync.bad_point`, `sync.copy_failed` o `sync.names`. `takeover` no quita nunca el turno a un equipo que da señales.
- **Nunca se pisa nada.** Si aquí hay algo que no está en lo que llega, antes se guarda en un servidor nuevo, apagado y sin
  sincronizar, que aparece en `copies`. Lo que había queda además como copia `pre_sync` (las 2 últimas).
- Se sube con el juego apagado, y encendido solo si confirma que pausó el guardado (`only_stopped` si no sabe). Viajan los
  archivos, el nombre, las etiquetas y las variables, **incluidas las secretas**; no la memoria, los puertos, la carpeta, el
  arranque automático, las tareas ni con quién se comparte. De los ajustes gana lo último que se guardó.

Sync es `{on, where, device?, finishing?, phase?, done, total, saved_at, cloud_at?, pending, offline_since?, checked_at, loose?,
saving_copy?, only_stopped?, problem?, copies?}`:
- `where`: `none` (nadie lo tiene), `here`, `elsewhere`, `stale` (sin señales) o `unknown`. `device`, `copies` y `problem` solo llegan a su dueño.
- `finishing`: el otro equipo ya lo apagó y está subiendo lo último. `pending`: aquí puede haber cambios sin subir.
- `phase`: `claiming`, `reading`, `uploading`, `downloading` o `copying`, con `done` y `total` en bytes.
- `loose`: se encendió sin conexión y sin comprobar. `saving_copy`: falta guardar aparte lo de aquí; hasta entonces no se enciende.
- `problem` es `{message, code?, params?}`; `cloud.full` pausa la sincronización, no el juego. `copies` es `{instance, name, at}[]`.
Pedirlo hace que se mire la nube en segundo plano si hace más de 30 segundos de la última vez; `checked_at` dice cuándo fue.

CloudServer es `{server, name, instance?, where, device?, saved_at, size}`. Borrarlo da `409` si está encendido en algún equipo o
si este todavía lo sincroniza.

### Prestar un servidor
En pruebas y apagado hasta que la dueña del equipo lo encienda. Un servidor pasa entero a otra persona en un archivo
`.colmena-prestamo` y vuelve igual. Cada cuenta tiene un código de amigo; antes de mandar o recibir hay que apuntar el del otro y
comparar de viva voz los números (`number`), que son los mismos en los dos lados.

- **Cifrado y firmado.** Solo lo abre la persona elegida (HPKE: X25519, HKDF-SHA256, ChaCha20-Poly1305) y va firmado por quien lo
  manda (Ed25519) con la huella de cada archivo. Lo que no firma un amigo (`loan.unknown_author`), iba para otra persona, está
  cortado (`loan.cannot_open`) o no cuadra (`loan.does_not_match`) se rechaza sin crear nada.
- **Un solo sitio a la vez.** Prestado o devuelto no se enciende: `loan.lent`, `loan.sent`. No se puede prestar lo sincronizado
  (`loan.synced`) ni sincronizar lo prestado (`loan.no_sync`).
- **Cuarentena, en los dos sentidos.** Lo que no son datos conocidos espera fuera de la carpeta y el servidor no se enciende
  (`loan.review_first`) hasta decidir. `kind`: `program`, `script`, `control` (operadores, lista blanca, permisos y ajustes que pueden
  arrancar programas), `secret` (ajustes que salieron sin sus claves) o `unknown`. `change`: `new`, `changed` o `removed`; rechazar
  deja lo que hubiera aquí. Las opciones de Java, la memoria, los puertos y las condiciones aceptadas no se toman nunca de fuera.
- **No se toma** `usercache.json` (qué cuenta es cada nombre): se queda el de aquí o lo rehace el juego.
- **No viajan** las variables secretas, los archivos que son claves ni el programa del servidor, y se vacían las contraseñas
  reconocidas, como en *Descargar e importar un servidor*. Al volver, los ajustes que no cambiaron conservan aquí sus claves.
- **Nunca se pisa nada.** Una devolución solo se coloca en su sitio (`returned: true`) si el préstamo sigue abierto con esa persona y
  la carpeta de aquí está exactamente como se prestó y vuelve con el mismo software; antes se guarda una copia. En cualquier otro caso
  entra como un servidor nuevo, «… (devuelto)». De los ajustes del que vuelve solo se toman la versión instalada y, en
  `server.properties`, los del juego.
- Comparte tope con descargar e importar. Con el ajuste apagado sigue pudiéndose recuperar, revisar y recibir una devolución.

Loan es `{role, state, friend?, at?, cleared?, left_out?, review, author?, blocked}`. `role`: `lent`, `borrowed` o vacío. `state`:
`out`, `here`, `sent`, `arriving` o `placing` (algo se cortó; `recover` lo termina o lo deshace). `review` es
`{path, kind, change, size, sha256}[]`. `cleared` cuenta los archivos que salieron con claves vaciadas y `left_out` nombra los que no
salieron. A quien no es el dueño solo le llegan `role`, `state` y `blocked`. Friend es `{id, name, number, added_at}`.

### Template
```json
{
  "id": "testgame", "version": "1.0.0", "name": "Servidor de prueba", "description": "...",
  "cover": "testgame", "category": "demo", "supported": true,
  "variables": [
    {"key": "max_players", "label": "Jugadores máximos", "description": "", "type": "int",
     "default": 8, "required": true, "min": 1, "max": 100}
  ],
  "ports": [{"key": "game", "label": "Puerto del juego", "protocol": "udp", "default": 27500}],
  "limits": {"ram_mb": 256, "cpu_percent": 0},
  "restart": {"enabled": false, "max_attempts": 3, "delay_s": 5},
  "commands": [
    {"key": "say", "label": "Hablar en el chat", "description": "",
     "params": [{"key": "text", "label": "Mensaje", "description": "", "type": "string", "default": null, "required": true, "max": 200}]}
  ],
  "events": ["ready", "stopped", "crashed", "console", "player_join", "player_leave"],
  "saves_before_backup": true
}
```
- `commands` y `events`: lo único que pueden usar las tareas programadas con esta plantilla. `params` tiene la forma de
  `variables`.
- `saves_before_backup`: si sabe pedir al juego que guarde antes de una copia con la instancia encendida.
- `supported`: si la plantilla sabe arrancar en el sistema operativo de este servidor.
- `variables[].type`: `string` | `int` | `bool` | `enum` | `secret`. Según el tipo pueden venir `min`, `max`
  (número para `int`; longitud para `string` y `secret`), `pattern` (expresión regular) y `options` (`string[]`, en `enum`).
- `variables[].accept`: `true` en un `bool` que son unas condiciones. Solo vale `true`: sin él, `400` con
  `field: "variables.<clave>"`. Enséñalas y manda `true` solo si la persona las marcó. Queda en la auditoría como `instance.accept`.
- `protocol`: `tcp` | `udp` | `both`.

### Instance
```json
{
  "id": "k3f9x2m7qa", "name": "Mundo de prueba",
  "template": {"id": "testgame", "name": "Servidor de prueba", "version": "1.0.0"},
  "cover": "testgame", "category": "demo",
  "state": "running",
  "install": {"status": "ready", "step": "", "error": ""},
  "ports": [{"key": "game", "label": "Puerto del juego", "protocol": "udp", "port": 27500}],
  "limits": {"ram_mb": 256, "cpu_percent": 0},
  "restart": {"enabled": false, "max_attempts": 3, "delay_s": 5},
  "autostart": false,
  "tags": ["pruebas"],
  "timezone": "America/Bogota",
  "zone": "America/Bogota",
  "variables": {"max_players": 8},
  "secrets_set": [],
  "dir": "C:\\...\\instances\\k3f9x2m7qa",
  "started_at": "2026-12-23T20:00:00Z", "exit_code": null, "last_error": "",
  "metrics": {"cpu": 1.2, "ram_mb": 34, "ram_max_mb": 256, "players": 2, "players_max": 8},
  "players": ["Ana", "Leo"],
  "warnings": [], "caps": ["view", "power", "console", "files", "backups", "players"], "access": "owner",
  "created_at": "2026-12-23T19:00:00Z", "updated_at": "2026-12-23T19:00:00Z"
}
```
- `state`: `stopped` | `starting` | `running` | `stopping` | `crashed`. `running` = la consola ya mostró la línea de «listo».
- `install.status`: `pending` | `installing` | `ready` | `failed`. Solo se puede encender con `ready`.
- `cover`: clave para que la interfaz genere la portada. Nunca es una imagen ni una URL.
- `limits`: `0` = sin límite. `ram_mb` mínimo 64. `cpu_percent` es el porcentaje **del equipo entero** (1–100), igual que
  `metrics.cpu`.
- `metrics` es `null` si está apagada. `ram_max_mb` es el límite, o la RAM del equipo si no hay límite.
  `players_max` es `0` si no se conoce.
- `timezone`: zona de las tareas programadas (nombre IANA); `""` usa la del sistema. Se puede dar al crear y al editar.
- `zone`: zona con la que de verdad corren: `timezone` o, si está vacía, la del equipo de Colmena. Es la que hay que usar para enseñar horas. Si el
  sistema no dice su nombre, se nombra por su diferencia con UTC (`Etc/GMT+5`, `+05:30`).
- `started_at` y `exit_code` pueden ser `null`. `warnings` explica degradaciones (p. ej. sin permisos para cgroups).
- `access` es el nivel de quien pregunta (`viewer`, `operator`, `editor` u `owner`); si no es suyo, `shared_by` dice de quién es.
- `dir` solo se envía a su dueño, si además administra el equipo. Los valores de variables `secret` nunca se devuelven: su clave sale en `secrets_set`.

Crear (`POST /api/instances`): solo `name` y `template` son obligatorios. Es de quien lo crea. Un puerto ocupado por un servidor ajeno se rechaza sin decir cuál. Un puerto omitido usa el de la plantilla o el
siguiente libre. La instalación empieza sola.
```json
{"name": "Mundo", "template": "testgame", "variables": {"max_players": 8}, "ports": {"game": 27500},
 "limits": {"ram_mb": 256, "cpu_percent": 50}, "restart": {"enabled": true, "max_attempts": 3, "delay_s": 5},
 "autostart": false, "tags": ["pruebas"]}
```

Editar (`PATCH`): mismos campos salvo `template`, todos opcionales. `variables` y `ports` se mezclan con lo que hay;
`limits`, `restart` y `tags` se reemplazan enteros. Cambiar `variables`, `ports` o `limits` exige que esté apagada (`409`).

Borrar (`DELETE`): exige que esté apagada y sin tareas en marcha (`409`). Los archivos **no** se destruyen: la carpeta pasa
a `trash/` dentro de los datos de Colmena o, si está fuera, a `.colmena-papelera/` junto a ella. Los archivos de sus copias se quedan en el disco, aunque dejan de aparecer.

### Compartir un servidor
```json
{"user_id": "u7k2m9x4qa", "username": "beto", "areas": ["view", "power", "console"], "level": "operator", "modify": false}
```
`PUT …/shares` recibe `{username, areas, level, modify?, password?, code?}` y reemplaza lo que esa cuenta tuviera. Solo lo hace su dueño;
quien lo recibe no lo comparte con nadie. `level` es `viewer` u `operator`; `modify` (instalar y cambiar archivos) pide `operator` y el
área `files`. Si se da `files` o `modify`, hace falta la contraseña propia (y el código, con verificación en dos pasos).
- El nombre va exacto. Uno que no existe, el propio o una cuenta que se está quitando contestan el mismo `404` (`message_code: api.share_who`), con 10
  por minuto (`429`).
- Vale desde la siguiente petición, y quitarlo cierra al instante su consola en vivo (`4404`).
- La copia de un servidor se comparte con las mismas cuentas que el original.

### Carpetas de los servidores
Solo en Windows; en otros sistemas `supported` es `false`, los servidores van en la carpeta de datos y estas rutas dan `409`.
```json
{"supported": true, "can_open": true, "dir": "D:\\Servidores", "custom": true}
{"path": "D:\\", "parent": "", "folders": [{"name": "Servidores", "path": "D:\\Servidores"}]}
```
- `dir` en `PUT /api/settings/folders` es la carpeta donde nacen los servidores nuevos, cada uno en `<id>`. Los que ya
  existen no se mueven.
- `dir` al crear (`POST /api/instances` y `…/modpacks/install`) es la carpeta de ese servidor, que debe estar vacía o no existir.
  No se cambia con `PATCH`: para eso está la mudanza.
- `POST …/folder/move` con `{"dir": "E:\\Mundo"}`, o vacía para llevarlo a la de los servidores. Exige que esté apagada. Copia,
  comprueba el contenido (SHA-256) y solo entonces borra la original; si falla o se cancela, el servidor sigue donde estaba.
- Se rechazan (`400`, `field: "dir"`) raíces de disco, carpetas de Windows, de programas, de Colmena, de copias, de otros
  servidores, personales enteras, sincronizadas con OneDrive, de red o de discos extraíbles, y las que no están vacías.
- `can_open` indica que quien pregunta está en el mismo equipo y Colmena no corre como servicio.

### Minecraft
Las instancias se crean con `POST /api/instances` y la plantilla `minecraft-java`. Las rutas `…/minecraft/…` dan `404` en las de
otra plantilla.
```json
{"name": "Supervivencia", "template": "minecraft-java", "ports": {"game": 25565},
 "variables": {"software": "paper", "mc_version": "1.21.11", "eula_accepted": true, "motd": "Hola", "max_players": 20,
  "difficulty": "normal", "gamemode": "survival", "online_mode": true, "ram_mb": 4096, "jvm_profile": "recommended"}}
```
- **`eula_accepted` es obligatoria y solo vale `true`** (`400` si falta): el EULA de Mojang lo acepta la persona, nunca la interfaz por ella.
- `mc_version`: una de `versions` con `stable: true`, o `latest`. Una versión que no existe falla al instalar (`install.error`).
- `ram_mb` es la memoria del juego (`-Xmx`). Java ocupa más: un cuarto más, o 512 MB si es mayor. Lo normal es dejar
  `limits.ram_mb` en `0`; si se pone, el juego recibe lo que quepa dentro (con límite 4096, 3276).
- `jvm_profile`: `recommended` o `advanced`; con este, `jvm_args` lleva las opciones, de una lista cerrada.
- `install.step` va diciendo «Buscando Paper», «Descargando Java 21», «Instalando Java 21», «Descargando servidor», «Instalando Fabric»…
- Cambiar `software` o `mc_version` no toca lo instalado hasta repetir la instalación (`POST …/install`). Bajar de versión con
  un mundo ya creado se rechaza, porque lo estropearía.

**Software** (`kind`: `vanilla` | `plugins` | `mods`; `loader` solo en los de mods; `recommended_ram_mb` depende de este equipo):
```json
[{"id": "paper", "kind": "plugins", "name": "Paper", "description": "...", "experimental": false, "recommended_ram_mb": 3072}]
```

**Versions**, de la más nueva a la más vieja y sin versiones de prueba:
```json
{"versions": [{"id": "26.3", "stable": true, "java_major": 25, "released_at": "2026-09-15T12:00:00Z"}],
 "cached_at": "2026-12-24T05:00:00Z", "offline": false}
```
`stable: false` es una versión que ese software todavía no tiene estable: enséñala apagada, porque instalarla falla.
`released_at` es cuándo la publicó Mojang, o `null` si no se sabe. Con `offline: true` no hubo conexión y la lista es la de `cached_at`.

**Overview** (barato: se puede pedir cada pocos segundos):
```json
{"world": {"name": "world", "size_bytes": 1048576, "seed": "-5374617749295463763", "difficulty": "normal", "gamemode": "survival"},
 "address": {"java": "192.168.1.20:25565"},
 "health": {"ram_mb": 1427, "ram_max_mb": 5120},
 "last_backup_at": null,
 "preflight": [{"id": "port", "state": "bad", "title": "El puerto 25565 está ocupado", "detail": "...", "fix": "..."}],
 "software": {"id": "paper", "mc_version": "26.3", "build": "278"}}
```
- `address.java` es la dirección **en la red local** de este equipo. No dice si se llega desde fuera: eso vendrá con el túnel.
- `seed` es texto porque no cabe en un número de JavaScript; falta mientras no hay mundo. `size_bytes` y `seed` se recalculan cada minuto.
- `health.ram_max_mb` es el límite de la instancia o, si no tiene, lo que se espera que ocupe Java en total. `tps` y `mspt`
  salen cuando se saben (ver «TPS y MSPT»).
- `software` es lo instalado; hasta entonces, lo elegido con `build` vacío.

**Check** (`state`: `ok` | `warn` | `bad`; `fix` falta si no hay nada que hacer). `id`: `eula`, `version`, `java`, `port`, `ram`, `disk`, y
solo si procede `online_mode`, `whitelist`, `gate` y `proxy_protocol` (Paper exige una cabecera PROXY que nadie le va a mandar; hay más en «Comprobación previa ampliada»). `POST …/preflight` devuelve lo mismo preguntando además a Internet si la versión
sigue disponible y si se puede descargar Java. Ningún aviso impide encender.

**Properties** (`server.properties`):
```json
{"properties": {"motd": "Hola", "max-players": "20"},
 "settings": [{"key": "max-players", "label": "Jugadores máximos", "description": "...", "group": "simple", "type": "int",
   "default": "20", "min": 1, "max": 100000}],
 "restart_required": ["max-players"]}
```
- Los valores son siempre texto, como en el archivo. `group`: `simple` (12) o `advanced`. `type`: `string` | `int` | `bool` | `enum`.
- `settings` son los de la versión instalada, más los que haya en el archivo y Colmena no conozca. `locked` explica por qué uno no se
  cambia aquí (`server-port`, que sale de `ports.game`). Cambiar uno que esa versión no tiene da `400`: `pvp`, por ejemplo, es una regla
  del mundo desde 1.21.9. Usa `settings` para saber cuáles hay. `multiline` admite un salto de línea.
- Las claves (`secret: true`, como `rcon.password`) no salen en `properties`; `set` dice si tienen valor. Se pueden cambiar.
- `PUT` recibe `{"properties": {...}}`, con solo los cambios o con todo: lo que sigue igual no se toca. Si algo no vale no se guarda nada y
  `field` es `properties.<clave>`. `restart_required` son las claves cambiadas con el servidor encendido, que se aplican al reiniciar.
- Las variables `motd`, `max_players`, `difficulty`, `gamemode` y `online_mode` de la instancia se escriben en el archivo al crearla y
  cuando se cambian (`PATCH`). Después manda el archivo: un `PUT` aquí no cambia `variables`.

### Archivos
Las rutas son relativas a la carpeta de la instancia, con `/`. Se rechazan (`400`, `field: "path"`) las absolutas, `..`, las
de red, los nombres reservados de Windows (`NUL`, `COM1`…) y la carpeta interna `.colmena`. Nunca se sigue un enlace que
salga de la instancia.
```json
{"error": {"code": "invalid_request", "message": "la ruta se sale de la carpeta de la instancia", "field": "path"}}
```

**FileEntry** y **Listing** (`type`: `file` | `dir` | `link` | `other`; hasta 5000 elementos, `truncated` si había más):
```json
{"path": "mods", "truncated": false,
 "entries": [{"name": "a.jar", "path": "mods/a.jar", "type": "file", "size": 1234, "modified_at": "2026-12-23T20:00:00Z"}]}
```

**Text** (hasta 2 MiB, si no `413`; si no es texto, `415 not_text`):
```json
{"path": "config/a.txt", "content": "...", "sha256": "9f86d0...", "size": 4, "modified_at": "2026-12-23T20:00:00Z", "redacted": false}
```
- Si la instancia tiene algún secreto o es de Minecraft (los plugins guardan claves en sus propios archivos), un `viewer` no puede
  leer ni descargar archivos (`403 forbidden`); solo un `operator`. Si falta su plantilla, tampoco. En una instancia sin claves posibles,
  a un `viewer` se le tapan los valores secretos con `***`; entonces `redacted` es `true` y `sha256` va vacío.
- Guardar: `PUT .../files/content` `{path, content, sha256?}`. Con el `sha256` que se leyó, falla con `409` si alguien lo
  cambió mientras tanto.

| Orden | Cuerpo | Notas |
|---|---|---|
| `upload` | `multipart/form-data`, uno o más campos `file` | Máximo 8 GB por envío y 1000 archivos; sin `overwrite=true` un nombre repetido da `409` con `field: "overwrite"` |
| `mkdir` | `{path}` | Crea también las de encima |
| `move` | `{from, to, overwrite?}` | También renombra; solo reemplaza archivos, nunca carpetas |
| `copy` | `{from, to}` | El destino no puede existir |
| `compress` | `{paths: [], to}` | El formato lo da `to`: `.zip`, `.tar.gz` o `.tar.zst` |
| `extract` | `{path, to?, overwrite?}` | Si algo falla o choca, no se escribe nada. Los enlaces se omiten |
| `fetch` | `{url, to, sha256?, overwrite?, allow_private?}` | `http` o `https`. Este equipo y la red local están bloqueados; `allow_private` solo lo puede usar un dueño que además administre el equipo |

**TrashEntry**: `{"id": "k3f9x2m7qa", "path": "mods/a.jar", "type": "file", "size": 1234, "deleted_at": "...", "deleted_by": "admin"}`.
Restaurar da `409` si ya hay algo en su sitio.

### Task
Trabajos largos. Cada instancia hace uno a la vez (`409` si hay otro). Su avance llega por el WebSocket y con `GET`.
```json
{"id": "t8d2k5w9xz", "kind": "backup", "status": "running", "step": "Copiando", "done": 1048576, "total": 8388608,
 "message": "", "error": "", "ref": "b4n7p2q8rs", "user": "admin", "created_at": "2026-12-23T20:00:00Z", "finished_at": null}
```
- `status`: `queued` | `running` | `done` | `failed` | `canceled`. `done`/`total` son bytes de la etapa `step`; `total` es `0`
  si no se conoce. `message` puede traer un aviso aunque termine bien.
- `kind`: `file.copy`, `file.compress`, `file.extract`, `file.fetch`, `file.empty_trash`, `backup`, `backup_verify`,
  `backup_restore`, `instance.move`. `ref` es el id de la copia en las tres de copias.
- Se recuerdan las 20 últimas, en memoria.

### Backup
```json
{"id": "b4n7p2q8rs", "name": "Antes del parche", "status": "ready", "reason": "manual", "format": "tar.zst", "hot": true,
 "pinned": false, "size": 734003, "content_size": 8388608, "files": 120, "sha256": "ab12...", "warnings": [], "error": "",
 "user": "admin", "created_at": "2026-12-23T20:00:00Z", "finished_at": "2026-12-23T20:00:09Z",
 "verified": {"at": "2026-12-23T21:00:00Z", "ok": true, "error": ""}}
```
- `status`: `running` | `ready` | `failed`. `reason`: `manual` | `scheduled` | `pre_restore` | `cloud` (traída de la nube). `verified` es `null` si nunca se comprobó.
- Crear: `{name?, pinned?}`. Editar: `{name?, pinned?}`. Una copia fijada (`pinned`) no la borra la retención.
- Con la instancia encendida (`hot`) se pide antes al juego que guarde, si la plantilla sabe hacerlo. Lo que no se pudo
  copiar (archivos bloqueados, enlaces) queda en `warnings`: enséñalos siempre.
- Restaurar: `{start_after?}`. En orden: comprueba la copia entera, la extrae aparte, apaga la instancia, hace otra copia
  de lo que hay (`pre_restore`) y cambia los archivos. Si algo falla antes del cambio, no se toca nada. Lo que la copia
  excluye se conserva (si choca con algo de la copia, va a la papelera). Mientras dura, la instancia no se puede encender ni sus archivos cambiar (`409`).
  Si un corte o un archivo bloqueado la deja a medias, la instancia queda bloqueada (`409`) hasta reiniciar Colmena, que la termina.
```json
{"error": {"code": "conflict", "message": "se está restaurando una copia de seguridad"}}
```

### BackupSettings
```json
{"dir": "", "keep": 10, "exclude": ["mapas/**", "*.log"], "min_free_mb": 1024}
```
- `dir`: carpeta de este equipo, que debe existir; `""` usa la de Colmena. No admite rutas de red. Las copias anteriores se
  quedan donde estaban.
- `keep`: copias sin fijar que se conservan **de cada `reason`** (`0`, todas). `min_free_mb`: espacio que debe quedar libre; si no, `no_space`.
- `exclude`: patrones que se suman a los de la plantilla. Sin `/` se compara el nombre; con `/`, la ruta entera, y `**`
  vale por varias carpetas.
- En `PUT`, lo que se omite se queda como está.

### Schedule
```json
{"id": "s6j3h8f2ka", "name": "Reinicio nocturno", "enabled": true,
 "trigger": {"type": "cron", "cron": "0 4 * * *"},
 "steps": [
   {"action": "command", "command": "say", "args": {"text": "Reinicio en 1 minuto"}},
   {"action": "wait", "seconds": 60},
   {"action": "backup"},
   {"action": "restart"},
   {"action": "notify", "webhook": "w5m1c7v3bn", "message": "{instance} reiniciado"}
 ],
 "retry": {"max_attempts": 2, "delay_s": 30}, "missed": "skip",
 "next_run_at": "2026-12-24T09:00:00Z", "running": false, "created_at": "...", "updated_at": "..."}
```
Crear: `name`, `trigger` y `steps` son obligatorios. Editar: todos opcionales; cada uno se reemplaza entero. Máximo 50 por
instancia y 20 pasos.

| `trigger.type` | Campos |
|---|---|
| `interval` | `every_s` (60 a 2592000) |
| `cron` | `cron`: 5 campos (minuto hora día mes día-de-la-semana), en la zona horaria de la instancia |
| `event` | `event` (uno de los de la plantilla), `cooldown_s` (5 a 86400, 30 por defecto) y, con `console`, `pattern` (expresión regular RE2) |

- `console` no mira el chat: un jugador no puede disparar tareas escribiendo. Los reinicios no cuentan como `stopped`.
- Los pasos van en orden y cada uno espera a que el anterior termine de verdad. Si uno falla se repite según `retry`; si sigue
  fallando, la ejecución se detiene ahí.
- `action`: `start` | `stop` | `restart` | `smart_restart` (con aviso; ver «Reinicio con aviso») | `backup` | `wait` (`seconds`, 1 a 3600) | `command` | `notify`. Encender algo encendido o
  apagar algo apagado cuenta como hecho.
- `command` es la **clave** de un comando de la plantilla, con `args` validados. No hay comandos libres (`400`,
  `field: "steps.command"`).
- En `args`, a lo que viene del juego se le quitan los caracteres que algunas consolas usan para encadenar comandos.
- Huecos: `{instance}`, `{schedule}`, `{player}` y `{line}` en `message`; los mismos en los textos de `args`, aunque `{player}` solo
  con sucesos de jugador.
- `missed`: qué hacer si Colmena estaba apagada a la hora: `skip` (se anota y ya) o `run_once` (se ejecuta una vez al volver).
- Una tarea nunca se solapa consigo misma. Desactivarla o borrarla cancela la ejecución en marcha. `run` funciona también si
  está desactivada.
```json
{"error": {"code": "invalid_request", "message": "la plantilla no permite ese comando en tareas programadas", "field": "steps.command"}}
```

### Run
```json
{"id": 12, "cause": "cron", "status": "failed", "step": 2, "attempts": 3, "error": "no hay espacio...", "user": "",
 "started_at": "2026-12-24T09:00:00Z", "finished_at": "2026-12-24T09:02:10Z"}
```
`cause`: `interval` | `cron` | `manual` | `missed` o el nombre del suceso. `status`: `running` | `ok` | `failed` | `canceled` | `skipped`.
`step` empieza en `0`.

### Webhook
Cada cuenta tiene los suyos: ni los ve ni los usa nadie más.
```json
{"id": "w5m1c7v3bn", "name": "Discord", "host": "discord.com", "allow_private": false, "created_at": "2026-12-23T20:00:00Z"}
```
Crear: `{name, url, allow_private?}`, solo `https`. La dirección suele llevar una clave, así que no se vuelve a mostrar: para
cambiarla se crea otro. Borrar uno que usa alguna tarea da `409`. El envío es un `POST` con JSON que entienden Discord
(`content`) y Slack (`text`); incluye además `instance`, `schedule` y `event`.

### MetricsHistory
```json
{"range": "24h", "step_s": 60, "points": [{"ts": 1798056000000, "cpu": 1.2, "ram_mb": 34, "players": 2}]}
```
`1h` y `24h` devuelven un punto por minuto; `7d`, medias de 10 minutos (`step_s: 600`). Los tramos apagados no tienen puntos.
Se guardan 7 días.

### AuditEntry
`GET /api/audit` lleva solo lo del equipo: entradas, cuentas y ajustes. Lo que pasa en un servidor lo ve su dueño en
`GET /api/instances/{id}/audit`, con `ip` vacía en lo que hizo otra cuenta.
```json
{"id": 41, "ts": 1798056000000, "user": "admin", "ip": "127.0.0.1", "action": "instance.command",
 "target": "k3f9x2m7qa", "detail": "say hola", "ok": true}
```
Nunca contiene contraseñas, tokens ni valores de variables `secret` (se sustituyen por `***`). `ip` va vacía en lo que pasa
sin nadie delante: el final con error de una tarea (`*.end`), la retención de copias (usuario `(colmena)`) y las tareas
programadas que fallan (usuario `(programador)`; las que van bien están en su historial).

## WebSocket `/api/instances/{id}/console`

Al conectar llega primero el estado, luego las últimas líneas guardadas (hasta 500) y, si está encendida, las métricas.
Después, eventos en vivo. Cada mensaje es un objeto JSON en un marco de texto.

Servidor → cliente:
```json
{"type": "state", "state": "running"}
{"type": "line", "ts": 1798056000123, "level": "info", "text": "Servidor listo"}
{"type": "metrics", "cpu": 1.2, "ram_mb": 34, "ram_max_mb": 256, "players": 2, "players_max": 8}
{"type": "task", "task": {"id": "t8d2k5w9xz", "kind": "backup", "status": "running", "step": "Copiando", "done": 1048576, "total": 8388608}}
{"type": "error", "code": "forbidden", "message": "este servidor lo compartieron contigo solo para mirar; pide permiso a su dueño"}
```
- `task` lleva el Task completo cada vez que cambia, como mucho 4 veces por segundo. Al conectar no se repite: pide
  `GET .../tasks` una vez.
- `level`: `debug` | `info` | `warn` | `error` | `chat` | `command` (eco de lo que envió alguien) | `system` (avisos de Colmena).
- `text` es texto plano sin códigos de color. Muéstralo siempre como texto, nunca como HTML.
- `metrics` llega cada 2 segundos mientras hay proceso.

Cliente → servidor (nivel `operator` o más; queda en la auditoría):
```json
{"type": "command", "text": "say hola"}
```
Una sola línea de 1 a 500 caracteres, máximo 10 por segundo. Un comando rechazado contesta con `error` (`forbidden`,
`invalid_request`, `too_many_requests` o `conflict` si no está encendida) sin cerrar la conexión.

Códigos de cierre: `4401` la sesión venció o se cerró, `4404` la instancia se borró, `1013` el cliente iba demasiado lento
(reconecta), `1001` el servidor se está apagando.

## OpenAPI mínimo

```yaml
openapi: 3.1.0
info: {title: Colmena, version: 0.1.0}
components:
  securitySchemes:
    session: {type: apiKey, in: cookie, name: colmena_session}
  parameters:
    id: {name: id, in: path, required: true, schema: {type: string, pattern: '^[a-z0-9]{10}$'}}
  responses:
    Error:
      description: Error
      content: {application/json: {schema: {$ref: '#/components/schemas/Error'}}}
    Task:
      description: Trabajo en segundo plano
      content: {application/json: {schema: {$ref: '#/components/schemas/Task'}}}
    Instance:
      description: Instancia
      content: {application/json: {schema: {$ref: '#/components/schemas/Instance'}}}
    User:
      description: Usuario
      content: {application/json: {schema: {$ref: '#/components/schemas/User'}}}
  schemas:
    Error:
      type: object
      required: [error]
      properties:
        error:
          type: object
          required: [code, message]
          properties: {code: {type: string}, message: {type: string}, field: {type: string}}
    Credentials:
      type: object
      required: [username, password]
      additionalProperties: false
      properties:
        username: {type: string, description: Usuario de 3 a 32 caracteres a-z 0-9 . _ - o un correo, maxLength: 254}
        password: {type: string, minLength: 10, maxLength: 128}
        code: {type: string, description: Segundo factor; solo en login}
    Task:
      type: object
      properties:
        id: {type: string}
        kind: {type: string}
        status: {enum: [queued, running, done, failed, canceled]}
        step: {type: string}
        done: {type: integer}
        total: {type: integer}
        message: {type: string}
        error: {type: string}
        ref: {type: string}
        user: {type: string}
        created_at: {type: string, format: date-time}
        finished_at: {type: [string, 'null'], format: date-time}
    User:
      type: object
      required: [id, username, role, created_at]
      properties:
        id: {type: string}
        username: {type: string}
        role: {enum: [owner, member]}
        created_at: {type: string, format: date-time}
        usage:
          type: object
          properties: {servers: {type: integer}, running: {type: integer}, ram_mb: {type: integer}}
    Share:
      type: object
      properties:
        user_id: {type: string}
        username: {type: string}
        areas: {type: array, items: {enum: [view, power, console, files, backups, players]}}
        level: {enum: [viewer, operator]}
        modify: {type: boolean}
    Limits:
      type: object
      properties: {ram_mb: {type: integer, minimum: 0}, cpu_percent: {type: integer, minimum: 0, maximum: 100}}
    Restart:
      type: object
      properties:
        enabled: {type: boolean}
        max_attempts: {type: integer, minimum: 1, maximum: 20}
        delay_s: {type: integer, minimum: 1, maximum: 3600}
    Metrics:
      type: object
      properties:
        cpu: {type: number}
        ram_mb: {type: integer}
        ram_max_mb: {type: integer}
        players: {type: integer}
        players_max: {type: integer}
    Instance:
      type: object
      required: [id, name, template, cover, state, install, ports, limits, restart, autostart, tags, variables, metrics]
      properties:
        id: {type: string}
        name: {type: string}
        template:
          type: object
          properties: {id: {type: string}, name: {type: string}, version: {type: string}}
        cover: {type: string}
        category: {type: string}
        state: {enum: [stopped, starting, running, stopping, crashed]}
        install:
          type: object
          properties:
            status: {enum: [pending, installing, ready, failed]}
            step: {type: string}
            error: {type: string}
        ports:
          type: array
          items:
            type: object
            properties:
              key: {type: string}
              label: {type: string}
              protocol: {enum: [tcp, udp, both]}
              port: {type: integer, minimum: 1024, maximum: 65535}
        limits: {$ref: '#/components/schemas/Limits'}
        restart: {$ref: '#/components/schemas/Restart'}
        autostart: {type: boolean}
        tags: {type: array, maxItems: 10, items: {type: string, maxLength: 24}}
        variables: {type: object}
        secrets_set: {type: array, items: {type: string}}
        dir: {type: string}
        access: {enum: [viewer, operator, editor, owner]}
        shared_by: {type: string}
        started_at: {type: [string, 'null'], format: date-time}
        exit_code: {type: [integer, 'null']}
        last_error: {type: string}
        metrics: {anyOf: [{$ref: '#/components/schemas/Metrics'}, {type: 'null'}]}
        players: {type: array, items: {type: string}}
        warnings: {type: array, items: {type: string}}
        created_at: {type: string, format: date-time}
        updated_at: {type: string, format: date-time}
    InstanceInput:
      type: object
      additionalProperties: false
      properties:
        name: {type: string, minLength: 1, maxLength: 60}
        template: {type: string}
        variables: {type: object}
        ports: {type: object, additionalProperties: {type: integer}}
        limits: {$ref: '#/components/schemas/Limits'}
        restart: {$ref: '#/components/schemas/Restart'}
        autostart: {type: boolean}
        tags: {type: array, items: {type: string}}
        timezone: {type: string}
        dir: {type: string, description: Carpeta propia; solo al crear y solo en Windows}
security: [{session: []}]
paths:
  /api/health:
    get: {security: [], responses: {'200': {description: Estado}}}
  /api/setup:
    post:
      security: []
      requestBody: {content: {application/json: {schema: {$ref: '#/components/schemas/Credentials'}}}}
      responses: {'201': {$ref: '#/components/responses/User'}, default: {$ref: '#/components/responses/Error'}}
  /api/register:
    post:
      security: []
      requestBody: {content: {application/json: {schema: {$ref: '#/components/schemas/Credentials'}}}}
      responses: {'201': {$ref: '#/components/responses/User'}, default: {$ref: '#/components/responses/Error'}}
  /api/login:
    post:
      security: []
      requestBody: {content: {application/json: {schema: {$ref: '#/components/schemas/Credentials'}}}}
      responses: {'200': {$ref: '#/components/responses/User'}, default: {$ref: '#/components/responses/Error'}}
  /api/logout:
    post: {responses: {'204': {description: Sesión cerrada}}}
  /api/me:
    get: {responses: {'200': {$ref: '#/components/responses/User'}}}
  /api/templates:
    get: {responses: {'200': {description: Plantillas}}}
  /api/instances:
    get: {responses: {'200': {description: Instancias}}}
    post:
      requestBody: {content: {application/json: {schema: {$ref: '#/components/schemas/InstanceInput'}}}}
      responses: {'201': {$ref: '#/components/responses/Instance'}, default: {$ref: '#/components/responses/Error'}}
  /api/instances/{id}:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {$ref: '#/components/responses/Instance'}}}
    patch:
      requestBody: {content: {application/json: {schema: {$ref: '#/components/schemas/InstanceInput'}}}}
      responses: {'200': {$ref: '#/components/responses/Instance'}, default: {$ref: '#/components/responses/Error'}}
    delete: {responses: {'204': {description: Borrada}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/{action}:
    parameters:
      - {$ref: '#/components/parameters/id'}
      - {name: action, in: path, required: true, schema: {enum: [start, stop, restart, kill, install]}}
    post: {responses: {'202': {$ref: '#/components/responses/Instance'}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/audit:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Auditoría del servidor}}}
  /api/instances/{id}/shares:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Cuentas con las que se comparte}}}
    put:
      requestBody: {content: {application/json: {schema: {type: object, required: [username, areas, level]}}}}
      responses: {'200': {description: Cuentas con las que se comparte}, default: {$ref: '#/components/responses/Error'}}
  /api/instances/{id}/shares/{user}:
    parameters:
      - {$ref: '#/components/parameters/id'}
      - {name: user, in: path, required: true, description: La cuenta o `me`, schema: {type: string}}
    delete: {responses: {'204': {description: Quitado}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/folder/move:
    parameters: [{$ref: '#/components/parameters/id'}]
    post:
      requestBody: {content: {application/json: {schema: {type: object, properties: {dir: {type: string}}}}}}
      responses: {'202': {description: Tarea}, default: {$ref: '#/components/responses/Error'}}
  /api/instances/{id}/folder/open:
    parameters: [{$ref: '#/components/parameters/id'}]
    post: {responses: {'204': {description: Abierta}, default: {$ref: '#/components/responses/Error'}}}
  /api/settings/folders:
    get: {responses: {'200': {description: Carpeta de los servidores}}}
    put:
      requestBody: {content: {application/json: {schema: {type: object, required: [dir], properties: {dir: {type: string}}}}}}
      responses: {'200': {description: Carpeta de los servidores}, default: {$ref: '#/components/responses/Error'}}
  /api/folders:
    parameters: [{name: path, in: query, schema: {type: string}}]
    get: {responses: {'200': {description: Carpetas}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/metrics:
    parameters:
      - {$ref: '#/components/parameters/id'}
      - {name: range, in: query, schema: {enum: [1h, 24h, 7d], default: 24h}}
    get: {responses: {'200': {description: Historial}}}
  /api/instances/{id}/console:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'101': {description: WebSocket}}}
  /api/users:
    get: {responses: {'200': {description: Usuarios}}}
  /api/users/{id}:
    parameters: [{$ref: '#/components/parameters/id'}]
    delete: {responses: {'204': {description: Borrado}}}
  /api/audit:
    get: {responses: {'200': {description: Auditoría}}}
  /api/me/shares/reviewed:
    post: {responses: {'204': {description: Revisado}}}
  /api/me/password:
    post: {responses: {'204': {description: Contraseña cambiada}, default: {$ref: '#/components/responses/Error'}}}
  /api/me/totp:
    post: {responses: {'200': {description: Secreto sin activar}, default: {$ref: '#/components/responses/Error'}}}
  /api/me/totp/{action}:
    parameters: [{name: action, in: path, required: true, schema: {enum: [confirm, disable, recovery-codes]}}]
    post: {responses: {'200': {description: Códigos de recuperación}, '204': {description: Desactivada}}}
  /api/me/profile:
    patch: {responses: {'200': {$ref: '#/components/responses/User'}, default: {$ref: '#/components/responses/Error'}}}
  /api/me/avatar:
    get: {responses: {'200': {description: Foto}}}
    put: {responses: {'204': {description: Guardada}, default: {$ref: '#/components/responses/Error'}}}
    delete: {responses: {'204': {description: Quitada}}}
  /api/users/{id}/avatar:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Foto}}}
  /api/me/push:
    get: {responses: {'200': {description: Clave pública}}}
    put:
      requestBody: {content: {application/json: {schema: {type: object, required: [endpoint, keys, lang]}}}}
      responses: {'204': {description: Activado}, default: {$ref: '#/components/responses/Error'}}
    delete: {responses: {'204': {description: Quitado}, default: {$ref: '#/components/responses/Error'}}}
  /api/me/push/test:
    post: {responses: {'204': {description: Enviado}, default: {$ref: '#/components/responses/Error'}}}
  /api/settings/security:
    get: {responses: {'200': {description: Ajustes}}}
    put: {responses: {'200': {description: Ajustes}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/files:
    parameters:
      - {$ref: '#/components/parameters/id'}
      - {name: path, in: query, schema: {type: string, default: .}}
    get: {responses: {'200': {description: Contenido de la carpeta}, default: {$ref: '#/components/responses/Error'}}}
    delete: {responses: {'200': {description: En la papelera}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/files/content:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Texto}, default: {$ref: '#/components/responses/Error'}}}
    put: {responses: {'200': {description: Guardado}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/files/download:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Archivo, content: {application/octet-stream: {}}}}}
  /api/instances/{id}/files/upload:
    parameters: [{$ref: '#/components/parameters/id'}]
    post: {requestBody: {content: {multipart/form-data: {}}}, responses: {'201': {description: Subidos}}}
  /api/instances/{id}/files/{action}:
    parameters:
      - {$ref: '#/components/parameters/id'}
      - {name: action, in: path, required: true, schema: {enum: [mkdir, move, copy, compress, extract, fetch]}}
    post: {responses: {'200': {description: Movido}, '201': {description: Creada}, '202': {$ref: '#/components/responses/Task'}}}
  /api/instances/{id}/trash:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Papelera}}}
    delete: {responses: {'202': {$ref: '#/components/responses/Task'}}}
  /api/instances/{id}/trash/{item}/restore:
    parameters: [{$ref: '#/components/parameters/id'}, {name: item, in: path, required: true, schema: {type: string}}]
    post: {responses: {'200': {description: Restaurado}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/tasks:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Tareas}}}
  /api/instances/{id}/tasks/{task}:
    parameters: [{$ref: '#/components/parameters/id'}, {name: task, in: path, required: true, schema: {type: string}}]
    get: {responses: {'200': {$ref: '#/components/responses/Task'}}}
  /api/instances/{id}/tasks/{task}/cancel:
    parameters: [{$ref: '#/components/parameters/id'}, {name: task, in: path, required: true, schema: {type: string}}]
    post: {responses: {'204': {description: Cancelada}}}
  /api/instances/{id}/backups:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Copias}}}
    post: {responses: {'202': {$ref: '#/components/responses/Task'}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/backups/settings:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Ajustes}}}
    put: {responses: {'200': {description: Ajustes}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/backups/{backup}:
    parameters: [{$ref: '#/components/parameters/id'}, {name: backup, in: path, required: true, schema: {type: string}}]
    get: {responses: {'200': {description: Copia}}}
    patch: {responses: {'200': {description: Copia}}}
    delete: {responses: {'204': {description: Borrada}}}
  /api/instances/{id}/backups/{backup}/{action}:
    parameters:
      - {$ref: '#/components/parameters/id'}
      - {name: backup, in: path, required: true, schema: {type: string}}
      - {name: action, in: path, required: true, schema: {enum: [verify, restore, download]}}
    get: {responses: {'200': {description: Archivo (solo download)}}}
    post: {responses: {'202': {$ref: '#/components/responses/Task'}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/schedules:
    parameters: [{$ref: '#/components/parameters/id'}]
    get: {responses: {'200': {description: Tareas programadas}}}
    post: {responses: {'201': {description: Creada}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/schedules/{schedule}:
    parameters: [{$ref: '#/components/parameters/id'}, {name: schedule, in: path, required: true, schema: {type: string}}]
    get: {responses: {'200': {description: Tarea programada}}}
    patch: {responses: {'200': {description: Cambiada}, default: {$ref: '#/components/responses/Error'}}}
    delete: {responses: {'204': {description: Borrada}}}
  /api/instances/{id}/schedules/{schedule}/run:
    parameters: [{$ref: '#/components/parameters/id'}, {name: schedule, in: path, required: true, schema: {type: string}}]
    post: {responses: {'202': {description: En marcha}, default: {$ref: '#/components/responses/Error'}}}
  /api/instances/{id}/schedules/{schedule}/runs:
    parameters: [{$ref: '#/components/parameters/id'}, {name: schedule, in: path, required: true, schema: {type: string}}]
    get: {responses: {'200': {description: Historial}}}
  /api/webhooks:
    get: {responses: {'200': {description: Avisos}}}
    post: {responses: {'201': {description: Creado}, default: {$ref: '#/components/responses/Error'}}}
  /api/webhooks/{webhook}:
    parameters: [{name: webhook, in: path, required: true, schema: {type: string}}]
    delete: {responses: {'204': {description: Borrado}, default: {$ref: '#/components/responses/Error'}}}
```

## Minecraft: jugadores, acciones y doctor de errores (M4)

Valen solo para instancias de la plantilla `minecraft-java` (`404` en las demás). El contrato que esperaba la interfaz está en
[MINECRAFT-UI.md](MINECRAFT-UI.md); las diferencias están anotadas allí.

| Ruta | Rol | Área | Respuesta |
|---|---|---|---|
| `GET /api/instances/{id}/minecraft/players` | viewer | players | `200` Players |
| `GET /api/instances/{id}/minecraft/actions` | viewer | view | `200` Actions: el catálogo cerrado, por orden de preferencia, con cuándo está disponible cada acción |
| `POST /api/instances/{id}/minecraft/actions/preview` | viewer | view | `200` Preview: valida y dice el comando exacto, sin hacerlo |
| `POST /api/instances/{id}/minecraft/actions/run` | operator (dueño en las de `admin_only`) | view | `200` Run |
| `PUT /api/instances/{id}/minecraft/actions/preferences` | operator | players | `200` Prefs |
| `GET /api/instances/{id}/minecraft/incidents` | viewer | view | `200` Incidents |
| `POST /api/instances/{id}/minecraft/incidents/{incident}/dismiss` | operator | power | `204` |
| `PUT /api/instances/{id}/minecraft/autorestart` | dueño | power | `200` AutoRestart |

### Jugadores
`Players` = `{online:[{name, since|null}], count:{online, max, source:"ping"|"console", latency_ms?}, ops:[nombre], op_levels:[{name, level}],
whitelist:[nombre], whitelist_enabled, banned:[{name, reason, at|null}], known:[nombre], history:[{name, sessions:[{joined, left?, ended_by?}]}],
offline_mode, problems:[archivo]}`.
- Quién está conectado sale de la consola (entradas y salidas, con la hora de la línea que las anunció) y, con el servidor encendido, del
  propio servidor (la misma consulta que hace la lista de servidores del juego, con una copia de 3 s). `count.source` dice cuál de los dos
  da la cuenta. No hay tiempo de conexión por jugador: `ping_ms` por jugador no existe porque el servidor no lo da.
- `ops`, `whitelist`, `banned` y `known` se leen de `ops.json`, `whitelist.json`, `banned-players.json` y `usercache.json` de la instancia. Esos
  archivos son entrada no confiable: solo valen los nombres que cumplen `^\.?[A-Za-z0-9_]{1,16}$` (con punto delante son de Bedrock) y los
  motivos se limpian a una línea imprimible de hasta 100 caracteres. Un archivo que existe pero no se entiende sale en `problems`.
- `history` son las últimas 10 visitas de los últimos 100 jugadores, por orden de última visita. `ended_by:"server_stopped"` es una visita que
  terminó porque el servidor se cerró (la hora es la del aviso de Colmena). Se guarda en la base y no inventa horas.

### Acciones
Un catálogo cerrado (`GET …/actions` lo describe): `op deop kick ban pardon whitelist_add whitelist_remove gamemode tp give time weather
difficulty save say whitelist_toggle start stop restart` y las de ajustes `set_ram set_port accept_eula view_distance reinstall`.
Cada una es `{id, group, title, description, kind:"command"|"lifecycle"|"setting", params:[{key, label, type:"player"|"enum"|"text"|"int",
options?, labels?, min?, max?, optional?, source?}], danger, admin_only, when, available, why_not?}`.

- **Nunca hay texto libre**: el jugador debe cumplir el patrón de nombre de arriba, los `enum` y los números vienen de listas y rangos fijos, el
  motivo de `kick` y `ban` es uno de «Trampas», «Destrozos», «Mal comportamiento», «Spam» (o ninguno) y `give` solo entrega nueve objetos. La única excepción
  es el mensaje de `say`: una sola línea de hasta 200 caracteres imprimibles, sin saltos ni caracteres de control. Un dato de más o de menos es un `400`
  con `field:"params.<clave>"`.
- **Cuándo**: las órdenes de consola, con el servidor encendido (`running`); `start`, con el servidor apagado o caído; `stop`, encendido o arrancando; las que
  cambian ajustes guardados (`set_ram`, `set_port`, `accept_eula`, `reinstall`), con el servidor apagado o caído; `view_distance`, siempre (se nota al
  reiniciar). Fuera de su momento, `409 conflict` con la razón en `message` (y en `why_not` del catálogo).
- **Vista previa** (`POST …/actions/preview`, cuerpo `{action, params}`): `{action, command, danger, warning?, available, why_not?, admin_only}`.
  `command` es el texto exacto: la línea de consola, o `stop`, `start`, `restart` para el ciclo de vida, o una descripción como
  `memoria del juego: 3072 MB` para los ajustes. `warning` avisa de `online-mode=false` o de que un nombre de Bedrock (con punto) necesita `fwhitelist`.
- **Ejecutar** (`POST …/actions/run`, cuerpo `{action, params, command}`): Colmena vuelve a construir el comando con el catálogo. En las acciones con
  `danger` (`op`, `ban`, `stop`, `restart`, apagar la lista blanca, `accept_eula`, `reinstall`) `command` es obligatorio y debe ser idéntico; en las demás es opcional, pero si
  viene debe coincidir. Si no, `409 command_mismatch` con `field:"command"` y no se hace nada. Las de `admin_only` (nombre heredado: son las del dueño) dan `403` a los demás.
  Respuesta: `{command, output:[…]}` con hasta 5 líneas que el juego escribió justo después (datos del juego, sin chat). Queda en la auditoría
  como `minecraft.action` (y `instance.accept` al aceptar el EULA).
- **Bedrock y Floodgate**: los nombres con punto inicial se aceptan, pero `fwhitelist` (la lista blanca de Floodgate) **está pendiente**: `whitelist_add` con
  un nombre de Bedrock avisa de ello.
- **Preferencias** (`PUT …/actions/preferences`, cuerpo `{order, pinned, hidden}`): listas de ids del catálogo sin repetir (`400` si hay otros). `order`
  se completa con las acciones que falten. Son por instancia y se guardan en la base.

### Incidentes
`Incidents` = `{incidents:[Incident], autorestart:AutoRestart}`. `Incident` = `{id, rule, severity:"bad"|"warn", title, detail, hint?, count, first_at,
last_at, source:"console"|"log"|"crash-report"|"state", examples:[línea], fixes:[Fix], explanation?}`.
- El doctor lee la consola de cada instancia mientras Colmena corre, sus informes `crash-reports/crash-*.txt`, los `hs_err_pid*.log` de Java y, al
  empezar a vigilar una instancia apagada, el final de `logs/latest.log`. Las líneas parecidas son **un** incidente con su `count`; `title` y `detail` explican qué
  pasó y `hint` cómo arreglarlo, en español. Si el origen es un archivo, `last_at` es la hora de su última modificación (las líneas del registro no traen fecha).
- Reglas (v1): Java equivocado (`java_version`, con el mapa de archivo de clases 52=8, 61=17, 65=21, 69=25), `eula`, `port` ocupado, `oom` y `jvm_memory` (memoria),
  `dependency` (falta una dependencia: Fabric, Forge, NeoForge o plugins de Bukkit), `mixin`, `client_mod` (`net/minecraft/client` en un servidor), `plugin`,
  `plugin_load`, `plugin_api`, `world_newer`, `watchdog` (servidor colgado), `crash` e informes (`crash_report`, `jvm_crash`), `lag` («Can't keep up!»), `exception`,
  `error` (cualquier otro error del servidor, agrupado por su forma), y por estado `crashed`, `autorestart`, `gave_up` y `whitelist_empty` (lista blanca encendida sin nadie).
- **La consola es entrada no confiable.** El chat, las órdenes de jugadores y los avisos de Colmena (niveles `chat`, `command` y `system`) no se analizan nunca. Cada regla va
  pegada al principio del mensaje que escribe el servidor tras su cabecera de hora y nivel (los formatos de Paper, Fabric, Forge y NeoForge), y las que miran la salida de
  Java o una traza (líneas sin cabecera, que un jugador no puede escribir) lo hacen solo ahí. Los nombres de plugin, mod y dependencia solo se usan si tienen forma de nombre.
  Los ejemplos salen sin direcciones IP y con tope de longitud. Siguen siendo datos: no instrucciones.
- **Arreglar solo propone**: cada `Fix` = `{action, title, detail?, params?, command?, danger, admin_only, needs?, available, why_not?, warning?}` es una acción del
  catálogo de arriba, ya validada, con su comando exacto. No se aplica sola: quien la quiere la manda a `POST …/actions/run` con ese `command`. `needs` lista los datos que faltan
  (por ejemplo el `player` de `whitelist_add`). Ejemplos: subir la memoria (`set_ram`, hasta tres cuartos de la RAM del equipo), bajar la distancia de vista (`view_distance`), aceptar el EULA
  (`accept_eula`, con confirmación), cambiar el puerto, reinstalar para elegir otro Java, o encender de nuevo.
- `POST …/incidents/{incident}/dismiss` descarta uno (queda en la auditoría): vuelve a salir, de cero, solo si pasa otra vez después. El descarte se guarda en la base.

### Autoencendido tras una caída
`AutoRestart` = `{enabled, max, window_s, attempts, gave_up, last_attempt_at|null}`. **Apagado por defecto.** Si su dueño lo activa (`PUT …/autorestart`, cuerpo
`{"enabled":true|false}`), Colmena vuelve a encender una instancia que **cayó** — su estado es `crashed`, que mide Colmena; el texto de la consola nunca cuenta — tras esperar 20 s (por si la
política de reintentos de la propia instancia ya lo hizo), con un tope de `max` intentos (3) por ventana de `window_s` (30 min). Cada intento deja un incidente `autorestart` y una entrada de
auditoría (`minecraft.autorestart`, usuario `colmena`); al llegar al tope deja `gave_up` y no insiste. Activarlo no revive una caída anterior y cambiarlo reinicia la cuenta.

### Límites conocidos de esta fase
- Los incidentes viven en memoria. Al reiniciar Colmena se vuelve a leer lo que dejaron los archivos (`logs/latest.log`, `crash-reports/`, `hs_err_pid*.log`) de las instancias apagadas;
  los que salen del estado (`crashed`, `autorestart`, `gave_up`) se pierden. Los descartes y los ajustes de autoencendido sí se guardan.
- El ping de estado del servidor va siempre a `127.0.0.1` y al puerto en el que escucha el juego: con la portería, el interno.
- `ping_ms` por jugador no existe. `fwhitelist` (Floodgate) está pendiente. Crear instancias con la lista blanca apagada es una variable de la plantilla que aún falta.


## Puerto sugerido

| Ruta | Rol | Área | Respuesta |
|---|---|---|---|
| `GET /api/minecraft/ports/suggest` | viewer | global | `200` `{"port": 25565}`: el primer puerto desde 25565 que no usa otra instancia ni otro programa de este equipo. `409` si no hay ninguno en los 50 siguientes |

No admite parámetros (se ignoran): la ruta no sirve para sondear qué puertos están abiertos.

## Contenido de Minecraft: plugins, mods y modpacks

Solo en instancias de la plantilla `minecraft-java` (en otras, `404`). Los plugins van a `plugins/` (Paper, Purpur, Folia) y los mods a
`mods/` (Fabric, Quilt, Forge, NeoForge); Vanilla no admite nada (`409`).

| Ruta | Rol | Área | Notas |
|---|---|---|---|
| `GET /api/minecraft/content/sources` | viewer | global | Tiendas. `[{id, name, available, needs_key, key_set, kinds}]` |
| `GET /api/minecraft/content/search?source=&q=&kind=&mc_version=&loader=&page=` | viewer | global | `{hits: [ContentHit], total, offline}`, de 20 en 20. `source` es `modrinth` por defecto; `kind`, `plugin` o `mod`. `loader` incluye los compatibles: `paper` busca también `spigot` y `bukkit` |
| `GET /api/minecraft/content/{source}/{content}?instance=` | viewer | filtered | Ficha con `versions` (hasta 50). Con `instance`, solo las que le sirven, y `recommended` es la que se instalaría |
| `GET /api/minecraft/content/{source}/{content}/icon` | viewer | global | El icono que publica la tienda (PNG, JPG, GIF o WebP). `204` si no tiene o no se pudo traer |
| `GET /api/minecraft/modpacks/search?q=&source=&page=` | viewer | global | `{hits: [{id, source, name, summary, author, url, downloads, loader, mc_version, version, mods, icon}], total, offline}`. `mods` es aproximado |
| `POST /api/minecraft/modpacks/preview` | viewer | global | `{source?, id, version_id?}` → **ModpackPreview**. Descarga el pack y lo lee sin instalar nada |
| `POST /api/minecraft/modpacks/upload` | viewer | global | `multipart/form-data`, un solo `file` (`.mrpack` o `.zip`, hasta 2 GB) → `201` **ModpackPreview** |
| `POST /api/minecraft/modpacks/install` | viewer | global | Crea una instancia con el pack. `202` `{instance, task}` |
| `GET /api/instances/{id}/content` | viewer | files | `{items: [ContentItem], undo, offline, left_out}`. Busca versiones nuevas (`update_to`); con `?updates=false`, no. `left_out` son los mods del modpack que no se instalaron por ser solo de cliente: `[{name, file, why, source?, id?}]` |
| `POST /api/instances/{id}/content` | operator con permiso | files | `{source, content_id, version_id?, force?}` → `201` **ContentChange** |
| `GET /api/instances/{id}/content/{content}/icon?source=` | viewer | files | El icono que trae dentro un jar que no es de ninguna tienda, como PNG de 96×96. `204` si no trae |
| `DELETE /api/instances/{id}/content/{content}?source=&force=` | operator con permiso | files | `204`. `409` si otro lo necesita, salvo `force=true` |
| `POST /api/instances/{id}/content/upload?force=&replace=` | operator con permiso | files | `multipart/form-data`, uno o más `file` (`.jar`, o `.zip` con varios `.jar`) → `201` **ContentChange** |
| `POST /api/instances/{id}/content/update` | operator con permiso | files | `{ids?, dry_run?, confirm?}` → **ContentUpdate**. Sin `ids`, todo |
| `POST /api/instances/{id}/content/update-all` | operator con permiso | files | `{dry_run?, confirm?}` → **ContentUpdate** |
| `POST /api/instances/{id}/content/toggle` | operator con permiso | files | Activa o desactiva sin borrar. `{items: [{source, id}], enabled, force?}` → `{changed: [ContentItem], warnings: [texto]}` |
| `POST /api/instances/{id}/content/rollback` | operator con permiso | files | Deshace el último cambio. `{undone, items, undo}` |
| `GET /api/instances/{id}/content/audit` | viewer | files | `{findings: [Finding]}`. No usa Internet |
| `GET /api/minecraft/sets` | viewer | global | Los conjuntos de la cuenta. `{sets: [ModSet], max_sets, max_items}`; cada uno trae solo sus 6 primeros `items` |
| `POST /api/minecraft/sets` | viewer | global | `{name, software, mc_version, items?: [SetItemInput]}` → `201` **ModSet** |
| `GET /api/minecraft/sets/{set}` | viewer | global | **ModSet** entero |
| `GET /api/minecraft/sets/{set}/export` | viewer | global | El conjunto como archivo para pasárselo a otra persona o equipo (ver **Archivo de perfil**) |
| `POST /api/minecraft/sets/import` | viewer | global | `multipart/form-data` con un solo `file`: un archivo de perfil o un `.mrpack`. Devuelve la vista previa **Import** y no guarda nada |
| `PATCH /api/minecraft/sets/{set}` | viewer | global | `{rev, name?, software?, mc_version?, items?: [SetItemInput]}` → **ModSet**. `items` es la lista entera: así se quita, se reordena y se cambia. `409` si `rev` ya no es la última |
| `DELETE /api/minecraft/sets/{set}` | viewer | global | `204`. Los servidores donde se aplicó no cambian |
| `POST /api/minecraft/sets/{set}/items` | viewer | global | Añade uno al final. **SetItemInput** → **ModSet**. `409` si ya está |
| `POST /api/instances/{id}/content/save-set` | viewer | files | Guarda lo instalado como un conjunto propio. `{name}` → `201` `{set: ModSet, left_out: [Present]}` |
| `POST /api/instances/{id}/content/apply-set` | operator con permiso | files | Vista previa o aplicar. `{set, mode: "add"\|"replace", remove_manual?, dry_run?, confirm?}` → **SetPlan** |
| `GET /api/settings/minecraft/curseforge` | dueña del equipo | global | `{key_set}`. La clave nunca se devuelve |
| `PUT /api/settings/minecraft/curseforge` | dueña del equipo | global | `{key}` → `{key_set, verified}`. Vacía la borra. Una que CurseForge rechaza no se guarda (`400`, `field: "key"`); `verified: false` si no se pudo preguntar |

**Cómo se hacen los cambios.** Instalar, quitar, actualizar, subir, activar, desactivar y deshacer son tareas de la instancia (`kind`: `content.install`,
`content.remove`, `content.update`, `content.upload`, `content.enable`, `content.disable`, `content.set`, `content.rollback`): se ve su avance por el WebSocket y chocan (`409`) con otra
tarea en marcha. La respuesta llega cuando terminan, así que puede tardar minutos. Mientras tanto la instancia no se puede encender. Cada
cambio entra entero o no entra. Con el servidor **encendido** solo se puede añadir (`restart_required: true`); lo demás da `409`.

Errores con código propio, todos `409`:

| `code` | Qué pasa | Qué hacer |
|---|---|---|
| `client_only` | Es solo para el cliente | Avisar; repetir con `force: true` si se insiste |
| `wrong_loader` | No es para ese servidor | Buscar la versión correcta; `force: true` lo pone igual |
| `manual_download` | Su autor no deja que lo descargue un programa. `message` lleva la página | Descargarlo a mano y usar `upload` |
| `key_missing` | Falta la clave de CurseForge | Enviar a la dueña del equipo a Administración → Contenido |

**Activar y desactivar.** Lo desactivado se queda en la carpeta con `.disabled` al final del nombre (`enabled: false`) y el servidor no lo carga; también se
reconoce lo que alguien renombró a mano. Varios a la vez son **un solo cambio**, que se deshace de una vez, y lo que ya estaba como se pide no cuenta.
Desactivar algo que otro activado necesita da `409` salvo que vaya en la misma petición o con `force: true`. Activar trae de vuelta lo desactivado que haga
falta (lo dice en `warnings`) y da `409` si se lleva mal con algo activado (`force: true` lo pone igual) o si hay otra copia activada (siempre).
Lo desactivado no frena un cambio de versión ni sale en la revisión, y «actualizar todo» no lo toca; pedido por su id se actualiza y sigue desactivado.

En `upload`, un `409` con `field: "replace"` significa que ya hay uno: repite con `replace=true`.

**ContentHit**. `side` usa `required`, `optional` o `unsupported`. `latest` es la última publicada, que puede no ser la que se instale:
esa se elige al instalar, para la versión y el cargador del servidor.
```json
{"id": "NpvuJQoq", "source": "modrinth", "name": "ViaBackwards", "summary": "...", "author": "kennytv", "url": "https://modrinth.com/project/NpvuJQoq",
 "downloads": 2568965, "kind": "plugin", "loaders": ["folia", "paper", "velocity"], "mc_versions": ["26.3", "26.4.1"],
 "side": {"client": "optional", "server": "optional"},
 "icon": "/api/minecraft/content/modrinth/NpvuJQoq/icon",
 "latest": {"version": "5.13.2", "dependencies": [{"id": "P1OZGk5p", "name": "ViaVersion", "kind": "required"}]}}
```

**ContentItem**. `managed: false` es un jar que alguien copió a mano (`source: "local"`); `missing: true`, uno anotado cuyo archivo ya no
está; `requested: false`, uno que se instaló solo porque otro lo necesita; `enabled: false`, uno desactivado. `source` puede ser también `modpack`. Una lista vacía en
`mc_versions` significa que no se sabe, no que no sirva.
```json
{"id": "NpvuJQoq", "source": "modrinth", "name": "ViaBackwards", "kind": "plugin", "version": "5.13.2", "version_id": "abc", "file": "plugins/ViaBackwards-5.13.2.jar",
 "size": 1442227, "loaders": ["folia", "paper"], "mc_versions": ["26.3"], "side": {"client": "optional", "server": "optional"},
 "dependencies": [{"id": "P1OZGk5p", "name": "ViaVersion", "kind": "required"}], "update_to": "5.13.3", "update_channel": "release",
 "requested": true, "enabled": true, "managed": true, "missing": false, "installed_by": "admin", "installed_at": "2026-12-24T20:00:00Z",
 "icon": "/api/minecraft/content/modrinth/NpvuJQoq/icon"}
```
`undo` dice qué desharía `rollback` (`{id, action, names, user, at}`, con `action` `install`, `update`, `remove`, `enable`, `disable` o `set`) o es `null`. Se guardan los
10 últimos cambios y se deshacen de uno en uno. Vuelven los jar y la lista, **no la configuración ni los datos** que el plugin o mod haya
cambiado al arrancar: para eso están las copias de la instancia. Vuelve el jar que había, también si el plugin se había actualizado solo.

**Iconos.** ContentHit, ContentItem, los `items` de un conjunto, **Present** y `install` de SetPlan traen `icon`: una **ruta de Colmena** lista para un `<img>`, o vacía si se sabe que no tiene. Vale también para lo
instalado antes de que hubiera iconos, porque sale de la tienda y el id. Mientras no se sabe viene la ruta y puede contestar `204`: enseña entonces el dibujo de siempre (`onerror`). La web no carga imágenes de
fuera (`img-src 'self'`): las trae el servidor, con una dirección que solo da la tienda (nunca quien pide), por HTTPS y únicamente de `cdn.modrinth.com`, `hangarcdn.papermc.io` y `media.forgecdn.net`, sin
seguir redirecciones a otro sitio, hasta 512 KB y comprobando que sea una imagen; SVG no se admite. Se guardan una semana. Tope propio de 600 por minuto y usuario (60 si hay que preguntar antes a la tienda, o si el icono de un jar pasa de 1024×1024 píxeles); al pasarlo, `204`.

**Límite de ritmo de las tiendas**: las rutas que consultan Modrinth, CurseForge o Hangar por orden de una persona (búsqueda y ficha de plugins, mods y modpacks, `modpacks/preview`, `modpacks/install` sin `token`,
`content/update` y `update-all`, `POST …/minecraft/updates` con `kind` `content` o `modpack`, las vistas previas y aplicaciones de recetas, y `apply-set` y los cambios de `items` de un conjunto) comparten un tope de **30 peticiones por minuto y usuario**
(ventana deslizante; constante `sourceRequestsPerMinute` en `internal/api/ratelimit.go`). Pasado el tope, `429` `too_many_requests` con la cabecera `Retry-After` (segundos) y un mensaje en español
que dice cuánto esperar. No se anota en la auditoría para que un abuso no la llene; lo que no sale a Internet (`GET …/content?updates=false`, `content/audit`) no cuenta.

**ContentChange**: `{installed: [ContentItem], warnings: [texto], optional: [{id, name, kind}], restart_required}`. Un envío de `upload` puede ocupar hasta 1 GB, ya descomprimido. El primero de `installed` es
el pedido; los demás, sus dependencias obligatorias. `optional` son las recomendadas que no están.

**ContentUpdate**: lo de ContentChange y `{dry_run, updates: [{id, source, name, from, to, channel}], skipped: [{name, reason}], adds: [nombre]}`.
Nunca pasa solo de una versión estable a una de prueba.

**Sello del plan (`confirm`)**: la vista previa (`dry_run: true`) trae `confirm`, un sello de lo que se actualizaría. Al aplicar se puede mandar ese mismo `confirm`:
el servidor recalcula el plan y, si ya no coincide (salió otra versión, cambió lo instalado), responde `409` `plan_changed` con `field: "confirm"` y no cambia nada;
vuelve a pedir la vista previa. **`confirm` es opcional**: sin él se aplica como siempre, sin comprobar. Un sello que no vale queda en la auditoría como `content.update` fallida.

**Finding**: `{id, severity, code, title, detail, fix, action?, items}`. `severity` es `bad` o `warn`; `items`, los archivos; `action`, el arreglo con
un botón: `{action: "install"|"update"|"remove"|"enable", source, id}`. `code`: `duplicate`, `client_only`, `missing_dependency`, `wrong_loader`,
`wrong_version`, `incompatible`, `not_recognized`, `missing_file`, `changed_file`, `wrong_folder` o `manual_download`.

**Conjuntos de mods y plugins.** Una lista con nombre que mezcla Modrinth, CurseForge y Hangar, hecha para un software y una versión de Minecraft. Es **privada de su
dueño**: para cualquier otra cuenta, también la dueña del equipo, no existe (`404`), y su nombre no sale en la auditoría. Aplicarla exige además permiso para editar los
archivos del servidor de destino. Hasta 50 por cuenta y 300 elementos por conjunto. (No es el «perfil» de `/api/me/profile`.)

**SetItemInput**: `{source, id, version_id?, enabled?}`. Sin `version_id` vale la mejor versión para cada servidor; `enabled` es `true` si falta. El nombre lo pone la tienda.

**ModSet**:
```json
{"id": "k3f9x2m7qa", "name": "Técnico", "software": "fabric", "mc_version": "26.3", "kind": "mod", "rev": 3, "count": 1,
 "items": [{"source": "modrinth", "id": "gvQqBUqZ", "slug": "lithium", "name": "Lithium", "enabled": true, "version_id": "", "version": "",
   "icon": "/api/minecraft/content/modrinth/gvQqBUqZ/icon"}],
 "created_at": "2026-12-31T20:00:00Z", "updated_at": "2026-12-31T20:00:00Z"}
```
`save-set` guarda lo pedido por alguien, con su versión y si está activado; las dependencias no, porque vuelven solas. `left_out` es lo que no se puede guardar: los jar
subidos a mano y los que venían en un modpack sin decir de dónde son. **Present**: `{source, id, name, version, file, icon}`.

**Aplicar.** `add` instala lo que falta y activa lo que el conjunto quiere activado; ni cambia versiones, ni desactiva, ni quita. `replace` deja el servidor como el conjunto: además cambia a
las versiones fijadas, activa o desactiva y quita lo demás, **menos lo que algo necesita** (`kept`) y **menos los jar subidos a mano** (`manual`), que solo se quitan con `remove_manual: true` y
entonces salen en `remove`. Es **un solo cambio**, que se deshace de una vez con `rollback`. Lo que no se pueda poner no frena lo demás: sale en `skipped`, con el motivo; una tienda que no contesta
sí lo para todo (`503`). Una versión fijada que no sirve en este servidor se cambia por la mejor que sirva, y se avisa. `409` si el conjunto es de mods y el servidor usa plugins, o al revés.

Primero se pide con `dry_run: true`, que devuelve `confirm`; para aplicar ese sello es **obligatorio** (`400` si falta, `409` `plan_changed` si ya no coincide).

**SetPlan**: `{dry_run, mode, install: [{source, id, name, version, size, requested, enabled, icon}], change: [{id, source, name, from, to, channel}], enable: [Present], disable: [Present],
remove: [Present], kept: [Present], manual: [Present], same, skipped: [{name, reason}], warnings: [texto], needs_stop, restart_required, confirm?}`; al aplicar trae también `installed: [ContentItem]`.
`same` es cuántos del conjunto ya están como se pide y `needs_stop`, que hay que apagar el servidor antes (con él encendido solo se puede añadir). Tras descargar puede quedarse fuera algo cuyo
jar no sirve, o quedarse algo que hacía falta: se dice en `warnings`.

**Archivo de perfil** (`<nombre>.colmena.json`, hasta 256 KB): solo la lista, sin jar, rutas, cuentas ni nada del equipo.
```json
{"format": "colmena-profile", "version": 1, "name": "Técnico", "software": "fabric", "mc_version": "26.3",
 "items": [{"source": "modrinth", "id": "gvQqBUqZ", "version_id": "XQJjwOzZ", "enabled": true}]}
```
`version_id` falta si no hay versión fijada. Al importar no se admiten otros campos ni otra `version`, y los identificadores y topes son los de la API.

**Import** (vista previa de `sets/import`): `{format: "colmena"|"mrpack", name, software, mc_version, items: [ModSet.items], left_out: [{source, name, reason}]}`. `reason` es `missing`
(no existe en la tienda), `incompatible`, `version` (la versión fijada no existe o es de otra cosa), `store` (tienda no disponible aquí), `client` (solo para el juego) o
`unknown` (Modrinth no reconoce el archivo). De un `.mrpack` (hasta 128 MB) **solo se lee `modrinth.index.json`**: cada mod se reconoce por su SHA-512 y se fija su versión; las
direcciones que traiga nunca se descargan, y los jar metidos en `overrides/` no entran. Para crear el perfil se manda `items` a `POST /api/minecraft/sets`, que vuelve a validarlo y
aplica el tope de 50. Comparte el tope de consultas a las tiendas.

**ModpackPreview**:
```json
{"token": "k3f9x2m7qat8d2k5w9xz", "format": "modrinth", "name": "Vanilla Fabric", "version": "vf_26.3", "software": "fabric", "mc_version": "26.3", "loader_version": "0.19.5",
 "files": 13, "size": 24117248, "client_only": 6, "recommended_ram_mb": 4096, "ignored": ["ops.json"], "warnings": [], "manual": [], "server_pack": false,
 "mods": [{"name": "Chipped", "file": "chipped-3.0.7.jar", "group": "both"}, {"name": "Freecam", "file": "freecam-1.2.1.jar", "group": "client", "why": "store"},
          {"name": "Athena", "file": "athena-3.1.2.jar", "group": "unknown", "why": "undecided", "by": ["Chipped"]}],
 "scripts": [{"path": "start.sh", "size": 120, "text": "#!/bin/sh\n...", "truncated": false, "keepable": true}]}
```
- `format`: `modrinth` (`.mrpack`), `curseforge` (`manifest.json`; necesita la clave) o `files` (paquete de servidor). En el último, `software` puede
  venir vacío: entonces hay que mandar `software`, `mc_version` y, si se quiere, `loader_version` al instalar.
- **`mods` dice de qué lado es cada mod** (`group`): `both` (cliente y servidor), `server`, `client` (**no se instala** ni se pide a mano) o `unknown` (nadie lo dice: se instala).
  Se decide con lo mismo que la revisión: lo que dice el pack (`why: "pack"`), la tienda (`store`, por su etiqueta o por la huella del archivo), el propio jar (`file`) o los
  problemas conocidos (`known`). Uno que parece de cliente se queda si otro que se queda lo necesita **en el servidor** (`needed`, con `by`); si solo se sabe que lo pide, sin el
  jar delante, sale `undecided`. **Al instalar se vuelve a mirar con los jar ya descargados**, que dicen en qué lado hace falta cada dependencia: puede quedar fuera alguno más
  que en la vista previa. Lo que se dejó fuera queda en `left_out` de `GET …/content`. `client_only` es cuántos hay en `client`; `files` y `size` ya no los cuentan.
- `server_pack: true`: en CurseForge, si la versión publica un paquete para servidores, se usa ese (el cargador y las versiones salen del pack normal). Si no se puede usar,
  se sigue con el normal y se dice en `warnings`.
- **`scripts` son los programas y guiones que trae el pack. No se instalan** salvo los que se pongan en `keep_scripts`; enseña su contenido y pide una
  confirmación aparte. Solo se admiten los `keepable`: textos que se enseñan enteros (hasta 20 KB). Colmena no los ejecuta nunca, tampoco los confirmados.
- `ignored` son archivos que un pack no puede traer: operadores, lista blanca, vetos, el propio servidor y lo de Colmena. De `server.properties` solo se toman
  los ajustes del mundo (vista, semilla, tipo de mundo…), nunca los de red, acceso ni administración.
- `token` vale dos horas y se guardan los 5 últimos.
- `confirm` es el sello del pack (cambia si cambia cualquier archivo, guion o dato). `install` acepta ese `confirm` (opcional): si el pack ya no es el que se vio
  (p. ej. la tienda publicó otra versión entre la vista previa y la instalación) responde `409` `plan_changed` con `field: "confirm"` y no crea la instancia.
  Queda en la auditoría como `modpack.install` fallida. Sin `confirm` se instala como siempre.

`install` acepta `{token}` o `{source, id, version_id?}` y además `name?`, `variables` (con `eula_accepted: true` obligatorio), `ports?`, `limits?`, `restart?`,
`autostart?`, `tags?` y `timezone?`, como `POST /api/instances`; `software`, `mc_version` y `loader_version` los pone el pack. La tarea `modpack.install` espera a que se
instale el servidor y luego pone el pack; su `message` final resume lo hecho. Si falla, la instancia queda con el servidor y sin el pack: bórrala y repite.

## Guía para armar un servidor («Ayúdame a armarlo»)

Unas preguntas cortas y Colmena propone el servidor con recetas propias; lo que existe, qué versión sirve y qué más hace falta lo dice Modrinth.

| Ruta | Rol | Área | Respuesta |
|---|---|---|---|
| `GET /api/minecraft/guide` | viewer | global | `200` `{questions:[Step]}` |
| `POST /api/minecraft/plans` | viewer | global | `201` Draft |
| `GET /api/minecraft/plans/{plan}` | viewer | global | `200` Draft (solo quien lo pidió) |
| `POST /api/minecraft/plans/{plan}/create` | viewer | global | `202` `{instance, task\|null}` |

`Step` = `{key, label, type:"choice"|"number"|"text", options?:[{value, label, detail?}], min?, max?}`; las claves son los campos de `POST …/plans`:
`{kind:""|"vanilla"|"plugins"|"mods", style:""|"survival"|"creative"|"minigames"|"technical"|"adventure", players, mc_version}`. Todos son opcionales.

`Draft` = `{id, kind, software, software_name, mc_version, java_major, ram_mb, players, max_players, difficulty, gamemode, items:[DraftItem], dropped:[{name, reason}], notes:[texto], summary, expires_at}`.
`DraftItem` es un plugin o mod (`{source, id, version_id?, name, version, summary?, author?, url?, downloads?, needs?}`) con `{requested, why}`; `requested:false` es una dependencia. Todo está comprobado para `software` y `mc_version`;
lo que no sirve sale en `dropped`. Los borradores viven en memoria 2 horas y solo los ve quien los pidió.

`POST …/plans/{plan}/create`: `{name, eula_accepted:true, items?:[id], ram_mb?, port?}`. `items` son los ids que se quedan (sin él, todos los pedidos; `[]`, ninguno); las dependencias van solas. Crea la instancia y, si hay algo que instalar, sigue en la tarea
`minecraft.plan`: lo que falle no deshace lo demás y se cuenta en su `message`. `eula_accepted` lo marca la persona: `400` sin él. En la auditoría queda como `minecraft.plan` y `minecraft.plan.build`.

## Acceso y túnel: portería, solicitudes y relay (M6)

Quién puede entrar a un servidor de Minecraft Java y cómo llega desde Internet sin abrir puertos. Las rutas de una instancia dan `404` si no es de Minecraft.

| Ruta | Rol | Área | Cuerpo → respuesta |
|---|---|---|---|
| `GET /api/instances/{id}/access` | viewer | players | → **Access** |
| `PUT /api/instances/{id}/access` | dueño | players | `{"mode": "open"\|"whitelist"\|"gate", "real_ip"?: bool}` → **Access**. `409` mientras se instala. Sin `real_ip` se queda como estaba; `true` da `400` con `field: "real_ip"` si el modo no es `gate` y `409` si el software no lo admite |
| `PUT /api/instances/{id}/access/wake` | dueño | power | `{"on": bool, "idle_minutes"?: 0..1440}` → **Access**, con `wake: {"on", "idle_minutes"}`. Encender cuando alguien intenta entrar; 15 min sin jugadores apagan por defecto, 0 no apaga |
| `GET /api/instances/{id}/access/requests` | viewer | players | → `{"requests": [Request]}`, la última primero |
| `POST /api/instances/{id}/access/requests/{request}/approve` | operator | players | → `{"requests": [...]}` ya sin ella. `404` si ya no existe |
| `POST /api/instances/{id}/access/requests/{request}/reject` | operator | players | igual |
| `GET /api/instances/{id}/access/allowed` | viewer | players | → `{"allowed": [Allowed], "denied": [{"name", "ip", "at"}]}` |
| `DELETE /api/instances/{id}/access/allowed/{name}` | operator | players | → `204`. Si está jugando, sale en ese momento |
| `DELETE /api/instances/{id}/access/denied/{name}` | operator | players | → `204`. Olvida el rechazo: podrá volver a pedir entrada |
| `GET /api/instances/{id}/access/sessions?limit=50` | viewer | players | → `{"sessions": [Session]}`, la última primero; `limit` de 1 a 500 |
| `POST /api/instances/{id}/access/invites` | operator | players | `{"label"?, "hours"?}` → `201` **Invite**. De 1 hora a 30 días (por defecto, 7 días); máximo 20 sin usar |
| `PUT /api/instances/{id}/tunnel` | dueño | players | `{"enabled": bool, "name"?}` → **Published**. Sin `name` conserva el que tenía |
| `GET /api/tunnel` | dueña del equipo | global | → **Tunnel** |
| `POST /api/tunnel` | dueña del equipo | global | `{"code": "colmena-..."}` → **Tunnel**. `400` con `field: "code"` si no vale; `503` si el relay no contesta; `409` si ya hay uno |
| `PUT /api/tunnel` | dueña del equipo | global | `{"paused": bool}` → **Tunnel** |
| `DELETE /api/tunnel` | dueña del equipo | global | → `204`. Olvida el relay |

**Modos** (`mode`):
- `open`: entra cualquiera con la dirección. Es como funcionaba siempre.
- `whitelist`: la lista blanca del propio Minecraft (`white-list` en `server.properties`).
- `gate`: la **portería**. Colmena abre el puerto de los jugadores y el servidor escucha solo en `127.0.0.1`, en otro puerto. Entra quien tenga aprobada
  **la pareja de nombre y dirección**; los demás ven «Servidor privado», se les despide con un mensaje que es igual para todos y queda su solicitud.

Cambiar el modo con el servidor en marcha se guarda, pero vale al reiniciarlo: hasta entonces `restart_required` es `true`. Al elegir `gate` se apaga la lista
blanca de Minecraft.

**IP real** (`real_ip`): con `gate`, el juego ve a todos como `127.0.0.1` salvo que se pida pasarle la dirección real. Lo admiten Paper, Purpur y Folia desde Minecraft 1.19 (`real_ip_supported`); si es `false`, no lo ofrezcas. Al
encender el servidor, Colmena pone `proxies.proxy-protocol: true` en `config/paper-global.yml` y manda delante de cada conexión una cabecera PROXY v2; al quitarlo, o al dejar la portería, lo devuelve a `false`. También vale al reiniciar.

**Access:**
```json
{"mode": "gate", "restart_required": false, "offline_mode": false, "real_ip": false, "real_ip_supported": true, "port": 25565, "pending": 1, "allowed": 4, "inside": 2,
 "invites": [{"id": "k3m9x2ab7q", "label": "Para Ana", "expires_at": "2026-12-31T12:00:00Z"}],
 "tunnel": {"enabled": true, "name": "amigos", "address": "amigos.juegos.ejemplo.com", "open": true, "phase": "connected", "error": ""},
 "warnings": ["Para el juego, quien pasa por Colmena viene de 127.0.0.1: ..."]}
```
`inside` son los que están pasando por la portería o por el túnel ahora. `warnings` son avisos para enseñar tal cual, según la combinación elegida. **Con
`offline_mode: true` el nombre se puede falsificar y lo que de verdad decide es la dirección.**

**Request:**
```json
{"id": "p4v8n1c6zt", "name": "Ana", "ip": "203.0.113.7", "via": "tunnel", "at": "2026-12-24T15:00:00Z", "last_at": "2026-12-24T15:04:00Z",
 "attempts": 2, "name_known": false, "invited": true, "invite": "Para Ana"}
```
- `ip` es la dirección o, en IPv6, la red de su casa (`2001:db8:1:2::/64`). Un *viewer* la recibe recortada (`203.0.113.x`). `via` es `direct` o `tunnel`.
- `name_known: true` avisa de que ese nombre **ya está aprobado desde otra dirección**: puede ser el mismo amigo desde otro sitio o alguien que se hace pasar por él.
  Pide confirmación antes de aprobar.
- Como mucho hay 30 pendientes y 3 por dirección; si se llenan, se olvida la más vieja de quien más tiene. Las que traen invitación no se olvidan.

**Allowed:** `{"name", "addresses": [ip], "approved_by", "since", "online"}`. Cada nombre conserva sus 5 últimas direcciones.
**Session:** `{"name", "ip", "via", "started_at", "ended_at", "online"}`. Solo las de 10 segundos o más; `ended_at` es `null` mientras sigue dentro (`online`) o si
Colmena se cerró de golpe. Se guardan 90 días, con un máximo de 1000 por instancia.

**Invite:** `{"id", "label", "expires_at", "code", "address"}`. El código sirve **una vez y no aprueba a nadie**: solo hace que la solicitud llegue marcada con `invited` y
su `label`. Viaja delante de la dirección (`address` ya viene lista: `k7f3q2ztab.amigos.juegos.ejemplo.com`), así que necesita el túnel o un dominio propio con comodín;
si no, `address` es `null`. `code` solo se ve aquí: se guarda su huella.

**Published:** el objeto `tunnel` de **Access**. `name` son de 3 a 32 letras minúsculas, números o guiones, y no se repite entre instancias. `address` es lo que escriben los amigos, `null` sin
relay. `open` dice si ahora mismo se llega por ahí; si el relay no lo admite (por ejemplo, el nombre es de otra persona), `error` lo explica.

**Tunnel** (`phase`: `off` sin relay | `paused` | `connecting` | `connected`):
```json
{"phase": "connected", "relay": "relay.juegos.ejemplo.com:7443", "domain": "juegos.ejemplo.com", "account": "k7m2p9qa", "max_tunnels": 3,
 "since": "2026-12-24T15:00:00Z", "latency_ms": 38, "players": 2, "bytes_in": 120400, "bytes_out": 9120000, "error": ""}
```
El relay lo instala cada quien ([RELAY.md](RELAY.md)); su código de emparejamiento sale de `colmena-relay code create`. La credencial se guarda cifrada y no se
devuelve nunca. Emparejar puede tardar hasta 30 segundos.

**Aviso en vivo.** Cuando llega una solicitud nueva, el WebSocket de la consola de la instancia manda
`{"type": "access", "access": {"request": "p4v8n1c6zt", "name": "Ana", "invited": true, "pending": 2}}` (sin la dirección). Los reintentos no avisan.

Auditoría: `access.mode`, `access.wake`, `access.approve`, `access.reject`, `access.revoke`, `access.forgive`, `access.invite`, `tunnel.pair`, `tunnel.pause`, `tunnel.unpair` y `tunnel.publish`. Los códigos no se anotan.

## Mundos, comprobación previa, reinicio con aviso e invitaciones (M7a)

Las rutas dan `404` si la instancia no es de Minecraft.

| Ruta | Rol | Área | Cuerpo → respuesta |
|---|---|---|---|
| `GET /api/instances/{id}/minecraft/map` | viewer | view | → PNG de 512×288: mapa cenital del mundo en torno al punto de aparición. `404` si aún no hay; la petición lo manda dibujar en segundo plano. Se rehace con el servidor apagado o tras una copia |
| `GET /api/instances/{id}/minecraft/worlds` | viewer | files | → **Worlds** |
| `GET /api/instances/{id}/minecraft/items` | viewer | view | → `{"state": "loading"\|"ready"\|"unavailable", "version", "items": [{"id","es","en"}]}`. Los nombres salen de los archivos de idioma de Mojang de esa versión (desde 1.13), que se bajan la primera vez |
| `GET /api/instances/{id}/minecraft/icon` | viewer | view | → `server-icon.png`; `404` si no hay |
| `PUT /api/instances/{id}/minecraft/icon` | operator | files | Cuerpo: la imagen (PNG, JPG o GIF, hasta 5 MB y 4096 px de lado) → `204`. Se guarda como PNG de 64×64 |
| `DELETE /api/instances/{id}/minecraft/icon` | operator | files | → `204` |
| `GET /api/instances/{id}/cover` | viewer | view | → portada propia (PNG de 640×360); `404` si usa la del mapa |
| `PUT /api/instances/{id}/cover` | dueño | view | Cuerpo: la imagen (mismos límites que el icono) → `204` |
| `DELETE /api/instances/{id}/cover` | dueño | view | → `204`: vuelve a la del mapa |
| `POST /api/instances/{id}/minecraft/worlds/reset` | dueño | files | `{"name", "dimension"?, "seed"?, "drop_datapacks"?}` → `200` **ChangedWorlds** |
| `POST /api/instances/{id}/minecraft/worlds/upload?name=&replace=&activate=` | dueño | files | `multipart/form-data` con un archivo en `file` → `201` **ChangedWorlds** |
| `PUT /api/instances/{id}/minecraft/worlds/seed` | operator | files | `{"seed": "123"}` → `{"next_seed"}`. Vacía, una al azar. Solo cuenta para el próximo mundo nuevo |
| `GET /api/instances/{id}/minecraft/worlds/{world}/download` | operator | files | → un zip con el mundo entero, que se puede volver a subir. Con el servidor encendido, el juego deja de guardar mientras se lee |
| `POST /api/instances/{id}/minecraft/worlds/{world}/datapacks?replace=` | operator con permiso | files | `multipart/form-data` con un `.zip` en `file` → `201` **Datapack** más `restart_required` |
| `DELETE /api/instances/{id}/minecraft/worlds/{world}/datapacks/{pack}` | operator con permiso | files | → `204`. Va a la papelera de la instancia. `pack` es su `file` |
| `GET /api/instances/{id}/minecraft/restart` | viewer | view | → `{"operation": Operation\|null}`: la que está en marcha o la última |
| `POST /api/instances/{id}/minecraft/restart` | operator (dueño con `update`) | power | **RestartOptions**, o al menos `{}` → `202` `{"operation"}` |
| `DELETE /api/instances/{id}/minecraft/restart` | operator | power | → `200` `{"operation"}` cancelada. `409` si ya se está apagando y `404` si no hay ninguna |
| `PUT /api/instances/{id}/minecraft/playit` | dueño | players | `{"address"}` → `200` Access. Guarda la dirección que dio Playit.gg (`nombre` o IPv4, con puerto opcional); vacía, la borra. Access y el `address` del overview traen además `tailscale`, `playit` y, en el overview, `tunnel` |
| `GET /api/instances/{id}/minecraft/invite` | viewer | players | → **InviteCard** sin código |
| `POST /api/instances/{id}/minecraft/invite` | operator | players | `{"label"?, "hours"?}` → `201` **InviteCard** con un código recién creado. `409` sin portería o sin túnel |

### Mundos
**Worlds:**
```json
{"worlds": [{"name": "world", "active": true, "exists": true, "size_bytes": 6658840, "modified_at": "2026-12-24T21:30:15Z", "seed": "8814322181051392434",
   "mc_version": "1.21.11", "folders": ["world", "world_nether", "world_the_end"],
   "dimensions": [{"id": "overworld", "size_bytes": 2255326}, {"id": "nether", "size_bytes": 2201729}, {"id": "end", "size_bytes": 2201785}],
   "datapacks": ["saludo.zip"],
   "packs": [{"file": "saludo.zip", "folder": false, "description": "Saluda al cargar", "format": 94, "size_bytes": 586, "enabled": true}]}],
 "next_seed": ""}
```
- El primero es el que abre el servidor (`active`). `exists: false` es que aún no se ha creado: lo hará al encenderse. `seed` y `mc_version` faltan si no se pueden leer; `modified_at` puede ser `null`.
- `dimensions[].id`: `overworld`, `nether`, `end` o, las de los mods, `espacio:nombre`. Los tamaños se recuerdan hasta un minuto.
- `packs[].enabled` falta si el servidor todavía no conoce el paquete, y `problem` explica por qué no lo cargará. `datapacks` son solo los nombres. Un mundo con una carpeta o enlace dañado trae también su propio `problem` sin impedir listar ni gestionar los demás.

**Reiniciar y subir** necesitan el servidor **apagado** (`409`), lo reservan mientras dura y hacen antes **una copia de la instancia entera** (`reason: "pre_world"`, sin las exclusiones del usuario); si la
copia falla no se toca nada. Responden al terminar, que puede tardar minutos: enseña el avance con la tarea (`world.reset` o `world.upload`) y no pongas un plazo corto.

**ChangedWorlds** es **Worlds** más `backup` (el id de esa copia, con la que se vuelve atrás) y `notes` (avisos para enseñar).
- **Reiniciar**: `name` es la confirmación. Tiene que ser el nombre exacto del mundo, escrito por la persona. `dimension` borra solo esa parte (cualquier `id` menos `overworld`). `seed` elige la del mundo nuevo;
  sin ella vale `next_seed`. Los paquetes de datos se conservan para el mundo nuevo salvo `drop_datapacks: true`. Reiniciar solo el End no revive al dragón en versiones anteriores a 26.
- **Subir**: `.zip`, `.tar.gz` o `.tar.zst`, hasta el máximo de subida. El mundo puede venir suelto, dentro de una carpeta o con las tres de Paper. Sin `name` sustituye al que usa el servidor, y si ya existe hay que
  repetir con `replace=true` (`409`, `field: "replace"`). Con `activate=false` se guarda al lado sin abrirlo. Se rechaza lo que no traiga un `level.dat` válido, traiga varios mundos o sea de un Minecraft más nuevo que el servidor.
- **Bajar** también exige el servidor apagado; si se enciende a mitad, la descarga se corta.
- **Datapack**: `.zip` de hasta 128 MB con `pack.mcmeta` en su raíz. Los espacios del nombre pasan a `_`. Se puede poner con el servidor encendido: vale al reiniciar. En Windows, uno que el servidor tenga abierto no se
  puede cambiar ni quitar sin apagarlo (`409`).

### Comprobación previa ampliada
Cada **Check** lleva además `fixes`: acciones del catálogo con su `command` exacto, con la misma forma que en los incidentes. Se aplican con `POST …/minecraft/actions/run`. Hay cuatro que solo salen aquí y no en `GET …/actions`:
`online_mode_on`, `whitelist_property_off`, `allow_proxies` y `drop_unread_settings`.

`id` nuevos, que solo salen si proceden: `world` (el mundo es de un Minecraft más nuevo), `settings` (ajustes que esta versión ya no lee) y `access` (publicado en Internet sin filtro). `reach` sale siempre en `POST …/preflight` y
nunca en `overview`: dice hasta dónde se sabe que se llega. **Es informativo**: mira si el servidor contesta en la dirección de red de este equipo y cómo está el túnel. No pregunta a ningún servicio externo cuál es la dirección pública y
lo dice («reenviar ese puerto en el router… no puede comprobarlo»). `ram` pasa a `bad` si queda libre menos de la mitad de lo que hace falta.

### TPS y MSPT
`overview.health` lleva `tps` y `mspt` cuando se saben. Colmena se lo pregunta al propio servidor por su consola (`tps` y `mspt` en Paper y Purpur; `tick query` en los demás desde 1.20.3) solo mientras alguien pide el
resumen y como mucho una vez por minuto; ni la orden ni la respuesta salen en la consola de Colmena (sí en `logs/latest.log`). Faltan recién encendido, apagado, en Folia y en versiones que no lo dicen.

### Reinicio con aviso
**RestartOptions**, todos opcionales:
```json
{"action": "restart", "mode": "countdown", "seconds": 60, "always_count": false}
{"action": "stop", "mode": "when_empty", "max_wait_s": 3600, "on_timeout": "force", "seconds": 60}
```
- `action`: `restart` | `stop` | `update` (`400` si este Colmena no sabe actualizar por aquí). `mode`: `countdown` avisa en el chat y lo hace al acabar la cuenta (`seconds`, 5 a 3600); `when_empty` espera a que no quede nadie
  (`max_wait_s`, 60 a 86400) y, si no se vacía, empieza la cuenta (`force`) o lo deja (`cancel`).
- Los avisos son fijos («El servidor se reinicia en 30 segundos») y salen por el comando `say` de la plantilla. Si no hay nadie, no se espera, salvo `always_count: true`.
- Necesita el servidor encendido (`409`) y solo hay una operación a la vez por instancia. Cerrar Colmena la olvida.

**Operation:**
```json
{"action": "restart", "mode": "countdown", "phase": "countdown", "until": "2026-12-24T21:47:18Z", "players": 2, "error": "", "user": "ana",
 "started_at": "2026-12-24T21:47:06Z", "finished_at": null}
```
`phase`: `waiting` | `countdown` | `stopping` | `updating` | `starting` y, al acabar, `done` | `failed` | `canceled`. Solo se cancela en las dos primeras. `until` es cuándo acaba la cuenta o la espera. Cada cambio llega por el WebSocket de
la consola como `{"type": "restart", "restart": Operation}`.

En las tareas programadas es el paso `{"action": "smart_restart", "restart": RestartOptions}` (sin `update`). Con el servidor apagado, `restart` lo enciende. Si una persona lo cancela, no se reintenta.

### Ficha para invitar
**InviteCard:**
```json
{"name": "Supervivencia", "edition": "java", "software": "paper", "mc_version": "1.21.11", "address": "k7f3q2ztab.amigos.juegos.ejemplo.com", "scope": "internet",
 "local_address": "192.168.1.20", "mode": "gate", "offline_mode": false, "invite": {"id": "k3m9x2ab7q", "label": "Para Ana", "expires_at": "2026-12-31T12:00:00Z", "code": "k7f3q2ztab"},
 "steps": ["Abre Minecraft Java Edition 1.21.11 y entra en Multijugador.", "..."], "text": "Te invito a mi servidor de Minecraft «Supervivencia»...", "warnings": []}
```
`address` es la que se comparte (sirve para el QR) y `scope`, desde dónde vale: `internet` (túnel) o `local` (la misma red). `text` está listo para pegar en un chat. `warnings` son para quien invita: no se comparten. `mods` es el cargador que
tienen que instalar los jugadores, si hace falta. `invite` solo viene en la respuesta del `POST`; el código no aprueba a nadie (ver «Acceso y túnel»).

Auditoría: `world.reset`, `world.upload`, `world.download`, `world.seed`, `world.datapack_add`, `world.datapack_remove`, `minecraft.restart`, `minecraft.restart_cancel`, `minecraft.restart_end` y `access.invite`.

## Actualizaciones seguras, instancias de prueba, recetas y rendimiento (M7b)

Las rutas por instancia dan `404` si la instancia no es de Minecraft. Las acciones que ejecutan cambios comparten `howInput` (`dry_run`, `auto_revert`, `accept` con IDs de riesgos confirmados, máx. 20); con `dry_run: true` devuelven `200` con la vista previa sin tocar el servidor.

| Ruta | Rol | Área | Cuerpo → respuesta |
|---|---|---|---|
| `GET /api/instances/{id}/minecraft/updates` | viewer | files | → `{"current", "updates"}` |
| `POST /api/instances/{id}/minecraft/updates` | operator con permiso (dueño si `kind` ≠ `content`) | files | `{"kind", "ids"?, "mc_version"?, "loader_version"?, "remove_incompatible"?, "token"?, "source"?, "id"?, "version_id"?, "confirm"?, "dry_run"?, "auto_revert"?, "accept"?}` → `200` vista previa o `202` `{"update", "task"}` |
| `GET /api/instances/{id}/minecraft/updates/{update}` | viewer | files | → `200` detalle de la actualización |
| `POST /api/instances/{id}/minecraft/updates/{update}/revert` | dueño | files | → `202` tarea para deshacer la actualización |
| `GET /api/instances/{id}/minecraft/staging` | viewer | files | → `{"copies", "copy_of", "max"}` |
| `POST /api/instances/{id}/minecraft/staging` | dueño | files | `{"name", "port"?, "network"?}` → `202` `{"copy", "task"}` (cabecera `Location`) |
| `POST /api/instances/{id}/minecraft/staging/{copy}/promote` | dueño | files | `{"world"?, "dry_run"?, "auto_revert"?, "accept"?}` → `200` vista previa o `202` `{"update", "task"}` |
| `DELETE /api/instances/{id}/minecraft/staging/{copy}` | dueño | files | → `204` descarta y borra la copia de prueba |
| `GET /api/minecraft/recipes?software=` | viewer | global | → `200` recetas filtrables por `software` |
| `POST /api/instances/{id}/minecraft/recipes/{recipe}/preview` | operator con permiso | files | `{"items"?}` → `200` vista previa resuelta contra Modrinth |
| `POST /api/instances/{id}/minecraft/recipes/{recipe}/apply` | operator con permiso | files | `{"items"?, "confirm", "auto_revert"?, "accept"?}` → `202` `{"update", "task"}` |
| `GET /api/instances/{id}/minecraft/performance` | viewer | view | → `200` estado de rendimiento y spark |
| `POST /api/instances/{id}/minecraft/performance/install` | operator con permiso | files | `{"dry_run"?, "auto_revert"?, "accept"?}` → `200` vista previa o `202` `{"update", "task"}` |
| `POST /api/instances/{id}/minecraft/performance/profile` | operator | console | `{"seconds"?, "share"?, "accept_upload"?}` → `202` tarea de perfilado |

La vista previa de las acciones con `dry_run` trae también `confirm`, el sello del plan. En `POST …/updates` con `kind` `content` o `modpack`, mandar ese `confirm` al aplicar
comprueba que el plan no cambió: si cambió, `409` `plan_changed` con `field: "confirm"` (queda como `minecraft.update.start` fallida en la auditoría). Es **opcional**: sin él se aplica sin comprobar.
El sello no cuenta los riesgos (como quién esté jugando), solo lo que se cambia.

Errores específicos (`409`): `risks_not_accepted` (faltan IDs en `accept`; incluye `risks` en el objeto `error`), `plan_changed` (la receta cambió desde la vista previa, requiere volver a confirmar con `confirm`) y `upload_notice` (falta `accept_upload: true` para subir el perfil). Al arrancar, Colmena recupera operaciones de `staging` y `updates` que un corte dejó a medias.

Auditoría: `minecraft.update.start`, `minecraft.update.revert_start`, `minecraft.staging.start` y `minecraft.staging.discard`.

## Texturas originales de Minecraft

Apagadas por defecto. Al activarlas, el servidor baja de Mojang el `client.jar` oficial, comprueba su SHA-1 y saca solo las
texturas que usa a la carpeta de datos.

| Ruta | Rol | Área | Respuesta |
|---|---|---|---|
| `GET /api/textures` | viewer | global | → `{"state": "off"\|"downloading"\|"ready", "version"?, "error"?}` |
| `GET /api/textures/{name}` | viewer | global | → PNG de una textura descargada. `404` si no está |
| `PUT /api/settings/textures` | dueña del equipo | global | `{"enabled": true, "accept_eula": true}` las descarga en segundo plano; `{"enabled": false}` las borra → el mismo estado |
