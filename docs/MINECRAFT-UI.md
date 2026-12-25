# Interfaz de Minecraft: contrato con la API (fase M3)

Lo que la interfaz (`web/`) espera del servidor para las instancias de la plantilla `minecraft-java`. Los endpoints de M1 son
firmes y **ya se probaron contra el ejecutable real** (ver «Qué difería de la maqueta»); el resto es una **propuesta** que simula la maqueta (`VITE_MOCK=1`,
`web/src/lib/minecraft/mock.ts`) para que las fases M2, M4, M5 y M6 la implementen con las mismas formas. El cliente
(`web/src/lib/minecraft/client.ts`) lee con tolerancia: una lista puede venir suelta o dentro de un objeto con la clave indicada.

Reglas generales: errores con la forma de `docs/API.md` (`{"error":{"code","message","field"}}`); permisos como en el resto de la API
(`viewer` lee, `operator` ejecuta y cambia ajustes, `admin` crea y reinicia mundos). **Un `404` o `501` en una ruta marcada «llega pronto»
hace que la pantalla enseñe «Llega pronto» en vez de un error**: así el modo real es honesto mientras el backend no la tenga.

## Firme (M1)
| Método y ruta | Respuesta |
|---|---|
| `GET /api/minecraft/software` | `[{id, kind:"vanilla"\|"plugins"\|"mods", name, description, loader?, experimental}]` |
| `GET /api/minecraft/versions?software=` | `{versions:[{id, stable, java_major, released_at}], cached_at, offline}`. El orden es el del servidor (más nueva primero). |
| `POST /api/instances` con `template:"minecraft-java"` | La interfaz manda `variables` (no `vars`: así se llama en `docs/API.md` y en la plantilla): `software`, `mc_version`, `eula_accepted`, `motd`, `max_players`, `difficulty`, `gamemode`, `online_mode`, `ram_mb`, `jvm_profile`, más `ports:{game}`, `limits:{ram_mb}`, `restart`, `tags`. **`eula_accepted` solo sale a `true` si la persona marcó la casilla.** |
| `GET /api/instances/{id}/minecraft/overview` | `{world:{name,size_bytes,seed?,difficulty,gamemode}, address:{java}, health:{ram_mb,ram_max_mb,tps?,mspt?}, last_backup_at, preflight:[{id,state:"ok"\|"warn"\|"bad",title,detail,fix?}], software:{id,mc_version,build}}` |
| `GET /api/instances/{id}/minecraft/properties` | `{properties:{clave:"valor"}, settings:[{key,label,description,group:"simple"\|"advanced",type,default,min?,max?,options?,secret?,set?,locked?}], restart_required}`. Los valores son texto, como en el archivo. **Con servidor real manda `settings`**: la interfaz muestra exactamente esos ajustes (los de la versión instalada, con su texto, límites y motivo de bloqueo). La maqueta no trae `settings` y la interfaz usa su catálogo propio (`properties.ts`, sin `pvp` desde 1.21.9). |
| `PUT /api/instances/{id}/minecraft/properties` | Cuerpo `{properties:{…}}` con **solo las claves cambiadas**. Respuesta `{properties, settings, restart_required:[claves]}`. Un ajuste que esa versión no tiene o un valor no válido da `400` con `field: "properties.<clave>"`; la interfaz pone el motivo junto a ese ajuste. La interfaz nunca cambia `server-port`, `server-ip`, `enable-rcon` ni `rcon.*` (las gestiona Colmena). |
| `POST /api/instances/{id}/minecraft/preflight` | El arreglo suelto `[{id,state,title,detail,fix?}]` (la interfaz acepta también `{preflight:[…]}`). |

### Notas de la plantilla
La plantilla `minecraft-java` no declara las variables `network`, `access` ni `modpack`; por eso el asistente de creación **no las manda**:
la elección «casa / túnel / solo LAN» queda en la pantalla y se guardará con el acceso (M6), y los modpacks (M2) tienen su propio
camino. Si la plantilla las añade, basta quitar la excepción en `buildCreateBody` (`web/src/lib/minecraft/create.ts`).

**`limits.ram_mb` se manda a `0`**: la memoria del juego es `variables.ram_mb`. Con un límite igual, el juego recibiría solo un 80 %.

**Lista blanca (paso «Quién entra» del asistente).** Desde Minecraft 26.3 `white-list` viene encendida y vacía: en un servidor nuevo no
entra nadie. El asistente pregunta con tres opciones: «Cualquiera con la dirección» (recomendada si el servidor es solo de casa, con
`online-mode` activado), «Solo gente aprobada (lista blanca)» (recomendada si se abre a internet) y «Aprobar a mano cada entrada»
(portería; ya se puede, ver «Acceso y túnel»). **La plantilla no tiene variable para esto**, así que la interfaz no inventa una:
cuando la instalación termina hace `PUT …/minecraft/properties` con `{"white-list":"true"|"false"}` (`accessProperties` en `create.ts`).
Si falla, el Resumen sigue avisando con la comprobación previa `whitelist` («Todavía no puede entrar nadie»). **Para M4:** conviene
añadir a la plantilla una variable booleana (p. ej. `whitelist`, por defecto `false`) que escriba `white-list` al crear, para que la
elección sobreviva aunque la persona cierre la página antes de que termine la instalación; entonces se quita el `PUT` posterior.

## Propuesta
### Tienda de plugins, mods y modpacks (M2) — implementado; contrato completo en `docs/API.md` (sección «Contenido de Minecraft»)
Las rutas y formas que proponía la interfaz se respetaron. Los campos de más se pueden ignorar.

| Método y ruta | Forma |
|---|---|
| `GET /api/minecraft/content/sources` | `[{id, name, available, needs_key, key_set, kinds}]`. CurseForge sale con `available:false` hasta que un administrador ponga la clave. |
| `GET /api/minecraft/content/search?source=&q=&kind=plugin\|mod&mc_version=&loader=&page=` | `{hits:[ContentHit], total, offline}`. `409 key_missing` si falta la clave de CurseForge. |
| `GET /api/minecraft/content/{source}/{content}?instance=` | Ficha con versiones y `recommended` (la que se instalaría). |
| `GET /api/minecraft/modpacks/search?q=&source=` | `{hits:[{id,source,name,summary,author,url,downloads,loader,mc_version,version,mods}], total, offline}` |
| `GET /api/instances/{id}/content` | `{items:[ContentItem], undo, offline}` |
| `POST /api/instances/{id}/content` | `{source, content_id, version_id?, force?}` → `201 {installed, warnings, optional, restart_required}`. La primera de `installed` es la pedida. |
| `POST /api/instances/{id}/content/update` | `{ids?, dry_run?}` → `{installed, updates, skipped, adds, …}` |
| `DELETE /api/instances/{id}/content/{contentId}?source=&force=` | `204`; `409` si otro lo necesita (repetir con `force=true` tras confirmar). |

**Lo que la interfaz aún no usa y conviene añadir:**
- **Deshacer** (`POST …/content/rollback`): `undo` dice qué se desharía; con él se puede ofrecer «Deshacer» tras cada cambio.
- **Vista previa de «Actualizar todo»** (`dry_run:true`): enseña `updates`, `adds` y `skipped` antes de confirmar.
- **Subir** (`POST …/content/upload`, `multipart/form-data`): para `409 manual_download`, que trae la página en el mensaje. Si responde `409` con
  `field:"replace"`, preguntar y repetir con `?replace=true`.
- **`409 client_only` y `409 wrong_loader`**: enseñar el mensaje; `force:true` solo si la persona insiste.
- **Revisión**: `GET …/content/audit` mira además dentro de cada jar y encuentra más que `auditContent` (archivos dañados, cambiados o en la
  carpeta equivocada, dependencias declaradas en el propio jar, lo que falta de un modpack) y trae `fix` y `action`. Al usar `auditContent`, no avisar de versión si
  `mc_versions` está vacío: significa que no se sabe.
- **Modpacks**: (1) `POST /api/minecraft/modpacks/preview` `{source, id}` o `…/upload` con un archivo; (2) enseñar nombre, versión, cargador, tamaño y, si hay
  `scripts`, su contenido con una casilla por guion **sin marcar** (solo en los `keepable`); (3) `POST …/install` `{token, keep_scripts, name, variables:{eula_accepted:true, ram_mb, …}, ports}` →
  `202 {instance, task}`; (4) seguir la tarea `modpack.install` de la instancia. Si `software` viene vacío, pedir cargador y versión de Minecraft.
  La vista previa trae `mods` por grupos (`both`, `server`, `client`, `unknown`) con su motivo: el último paso los enseña separados, con «Solo cliente, no se instalan» abierto
  (`packmods.ts`, `ModReasons.svelte`). Lo que se dejó fuera (`left_out`) sale plegado en Revisión, y la alerta `client_mod` enlaza a ella con `?tab=contenido&vista=revision`.
- **Clave de CurseForge** en Ajustes (admin): `GET/PUT /api/settings/minecraft/curseforge`. Nunca se devuelve; solo `key_set`.

Las instalaciones responden al terminar y pueden tardar minutos: enseña el avance con las tareas de la instancia (WebSocket) y no pongas un plazo corto a la petición.

### Jugadores y acciones (M4) — implementado; contrato completo en `docs/API.md` (sección «Minecraft: jugadores, acciones y doctor de errores»)
| Método y ruta | Forma |
|---|---|
| `GET /api/instances/{id}/minecraft/players` | `{online:[{name,since\|null}], count:{online,max,source}, ops:[nombre], op_levels:[{name,level}], whitelist:[nombre], whitelist_enabled, banned:[{name,reason,at\|null}], known:[nombre], history:[{name,sessions:[{joined,left?,ended_by?}]}], offline_mode, problems:[archivo]}` |
| `GET /api/instances/{id}/minecraft/actions` | `{actions:[{id,group,title,description,kind,params,danger,admin_only,when,available,why_not?}], prefs:{order,pinned,hidden}}`: el catálogo con cuándo se puede cada acción |
| `POST /api/instances/{id}/minecraft/actions/preview` | Cuerpo `{action, params}`. Respuesta `{action, command, danger, warning?, available, why_not?, admin_only}`; no hace nada |
| `POST /api/instances/{id}/minecraft/actions/run` | Cuerpo `{action, params, command}`. Respuesta `{command, output:[línea]}` |
| `PUT /api/instances/{id}/minecraft/actions/preferences` | Cuerpo `{order, pinned, hidden}` (ids del catálogo); respuesta, lo guardado |

Las acciones son un **catálogo cerrado** que vive en el servidor (`internal/mc/players`) y la interfaz puede pedir con `GET …/actions`: las 15 de
`actions.ts` (`op deop kick ban pardon whitelist_add whitelist_remove gamemode time weather difficulty save say whitelist_toggle stop`) con **los mismos ids y claves de parámetro**,
más `tp {player,target}`, `give {player,item,count}`, `start`, `restart` y las de ajustes (`set_ram`, `set_port`, `accept_eula`, `view_distance`, `reinstall`).
La interfaz manda `action` + `params` y **el comando exacto que mostró**; el servidor lo reconstruye con el mismo catálogo y responde `409 command_mismatch` si no coincide
(en las peligrosas es obligatorio mandarlo; en las demás, opcional), `400` con `field:"params.<clave>"` si un parámetro no vale y `409 conflict` si el servidor no está en la fase de la acción.

**Lo que cambió respecto a la propuesta de la maqueta (la interfaz debe ajustarse):**
- **Los motivos de `kick` y `ban` ya no son texto libre**: `reason` es uno de `Trampas`, `Destrozos`, `Mal comportamiento`, `Spam`, o se omite (en la lista `params[].options` de `GET …/actions`).
  El servidor rechaza con `400` cualquier otro. El único texto libre del catálogo es `say.message`: una línea imprimible de hasta 200 caracteres.
- **Nombres de jugador**: `^\.?[A-Za-z0-9_]{1,16}$` (el punto inicial es de Bedrock con Floodgate), no `{3,16}`. En Bedrock la lista blanca necesita `fwhitelist`, que está **pendiente**; `whitelist_add` con un nombre con punto lo avisa en `warning`.
- `stop` es peligrosa y se confirma con el comando `stop`; `whitelist_toggle` solo es peligrosa al apagarla (`state:"off"`).
- `online[]` no trae `ping_ms`: el servidor no lo da por jugador. `count.source` dice si la cuenta sale del ping del propio servidor o de la consola.
- Los números llegan en `params` como texto o como entero (`count: 16`).

### Alertas del doctor (M4) — implementado
`GET /api/instances/{id}/minecraft/incidents` → `{incidents:[{id, rule, severity:"warn"\|"bad", title, detail, hint?, count, first_at, last_at, source, examples:[línea], fixes:[Fix]}], autorestart:{enabled,max,window_s,attempts,gave_up,last_attempt_at}}`.
Un incidente ya viene agrupado con su `count` (la interfaz sigue agrupando solo las líneas de la consola). Cada `Fix` es una acción del catálogo de arriba con su `command` exacto: la interfaz
la aplica con `POST …/actions/run` mandando ese `command`; el doctor nunca las aplica solo. Descartar: `POST …/incidents/{id}/dismiss` (204). Autoencendido (apagado por defecto): `PUT …/autorestart {enabled}` (admin).

### Asistente (M5) — implementado; contrato completo en `docs/API.md` (sección «Asistente de IA de Minecraft (M5)»)
| Método y ruta | Forma |
|---|---|
| `GET /api/instances/{id}/minecraft/assistant/conversation` | `{messages:[{id, role:"user"\|"assistant", text, at, user?, incident?, proposals?:[Proposal], notices?:[texto], model?, usage?:{input_tokens,output_tokens}, system?}], usage, busy, ready, missing?}` |
| `DELETE …/assistant/conversation` | `204` |
| `POST …/assistant/messages` | `{text, incident?}` (hasta 4000 caracteres) → `{messages:[la pregunta, la respuesta]}` |
| `POST …/assistant/cancel` | `{canceled}` |
| `POST …/assistant/proposals/{id}/apply` | `{command}` → `{message, output:[línea], change?}`. `409 command_mismatch` si el comando no es el de la propuesta. |
| `POST …/assistant/proposals/{id}/dismiss` | `204` |
| `POST /api/instances/{id}/minecraft/incidents/{incidente}/explain?refresh=` | `{text, model?, fixes?:[Fix], notices?}` |
| `GET /api/minecraft/assistant/guide` | `{questions:[{key,label,type:"choice"\|"number"\|"text",options?:[{value,label,detail?}],min?,max?}], ai_ready}` |
| `POST /api/minecraft/assistant/plans` | `{kind?,style?,players?,mc_version?,text?,previous?}` → `201` borrador `{id,software,software_name,mc_version,java_major,ram_mb,players,max_players,difficulty,gamemode,items:[…],dropped:[{name,reason}],modpacks,reply,notes,questions,used_ai,summary,expires_at,…}` |
| `POST /api/minecraft/assistant/plans/{plan}/create` | `{name, eula_accepted:true, items?:[id], ram_mb?, port?}` → `202 {instance, task\|null}` |
| `GET/PUT /api/settings/assistant` | `{enabled,provider,url,model,allow_lan,max_tokens,timeout_s,daily_tokens,key_set,ready,missing?,used_today}`; en `PUT`, además `key` |
| `POST /api/settings/assistant/test` | `{models:[nombre]}` |

`Proposal` = `{id, kind:"action"\|"setting"\|"install"\|"remove"\|"version", title, detail, command, state, action?, params?, key?, value?, content?:{source,id,version_id,name,version,summary?,author?,url?,downloads?,needs?}, danger, admin_only, warning?, available, why_not?}`.

**Lo que cambia respecto a la maqueta (la interfaz debe ajustarse):**
- La conversación está en `…/assistant/conversation`, no en `…/assistant`. `apply` devuelve `{message, output, change?}`, no el mensaje suelto.
- Hay cinco clases de propuesta (`kind`), no solo acciones. La tarjeta enseña `title`, `detail`, el **`command` entero** y `warning`; en `install`, además autor, descargas, dependencias (`needs`) y enlace a la ficha. El botón «Aplicar» manda ese `command`;
  con `danger:true` (siempre en `install`, `remove` y `version`), tras un diálogo que lo repite entero. `available:false` lo deja apagado con `why_not`, y `admin_only` se oculta a un operator.
- **Todo lo que escribe el modelo es texto plano** (`text`, `detail`, `reply`, `why`, `questions`, y `summary` de una tienda): nada de `{@html}`, Markdown con enlaces ni imágenes. Se pueden pintar `**negritas**` y `` `código` `` si se escapan antes.
- **`notices` se enseña siempre**, junto a la respuesta: ahí dice que se descartó una propuesta o que alguien puede estar intentando engañar al asistente.
- Una respuesta tarda de unos segundos a minutos: estado «pensando» con botón «Cancelar» (abortar la petición basta; `…/cancel` sirve si la página se recargó y `busy` es `true`). Sin plazo propio en el `fetch`.
- Con `ready:false`, `missing` dice qué falta; un administrador va a Ajustes. Los errores propios son `409 assistant_off`, `409 canceled` y `429 too_many_requests` (con `Retry-After` cuando se sabe).
- «Explicar con IA» en un aviso llama a `…/explain`; sus `fixes` son los mismos `Fix` del doctor y se aplican con `…/actions/run`. «Preguntar sobre esto» abre el chat y manda `incident`.
- Enseña los tokens (`usage`) y el modelo en pequeño bajo cada respuesta.

**Guía «Ayúdame a armarlo»:** pinta `questions` tal cual llegan; el campo libre `text` solo se usa si `ai_ready` (si no, dilo). El borrador se enseña como tarjetas: servidor y versión, memoria, y cada plugin o mod con casilla (las de `requested:false` van
con quien las necesita y no se pueden quitar solas), `dropped` con su motivo y `notes`. `questions` son dudas del modelo: contestarlas es otro `POST …/plans` con `previous`. Crear pide el nombre y **la casilla del EULA, sin marcar**. Después se sigue la tarea `assistant.plan`
(`GET …/tasks`), que puede acabar bien con algo que no se instaló: está en su `message`. Un borrador caduca a las 2 horas (`404`: volver a pedirlo).

### Acceso y túnel (M6) — implementado; contrato completo en `docs/API.md` (sección «Acceso y túnel»)
| Método y ruta | Forma |
|---|---|
| `GET /api/instances/{id}/access` | `{mode:"open"\|"whitelist"\|"gate", restart_required, offline_mode, port, pending, allowed, inside, invites:[{id,label,expires_at}], tunnel:{enabled,name,address\|null,open,phase,error}, warnings:[texto]}` |
| `PUT /api/instances/{id}/access` (admin) | `{mode}` → lo mismo |
| `GET …/access/requests` | `{requests:[{id,name,ip,via:"direct"\|"tunnel",at,last_at,attempts,name_known,invited,invite}]}` |
| `POST …/access/requests/{id}/approve` y `…/reject` | `{requests:[…]}` actualizado |
| `GET …/access/allowed` | `{allowed:[{name,addresses:[ip],approved_by,since,online}], denied:[{name,ip,at}]}` |
| `DELETE …/access/allowed/{name}` y `…/access/denied/{name}` | `204` |
| `GET …/access/sessions?limit=` | `{sessions:[{name,ip,via,started_at,ended_at\|null,online}]}` |
| `POST …/access/invites` | `{label?, hours?}` → `201 {id,label,expires_at,code,address\|null}` |
| `PUT /api/instances/{id}/tunnel` (admin) | `{enabled, name?}` → el objeto `tunnel` de arriba |
| `GET/POST/PUT/DELETE /api/tunnel` (admin) | `{phase:"off"\|"paused"\|"connecting"\|"connected", relay, domain, account, max_tunnels, since, latency_ms, players, bytes_in, bytes_out, error}`; `POST {code}`, `PUT {paused}` |

**Lo que cambió respecto a la propuesta de la maqueta (la interfaz debe ajustarse):**
- `mode` dice **quién entra** (`open`, `whitelist`, `gate`), no por dónde: «casa» y «solo LAN» dependen del router, y el túnel va aparte en `tunnel.enabled`.
- Rechazar es `…/reject`, no `…/deny`, y devuelve la lista de solicitudes, no el acceso entero. `requests` y `allowed` tienen sus propias rutas; el acceso solo trae cuántos hay.
- La invitación es `…/access/invites` (en plural) y su código **solo se ve al crearla**: enseña `address` para copiar o en QR. **No aprueba a nadie**: el amigo entra con esa dirección, sale
  «Servidor privado», y la solicitud llega marcada con `invited` y su `label`. Con `address: null` explica que hace falta el túnel.
- **Con `name_known: true` hay que pedir confirmación** antes de aprobar: ese nombre ya entra desde otra dirección.
- Enseña `warnings` tal cual, sobre todo el de `offline_mode` (el nombre se puede falsificar). Con `restart_required`, ofrece reiniciar.
- Una solicitud nueva llega por el WebSocket de la consola como `{type:"access", access:{request,name,invited,pending}}`: sirve para el globo de la barra lateral sin preguntar cada pocos segundos.
- «Aprobar a mano cada entrada» del asistente de creación ya se puede activar: cuando termine la instalación, `PUT …/access {"mode":"gate"}`. «Solo gente aprobada (lista blanca)» puede usar
  `{"mode":"whitelist"}` en vez de escribir `white-list` en los ajustes.
- La comprobación previa trae `id: "gate"` con la portería puesta.
- Con `mode: "gate"` y `real_ip_supported: true` se enseña el interruptor «Pasar al juego la IP real» (`PUT …/access {"mode":"gate","real_ip":true}`); si no, no aparece.

### Mundos, comprobación previa, reinicio con aviso, TPS e invitar (M7a) — implementado; contrato completo en `docs/API.md` (sección «Mundos, comprobación previa…»)
| Método y ruta | Forma |
|---|---|
| `GET /api/instances/{id}/minecraft/worlds` | `{worlds:[{name,active,exists,size_bytes,modified_at,seed?,mc_version?,folders,dimensions:[{id,size_bytes}],datapacks:[archivo],packs:[{file,folder,description,format,size_bytes,enabled?,problem?}]}], next_seed}` |
| `POST …/minecraft/worlds/reset` (admin) | `{name, dimension?, seed?, drop_datapacks?}` → lo de arriba más `{backup, notes}` |
| `POST …/minecraft/worlds/upload?name=&replace=&activate=` (admin) | `multipart/form-data`, campo `file` → `201`, igual |
| `PUT …/minecraft/worlds/seed` | `{seed}` → `{next_seed}` |
| `GET …/minecraft/worlds/{mundo}/download` (operator) | zip |
| `POST …/minecraft/worlds/{mundo}/datapacks?replace=` y `DELETE …/datapacks/{archivo}` | `201` paquete más `restart_required`; `204` |
| `GET/POST/DELETE …/minecraft/restart` | `{operation: {action,mode,phase,until,players,error,user,started_at,finished_at}\|null}`; `POST {action?,mode?,seconds?,max_wait_s?,on_timeout?,always_count?}` |
| `GET …/minecraft/invite` y `POST {label?,hours?}` | `{name,edition,software,mc_version,address,scope,local_address,mode,offline_mode,mods?,invite\|null,steps,text,warnings}` |

**Para conectar:**
- **Mundos**: el `{name}` que ya manda la interfaz (el texto que la persona escribe) es la confirmación; no hay otro campo. La respuesta trae `backup`: ofrece «Restaurar la copia» con ella. Con `409` y `field:"replace"` al subir, pide confirmar y repite con
  `replace=true`. Todo lo que cambia un mundo exige el servidor apagado y tarda (copia previa): sigue la tarea `world.reset`/`world.upload` y no pongas plazo al `fetch`. Con `exists:false` di «se creará al encender». `description` de un paquete es texto de un desconocido: solo texto plano.
- **Comprobación previa**: cada punto trae `fixes`, con la misma forma que en las alertas: sirve el mismo botón «Aplicar». `id` nuevos: `world`, `settings`, `access` y `reach` (este solo en `POST …/preflight`; enséñalo como informativo).
- **TPS/MSPT**: `overview.health.tps` y `mspt` llegan unos segundos después de abrir el Resumen y se renuevan cada minuto. Sin dato, no dibujes la fila.
- **Reinicio con aviso**: pinta la cuenta con `until` (no hay un mensaje por segundo) y el botón «Cancelar» solo en `waiting` y `countdown`. Por el WebSocket llega `{type:"restart", restart:Operation}`; al abrir la página, `GET`. En el Programador es la acción `smart_restart` con `restart:{…}`.
- **Invitar**: enseña `text` con «Copiar», un QR de `address` y `warnings` aparte, porque son para quien invita. `POST` solo si `mode` es `gate` y `scope`, `internet`; el código no se puede volver a ver.

## Qué difería de la maqueta (probado con el ejecutable real, 24-dic-2026)
- `GET …/properties` trae además `settings` (descripción de cada ajuste de la versión) y `restart_required`; la maqueta solo daba el mapa. Se usa `settings` como catálogo.
- `POST …/preflight` devuelve el arreglo suelto, no `{preflight:[…]}`.
- `PUT …/properties` rechaza con `400` y `field: "properties.<clave>"` lo que esa versión no lee (p. ej. `pvp` desde 1.21.9) o no es válido; la maqueta solo rechazaba saltos de línea.
- `overview.health` trae `tps` y `mspt` solo cuando se saben: sin dato, la fila no se dibuja. `ram_mb` es 0 con el servidor apagado; `seed` falta y `size_bytes` es 0 mientras no hay mundo.
- `overview.address.java` es la dirección de la **red local** (no dice si se llega desde fuera).
- `GET …/versions` marca `stable: false` y `released_at` puede ser `null`. Esas versiones salen apagadas, con su motivo, y la selección por defecto es la última estable.
- Los pasos de `install.step` reales son «Descargando Java 25», «Instalando Java 25», «Descargando servidor»; la barra de progreso del asistente los agrupa en Java → servidor → mundo → listo.
- Una instancia de Minecraft no tiene vista de pestañas, así que el nombre, el puerto, la memoria, el reinicio y **eliminar** se alcanzan desde Ajustes → «Instancia» (`SettingsTab`).
- **Contenido (M2), probado contra el ejecutable real**: la tienda busca en Modrinth, instalar trae las dependencias obligatorias (`requested:false`), quitar algo que otro necesita da `409` y la interfaz ofrece «Quitar igualmente» (`force`), `client_only` y `wrong_loader` ofrecen «Instalar igualmente», «Deshacer» usa `undo`/`rollback` y la revisión sale de `content/audit` (la interfaz solo recurre a su propia `auditContent` si el servidor no tiene la ruta).
- **Modpacks**: el asistente lee el paquete con `preview` al pasar del paso «Versión» (trae `software`, `mc_version`, `recommended_ram_mb`, `scripts`) y crea con `install {token, name, variables, ports, limits, restart, tags, keep_scripts: []}`; los guiones del paquete se enseñan pero nunca se conservan. **`install.status` pasa a `ready` antes de que termine la tarea `modpack.install`** (sigue «Descargando N archivos», «Extrayendo la configuración», «Reconociendo los mods…»): la interfaz espera a esa tarea (`GET …/tasks`) antes de decir «listo». `mods` vale 0 en las búsquedas (es aproximado): no se enseña.
- **Jugadores, acciones y alertas (M4) están conectados** y probados contra el ejecutable real (Paper 1.21.11, Windows): la interfaz pide `GET …/actions` (catálogo, disponibilidad por fase y motivo, preferencias), pide la **vista previa** del servidor al llenar el formulario, y ejecuta mandando el mismo `command` (en las peligrosas, tras un diálogo con ese texto; `danger` lo dice la vista previa, no el catálogo, por `whitelist_toggle`). Los motivos de `kick` y `ban` son la lista cerrada, el nombre acepta `^\.?[A-Za-z0-9_]{1,16}$` y no hay `ping_ms`. Las alertas salen de `GET …/incidents` (agrupadas, con gravedad, «cómo arreglarlo» y los `fixes` con su comando; «Aplicar» pasa por vista previa), con descartar y el interruptor de autoencendido (solo administrador). Un fix con `needs` (p. ej. `whitelist_add` sin jugador) se enseña desactivado: hoy no tiene formulario propio.
- **Asistente (M5) conectado**, probado contra el ejecutable real con Ollama (gemma-4 26b): chat con historial, tokens, cancelar (abortar la petición + `…/cancel`), tarjetas de propuesta (efecto exacto, `warning` y `notices` siempre visibles; instalar, quitar y cambiar de versión siempre piden confirmar; una clase desconocida no tiene botón), Administración → Asistente (la clave nunca vuelve; «Probar conexión» usa lo guardado), «Explicar con IA» en las alertas y «Ayúdame a armarlo» en `/nuevo/minecraft`, que rellena el asistente de creación y crea con `plans/{id}/create` (la casilla del EULA la marca la persona; la tarea `assistant.plan` se espera y su `message` se enseña). Todo texto del modelo se pinta como texto plano (`web/src/lib/minecraft/assistant.ts`); lo que llega se normaliza con desconfianza. La maqueta trae casos de ataque (`[ataque html]`, `[ataque catalogo]`, `[ataque json]`, `[ataque forma]`, `[ataque limite]`).
- Mundos sigue dando `404` en el servidor (o sin conectar) y la interfaz dice «Llega pronto» (`isSoon`); no se toca aquí.
- **Red y túnel (M6) conectado**, probado contra el ejecutable real (Paper 1.21.11, Windows): la pestaña tiene dos vistas, **Quién entra** y **Abrir a amigos**.
  - *Quién entra*: selector de modo (`PUT …/access`, solo admin, con confirmación que dice qué cambia: reinicio, escucha solo en este equipo, lista blanca apagada), estadística, `warnings` tal cual (y el aviso del modo
    en línea solo si el servidor no mandó uno parecido), «Reiniciar ahora» con `restart_required`, solicitudes con **Aceptar/Rechazar** (con `name_known` pide confirmar; un `404` al decidir dice «ya no estaba» y recarga),
    aprobados con «Quitar», rechazados con «Olvidar», entradas recientes e invitaciones (`POST …/access/invites`; la ficha «cómo conectarse» con QR local y texto para compartir solo se enseña al crearla, y sin `address` dice
    que hace falta el relay propio o un dominio con comodín).
  - *Abrir a amigos*: guía estática en pestañas (casa con reenvío de puerto, Playit.gg con *Conectar con Playit* y el aviso de que **se salta la portería**, Tailscale o ZeroTier). Ningún enlace lleva datos del usuario. Debajo, plegado,
    **«Avanzado: relay propio»**: estado de `GET /api/tunnel`, emparejar con código (error `field: "code"` junto al campo; el `503` como aviso), pausar, desvincular, publicar con subdominio (`PUT …/tunnel`) y la
    frase «Necesitas tu propio servidor con IP pública; Colmena no ofrece ni exige ninguno». Solo lo gestiona un admin.
  - Aviso en vivo: la consola ya entiende `{type:"access", access:{request,name,invited,pending}}` (`parseServerMessage`) y sube el contador de la barra lateral, el punto de «Más» en el móvil y el aviso del Resumen. Un
    solo aviso emergente cada 6 s para no apilar una avalancha. Al abrir la instancia y cada 30 s se lee `pending` de `GET …/access` por si se perdió alguno.
  - Los nombres de desconocidos se enseñan con `cleanName` (sin marcas de dirección ni caracteres invisibles, en una línea, 32 como mucho) y las direcciones con `cleanAddr`; la API recibe siempre el nombre tal cual.
  - El asistente de creación ya puede dejar la portería puesta (`PUT …/access {"mode":"gate"}` al terminar la instalación); abierto y lista blanca siguen siendo el ajuste `white-list`.
  - Visto en el servidor real y no en la maqueta: solo caben 3 solicitudes pendientes por dirección (todo lo de una prueba local sale de `127.0.0.1`), y los `warnings` reales son otros textos que los de la maqueta.

## Qué verifica la maqueta
`web/tests/minecraft-client.test.ts` comprueba que cada método del cliente pega en la ruta de esta tabla y que la maqueta responde con estas formas
(incluido el `409 command_mismatch` y la aplicación de una propuesta).

## Sello del plan y límite de las tiendas (interfaz)
- **Sello (`confirm`)**: la vista previa de contenido (`…/content/update`, `update-all` con `dry_run`), de `POST …/minecraft/updates` (`content` y `modpack`) y de `modpacks/preview` trae `confirm`. La interfaz lo guarda y lo manda al aplicar. Contenido: diálogo «Actualizar plugins y mods» (`McContentUpdate`) que enseña subidas, dependencias nuevas y saltos antes de aplicar. Si responde `409 plan_changed` (`field: confirm`) no se aplica nada: se avisa («El plan cambió desde la vista previa: revísalo de nuevo»), se vuelve a pedir la vista previa y la persona decide otra vez. Sin sello en la respuesta, se aplica sin él (como antes).
- **`429 too_many_requests`** (30 peticiones por minuto y persona a Modrinth, CurseForge y Hangar, y a las recetas): aviso «Demasiadas búsquedas seguidas: espera N segundos» con cuenta atrás (`Retry-After`); mientras dura no se busca y al acabar se busca sola con lo último escrito. El teclado espera 450 ms antes de buscar.
