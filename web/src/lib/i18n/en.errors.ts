// Traducciones al inglés de los mensajes de error de la API:
// - `internal/fault`, `internal/api/respond.go` y rutas de `internal/api/*`
// - `internal/auth`, `internal/tunnel`, `internal/gate`, `internal/files`, `internal/archive`
// - `internal/template`, `internal/netguard`, `internal/safepath`, `internal/store`
// - `internal/mc/java`, `curseforge`, `modrinth`, `hangar`, `feed`, `versions`, `restart`, `players` (prepare/prefs)

import { translateSavedErrorEn } from './en.tasks';
import { PERF_UPLOAD_NOTICE_EN } from './en.upkeep';

export type ApiErrorTextFn = string | ((p: Record<string, string>) => string | undefined);

export const CODED_API_ERRORS_EN: Record<string, ApiErrorTextFn> = {
	'api.forbidden': 'Your role does not allow this',
	'api.signup_closed': 'Accounts are created on the computer where Colmena runs; to create them from here, its owner has to allow it in Administration, Security',
	'api.no_modify': 'Your account does not have permission to install content or change files on this server; its owner can grant it',
	'api.view_only': 'The owner of this server only lets you view it',
	'api.owner_only': 'Only the owner of the server can do this',
	'api.owner_admin': 'Only the machine owner can do this',
	'api.share_who': 'Could not share with that name: check that it is typed exactly and that the person already has an account on this computer',
	'api.share_rate_limit': (p) => `You have changed who you share with too many times; wait ${p.seconds} s`,
	'api.share_owner': 'This server is yours; if you do not want it, delete it',
	'api.user_servers': (p) => `That account has servers (${p.count}), which are deleted with it: confirm it`,
	'store.owns_servers': 'That account still has servers',
	'store.too_many_users': 'Too many accounts were created on this computer today; try again tomorrow',
	'auth.name_taken': 'That name is not available; choose another',
	'store.not_set_up': 'There is no account yet; create the first one',
	'api.no_area': 'Your account does not have permission for this on this server; its owner can grant it',
	'api.setup_local': 'The first account can only be created on the computer where Colmena runs, or in the terminal with “colmena init”',
	'api.discord_code_rate_limit': (p) => (p.seconds ? `Too many Discord codes requested; wait ${p.seconds} s and try again` : undefined),
	'api.cloud_rate_limit': (p) => (p.seconds ? `Too many requests to the cloud; wait ${p.seconds} s and try again` : undefined),
	'api.internal': 'Something failed on the server; check its log',
	'api.json_content_type': 'Send JSON with Content-Type: application/json',
	'api.json_single_object': 'The request body must contain a single JSON object',
	'api.body_too_large': 'The request body is too large',
	'api.wrong_type': 'Invalid data type',
	'api.unknown_field': 'Unknown field',
	'api.invalid_json': 'Invalid JSON',
	'api.route_not_found': 'That endpoint does not exist',
	'api.bad_host': 'This host name is not allowed; use the IP address or start Colmena with --public-url',
	'api.bad_origin': 'The request comes from another origin',
	'api.console_rate_limit': 'Too many commands in a row',
	'api.console_invalid_message': 'Invalid message',
	'api.console_forbidden': 'Your role cannot send commands',
	'api.multipart_required': 'Send files as multipart/form-data',
	'api.no_free_port': 'No free port available near the default one',
	'api.update_manual': 'This Colmena cannot be updated from the panel',
	'api.update_none': 'You already have the latest version',
	'api.update_busy': 'An update is already in progress',
	'api.update_no_helper': 'The system updater did not respond and nothing was changed; use the command on the machine',
	'api.update_restore_failed': 'The update failed and the previous program could not be restored; check the log before closing Colmena',
	'api.update_failed': 'The update failed and nothing was changed; check the log or download the version by hand',
	'api.plan_changed': 'What would be applied changed since you reviewed it: review it again and confirm',
	'api.upkeep_unavailable': 'Minecraft maintenance tools are not available in this configuration',
	'api.push_rate_limit': (p) => (p.seconds ? `Too many test notifications requested; wait ${p.seconds} s and try again` : undefined),
	'api.sources_rate_limit': (p) => (p.seconds ? `Too many requests to the plugin and mod stores; wait ${p.seconds} s and try again` : undefined),
	'auth.throttled': (p) => (p.minutes ? `Too many attempts; wait ${p.minutes} ${p.minutes === '1' ? 'minute' : 'minutes'}` : undefined),
	'auth.credentials': 'Incorrect username or password',
	'auth.code_required': 'Enter the code from your authenticator app',
	'auth.bad_code': 'The code is invalid or was already used',
	'auth.factor_setup': 'Your role requires two-factor authentication; enable it to continue',
	'auth.no_session': 'Sign in to continue',
	'store.not_found': 'Not found',
	'store.duplicate_user': 'A user with that name already exists',
	'cloud.no_drive': 'Google Drive is not connected',
	'cloud.drive_broken': 'Google no longer accepts the Drive permission: connect it again',
	'cloud.no_key': 'The recovery key is missing: create it or type the one you have',
	'cloud.key_unverified': 'Connect your cloud to check the new key before replacing the current one',
	'cloud.key_exists': 'There is already a recovery key; with another one the uploaded backups could not be opened',
	'cloud.key_unreadable': 'The saved key cannot be read: type it again',
	'cloud.key_form': 'The recovery key is 26 letters and numbers',
	'cloud.key_elsewhere': 'That cloud already has Colmena backups: type the key they were uploaded with',
	'cloud.wrong_key': 'That key is not the one of the backups in your cloud',
	'cloud.unreachable': 'The cloud could not be used; check the connection and the Colmena log',
	'cloud.no_link': 'No cloud is connected',
	'cloud.link_broken': 'The cloud no longer accepts the permission: connect the account again',
	'cloud.attempt': 'This connection attempt is no longer valid: start again',
	'cloud.other_provider': 'Another cloud is already connected: disconnect it first',
	'cloud.paste_code': 'That code does not work or already expired: open the link again',
	'cloud.scope': 'The permission for the app files was not granted',
	'cloud.denied': 'The permission was rejected at Microsoft',
	'cloud.expired': 'The code expired; start again',
	'cloud.app_missing': (p) => `This Colmena is missing the ${p.provider ?? 'cloud'} app: the machine owner adds it in Administration, under “Connections”`,
	'cloud.provider_unreachable': (p) => `${p.provider ?? 'The cloud'} could not be reached; check the connection and the app`,
	'cloud.app_form': (p) => `That does not look like a ${p.provider ?? 'cloud'} app`,
	'cloud.app_empty': 'The app is missing',
	'cloud.sync_on': 'You have synced servers, which only work with Google Drive: stop syncing them before changing clouds',
	'sync.provider': 'Syncing between computers only works with Google Drive: Dropbox and OneDrive do not give a reliable date to tell which computer has the turn',
	'cloud.not_found': 'That backup is not in the cloud',
	'cloud.too_big': 'The cloud sent more than the announced size of the backup',
	'server.stop_first': 'Turn the server off before downloading it',
	'server.invalid_file': 'That file is not a server downloaded from Colmena',
	'server.other_version': 'That file was made by another version of Colmena; update this one',
	'server.import_busy': 'A server is already being imported; wait for it to finish',
	'server.import_too_large': 'The server does not fit on the disk or is too large',
	'api.transfer_rate_limit': (p) => (p.seconds ? `Too many server downloads or imports; wait ${p.seconds} s and try again` : undefined),
	'cloud.invalid_archive': 'What came from the cloud is not a valid Colmena backup',
	'cloud.no_descriptor': 'That backup is missing the server description; a new server cannot be created from it',
	'cloud.full': (p) => `Your ${p.provider ?? 'cloud'} is full: free some space and try again`,
	'cloud.busy': (p) => `${p.provider ?? 'The cloud'} asks to wait before continuing; try again in a while`,
	'sync.off': 'That server is not synced',
	'sync.elsewhere': 'It is already running on another computer',
	'sync.stale': 'Another computer that is not responding had it; its owner can take over',
	'sync.behind': 'The cloud is missing something this computer had already seen; nothing was touched',
	'sync.not_visible': 'The latest save is not visible in the cloud yet; try again in a minute',
	'sync.checking': 'It is not possible to tell yet whether the other computer is still on; try again in a few minutes',
	'sync.offline': 'Without a connection to your cloud, Colmena cannot check whether it runs on another computer',
	'sync.newer': 'There is a newer version in the cloud; start the server once and try again',
	'sync.lost': 'Another computer took over this server',
	'sync.twin': 'Another computer uses a copy of this one’s data folder; they were separated',
	'sync.names': 'Some file names are not allowed on this system; nothing was touched',
	'sync.copy_failed': 'What this computer has could not be set aside; nothing was touched',
	'sync.bad_point': 'A point saved in the cloud cannot be read; nothing was touched',
	'sync.not_found': 'That server is not in your cloud',
	'sync.already_here': 'That server is already on this computer',
	'sync.empty': 'The other computer has not finished uploading it yet',
	'loan.off': 'Lending servers is turned off on this Colmena',
	'loan.lent': 'This server is lent out; take it back to start it here',
	'loan.sent': 'This server was already returned; to keep playing here, say so first in its loan',
	'loan.review_first': 'There are programs from someone else to review; decide what to do with them before starting it',
	'loan.half': 'What another person sent was not fully placed',
	'loan.synced': 'This server syncs with your other computers; stop syncing it before lending it',
	'loan.not_yours': 'This server was lent to you: return it to its owner instead of lending it',
	'loan.not_lent': 'This server is not lent out',
	'loan.no_sync': 'A lent server cannot sync with other computers',
	'loan.stop_first': 'Turn the server off first',
	'loan.no_friend': 'That friend does not exist',
	'loan.own_code': 'That is your own code; paste the other person’s',
	'loan.friend_busy': 'You have a server halfway with that person; finish it before removing them',
	'loan.bad_name': 'Type a name of up to 40 letters',
	'loan.bad_code': 'That friend code is not valid; ask them to copy the whole thing',
	'loan.too_many_friends': 'You already have too many friends; remove one',
	'loan.not_installed': 'Wait for the server to be installed',
	'loan.names': 'Some file names differ only in upper and lower case; on another computer they would overwrite each other',
	'loan.too_many_files': 'The server has too many files to lend it',
	'loan.too_many_programs': 'It brings too many programs to review',
	'loan.changed': 'The server files changed after preparing it; take it back and start over',
	'loan.already_here': 'That lent server is already on this computer',
	'loan.not_a_box': 'That file is not a server lent from Colmena',
	'loan.cannot_open': 'That file is not for you or arrived incomplete; ask them to send it again',
	'loan.unknown_author': 'None of your friends signed that file; first add the code of whoever sends it',
	'loan.does_not_match': 'The lent file does not match what its sender signed; nothing was touched',
	'loan.review_changed': 'The list changed while you were looking at it; review it again',
	'loan.held_changed': (p) => (p.path ? `“${p.path}” changed while it was waiting; it was not used` : 'A file changed while it was waiting; it was not used'),
	'sync.still_on': 'Stop syncing it on this computer before deleting it from the cloud',
	'api.discord_token': 'That does not look like a Discord bot token: copy it whole',
	'api.discord_mode': 'Choose off, the shared bot or your own bot',
	'api.discord_hub_missing': 'The shared bot hub is missing: enter its address and public key first',
	'api.discord_hub_offline': 'The shared bot hub is not answering; try again in a few minutes',
	'api.discord_hub_address': 'The hub address must look like wss://machine.example/colmena',
	'api.discord_hub_key': 'That is not the public key of a hub: copy it whole',
	'api.discord_hub_invite': 'The invite must look like https://discord.gg/code',
	'api.discord_off': 'The Discord bot is not set up: ask the machine owner',
	'mail.off': 'This Colmena cannot send email: use a username or Google, or ask whoever installed it to set it up',
	'mail.send': 'The email could not be sent; tell whoever manages this computer',
	'google.off': '“Sign in with Google” is not set up on this Colmena',
	'google.attempt': 'This Google attempt is no longer valid: start again',
	'google.taken': 'That Google account is already linked to another user',
	'google.busy': 'There are too many open Google attempts; wait a few minutes',
	'google.clock': 'The identity from Google is not current: check the time on this computer',
	'google.identity': 'The identity received from Google is not valid',
	'google.unreachable': 'The request to Google could not be completed; check the connection and the credential',
	'google.credential': 'The Google credential is not valid: copy the ID and secret of a “TVs and Limited Input devices” client',
	'api.avatar_rate_limit': 'You changed the picture too many times; wait a minute',
	'store.machine_owner': 'The machine owner account cannot be removed',
	'store.already_setup': 'Users already exist',
	'recipes.plan_changed': 'What would be installed changed since you reviewed it, or was not confirmed: review it again',
	'perf.upload_notice': PERF_UPLOAD_NOTICE_EN
};

const PARAM_LABELS_EN: Record<string, string> = {
	Jugador: 'Player',
	Motivo: 'Reason',
	Modo: 'Mode',
	'Llevar a': 'Teleport',
	Hasta: 'To',
	Objeto: 'Item',
	Cantidad: 'Amount',
	Hora: 'Time',
	Tiempo: 'Weather',
	Nivel: 'Level',
	Conservar: 'Keep',
	Permitir: 'Allow',
	Mensaje: 'Message',
	Estado: 'State',
	'Memoria (MB)': 'Memory (MB)',
	Puerto: 'Port',
	Chunks: 'Chunks'
};

export const EXACT_API_ERRORS_EN: Record<string, string> = {
	// importar un perfil
	'el archivo del perfil es demasiado grande': 'The profile file is too large',
	'ese archivo no es un perfil de Colmena': 'That file is not a Colmena profile',
	'ese perfil es de una versión de Colmena que esta no entiende': 'That profile comes from a Colmena version this one does not understand',
	'el perfil trae un identificador que no es válido': 'The profile contains an invalid identifier',
	'envía un solo archivo': 'Send a single file',
	'ese archivo no es un .mrpack de Modrinth': 'That file is not a Modrinth .mrpack',
	'el modpack trae dos veces modrinth.index.json': 'The modpack contains modrinth.index.json twice',
	'esa tienda no reconoce archivos por su huella': 'That store cannot recognise files by their hash',
	// respond.go, server.go, security.go, console.go, seal.go, store
	'error interno': 'Internal error',
	'tu rol no permite hacer esto': 'Your role does not allow this',
	'tu cuenta no tiene permiso para instalar contenido ni cambiar archivos en este servidor; su dueño puede dártelo':
		'Your account does not have permission to install content or change files on this server; its owner can grant it',
	'la carpeta de un servidor solo la elige la cuenta dueña de este equipo': 'Only the machine owner chooses the folder of a server',
	'esa carpeta es de un servidor de Colmena': 'That folder belongs to a Colmena server',
	'la cuenta dueña de este servidor se está quitando': 'The account that owns this server is being removed',
	'la cuenta dueña de este servidor ya no existe': 'The account that owns this server no longer exists',
	'ahora mismo no queda memoria en este equipo para encenderlo; prueba más tarde': 'There is no memory left on this computer to start it right now; try again later',
	'sus servidores todavía se están apagando; vuelve a intentarlo en un momento': 'Their servers are still stopping; try again in a moment',
	'los archivos de esta instancia pueden tener claves; solo quien puede usarla, y no solo mirarla, los abre así': 'The files of this server may hold secrets; only those who can use it, not just view it, open them this way',
	'solo la cuenta dueña de este equipo puede avisar a este equipo o a la red local': 'Only the machine owner can notify this computer or the local network',
	'solo el dueño del servidor puede cambiar este ajuste': 'Only the owner of the server can change this setting',
	'algo falló en el servidor; revisa su registro': 'Something failed on the server; check its log',
	'envía JSON con Content-Type: application/json': 'Send JSON with Content-Type: application/json',
	'el cuerpo debe tener un solo objeto JSON': 'The request body must contain a single JSON object',
	'el cuerpo es demasiado grande': 'The request body is too large',
	'tipo de dato incorrecto': 'Invalid data type',
	'campo desconocido': 'Unknown field',
	'el JSON no es válido': 'Invalid JSON',
	'esa ruta no existe': 'That endpoint does not exist',
	'este nombre no está permitido; usa la dirección IP o arranca Colmena con --public-url':
		'This host name is not allowed; use the IP address or start Colmena with --public-url',
	'la petición viene de otro sitio': 'The request comes from another origin',
	'demasiados comandos seguidos': 'Too many commands in a row',
	'mensaje no válido': 'Invalid message',
	'tu rol no puede enviar comandos': 'Your role cannot send commands',
	'no existe': 'Not found',
	'ya existe': 'Already exists',
	'ya existe un usuario con ese nombre': 'A user with that name already exists',
	'la cuenta dueña del equipo no se puede quitar': 'The machine owner account cannot be removed',
	'ya hay usuarios': 'Users already exist',

	// internal/auth
	'el código no es correcto o ya caducó: pide otro': 'The code is wrong or has expired: ask for another one',
	'escribe el código que te llegó al correo': 'Type the code you got by email',
	'escribe un correo': 'Type an email',
	'escribe el correo de tu cuenta': 'Type the email of your account',
	'escribe la contraseña del correo': 'Type the email password',
	'en el primer arranque no se puede comprobar un correo: usa un nombre de usuario o Google':
		'An email cannot be checked on first run: use a username or Google',
	'escribe el nombre del servidor de correo, sin «smtp://» ni espacios': 'Type the mail server name, without “smtp://” or spaces',
	'el puerto debe estar entre 1 y 65535': 'The port must be between 1 and 65535',
	'el cifrado debe ser STARTTLS o TLS': 'Encryption must be STARTTLS or TLS',
	'la dirección del remitente no es un correo': 'The sender address is not an email',
	'el usuario o la contraseña son demasiado largos': 'The username or password is too long',
	'usuario o contraseña incorrectos': 'Incorrect username or password',
	'inicia sesión para continuar': 'Sign in to continue',
	'la contraseña no puede ser igual al usuario': 'Password cannot be the same as the username',
	'el usuario debe tener de 3 a 32 letras sin tilde, números, puntos o guiones, o ser un correo':
		'Username must be 3 to 32 unaccented letters, numbers, dots or dashes, or an email',
	'ese nombre no está disponible; elige otro': 'That name is not available; choose another',
	'todavía no hay ninguna cuenta; crea la primera': 'There is no account yet; create the first one',
	'escribe el código de tu aplicación de verificación': 'Enter the code from your authenticator app',
	'el código no es válido o ya se usó': 'The code is invalid or was already used',
	'tu rol exige verificación en dos pasos; actívala para continuar': 'Your role requires two-factor authentication; enable it to continue',
	'los roles son owner y member': 'Roles are owner and member',
	'activa antes la verificación en dos pasos en tu propia cuenta': 'Enable two-factor authentication on your own account first',
	'la contraseña no es correcta': 'Incorrect password',
	'la verificación en dos pasos ya está activa': 'Two-factor authentication is already enabled',
	'no hay ninguna activación a medias; empieza de nuevo': 'No two-factor setup is in progress; start over',
	'el código no coincide; revisa que la hora del teléfono sea correcta': 'The code does not match; check that your phone’s clock is accurate',
	'la verificación en dos pasos no está activa': 'Two-factor authentication is not enabled',
	'tu rol exige la verificación en dos pasos': 'Your role requires two-factor authentication',
	'esa cuenta no tiene verificación en dos pasos': 'That account does not have two-factor authentication enabled',
	'la contraseña nueva debe ser distinta': 'The new password must be different',

	// internal/api/*
	'para tu propia cuenta usa las opciones de «mi cuenta», que piden tu contraseña':
		'For your own account, use the “My account” options, which ask for your password',
	'es obligatorio (usa [] para no exigirla)': 'Required (use [] to require none)',
	'en este equipo los juegos no pueden correr confinados, así que ninguno encendería':
		'Games cannot run confined on this machine, so none would start',
	'range debe ser 1h, 24h o 7d': 'Range must be 1h, 24h or 7d',
	'los archivos de esta instancia pueden tener claves; solo un operador puede abrirlos así':
		'This server’s files may contain secrets; only an operator can open them this way',
	'es obligatorio': 'Required',
	'no es un nombre de jugador': 'That is not a player name',
	'envía los archivos como multipart/form-data': 'Send files as multipart/form-data',
	'cada parte debe ser un archivo en el campo «file»': 'Each part must be a file in the “file” field',
	'no llegó ningún archivo': 'No file was received',
	'el envío llegó incompleto o mal formado': 'The upload arrived incomplete or malformed',
	'descargar desde este equipo o la red local solo lo puede hacer la cuenta dueña de este equipo en sus propios servidores': 'Only the machine owner can download from this computer or the local network, on their own servers',
	'deben ser 64 caracteres hexadecimales': 'Must be 64 hexadecimal characters',
	'no se pudo descargar: la conexión falló o tardó demasiado': 'Could not download: the connection failed or timed out',
	'solo el dueño del servidor puede quitar la protección de una copia': 'Only the owner of the server can unpin a backup',
	'elige open, whitelist o gate': 'Choose open, whitelist or gate',
	'la IP real solo se puede pasar con la portería: sin ella, cualquiera de la red podría inventarla':
		'Real IP can only be passed with “Ask before joining”: without it, anyone on the network could spoof it',
	'el servidor instalado no sabe recibir la IP real: solo Paper, Purpur y Folia desde Minecraft 1.19':
		'The installed server does not support real IP: only Paper, Purpur and Folia since Minecraft 1.19',
	'falta decir si se enciende o no': 'Specify whether to turn it on or off',
	'pega solo la dirección que te dio Playit, como nombre.playit.gg:12345':
		'Paste only the address Playit gave you, such as name.playit.gg:12345',
	'falta decir si se publica o no': 'Specify whether to publish or unpublish',
	'falta decir si se pausa o se reanuda': 'Specify whether to pause or resume',
	'en este sistema los servidores van en la carpeta de datos de Colmena':
		'On this system, servers are stored in Colmena’s data folder',
	'es obligatorio; vacío vuelve a la de siempre': 'Required; leave empty to use the default',
	'la carpeta solo se puede abrir desde el mismo equipo donde está Colmena':
		'The folder can only be opened from the same machine where Colmena is running',
	'Playit no tiene agente para este sistema: sigue la guía y pega la dirección a mano':
		'Playit has no agent for this system: follow the guide and paste the address manually',
	'el permiso solo se puede dar desde el mismo equipo Windows donde está Colmena':
		'Permission can only be granted from the same Windows machine where Colmena is running',
	'no hay ninguna imagen': 'No image found',
	'lo que se aplicaría cambió desde que lo viste: vuelve a mirarlo y confirma de nuevo':
		'What would be applied changed since you reviewed it: review it again and confirm',
	'esa textura no está disponible': 'That texture is not available',
	'las texturas originales no están disponibles en este equipo': 'Original textures are not available on this machine',
	'tienes que aceptar las condiciones de Mojang': 'You must accept Mojang’s terms',
	'elige un software de la lista': 'Choose a software option from the list',
	'esta instancia no es un servidor de Minecraft': 'This server is not a Minecraft server',
	'no hay ningún puerto libre cerca del habitual': 'No free port available near the default one',
	'no hay ningún cambio': 'No changes provided',
	'esa versión de Minecraft no es válida': 'That Minecraft version is not valid',
	'ese cargador no es válido': 'That loader is not valid',
	'la página debe ser un número': 'Page must be a number',
	'kind debe ser plugin o mod': 'Kind must be plugin or mod',
	'se están cambiando sus plugins o mods': 'Its plugins or mods are currently being changed',
	'se canceló; no se cambió nada': 'Canceled; nothing was changed',
	'es obligatoria; vacía borra la guardada': 'Required; leave empty to clear the saved one',
	'los códigos solo sirven con la portería; sin ella, comparte la ficha tal cual':
		'Invite codes only work with “Ask before joining”; without it, share the invite card as is',
	'el código viaja en la dirección del túnel y este servidor no está publicado; comparte la ficha tal cual y aprueba la solicitud cuando llegue':
		'The code travels in the tunnel address and this server is not published; share the invite card as is and approve the request when it arrives',
	'todavía no hay mapa de este mundo': 'There is no map for this world yet',
	'envía un solo modpack': 'Upload a single modpack',
	'mira antes el modpack con preview: los guiones se confirman después de verlos':
		'Preview the modpack first: scripts must be confirmed after reviewing them',
	'se está instalando su modpack': 'Its modpack is currently being installed',
	'se están instalando los plugins o mods de su plan': 'The plugins or mods from its plan are currently being installed',
	'el dato debe ser un texto o un número entero': 'The value must be a string or an integer',
	'ese aviso ya no existe': 'That alert no longer exists',
	'falta decir si se enciende o se apaga': 'Specify whether to turn it on or off',
	'las herramientas de mantenimiento de Minecraft no están disponibles en esta configuración':
		'Minecraft maintenance tools are not available in this configuration',
	'son demasiados': 'Too many items',
	'ese riesgo no existe': 'That risk does not exist',
	'apaga el servidor antes de cambiar sus mundos': 'Stop the server before changing its worlds',
	'escribe el nombre del mundo para confirmar': 'Enter the world name to confirm',
	'se está reiniciando un mundo': 'A world is currently being reset',
	'se está subiendo un mundo': 'A world is currently being uploaded',
	'es obligatoria; vacía elige una al azar': 'Required; leave empty for a random seed',
	'espera a que el servidor termine de arrancar o de apagarse': 'Wait for the server to finish starting or stopping',
	'ese mundo todavía no se ha creado': 'That world has not been created yet',
	'el servidor se encendió a mitad de la descarga': 'The server started halfway through the download',
	'falta la plantilla de este servidor': 'This server’s template is missing',

	// internal/tunnel & link
	'todavía no hay ningún relay vinculado': 'No relay is paired yet',
	'ya hay un relay vinculado; desvincúlalo antes de usar otro': 'A relay is already paired; unpair it before using another',
	'usa de 3 a 32 letras minúsculas, números o guiones; algunos nombres, como «www», están reservados':
		'Use 3 to 32 lowercase letters, numbers or dashes; some names like “www” are reserved',
	'otra instancia ya usa ese nombre': 'Another server already uses that name',
	'ese código no está completo; cópialo entero, desde «colmena-»':
		'That code is incomplete; copy the whole thing, starting with “colmena-”',
	'ese código no existe, venció o ya se usó; pide otro al dueño del relay':
		'That code does not exist, expired, or was already used; ask the relay owner for another',
	'el relay ya no reconoce a esta Colmena; desvincúlala y empareja otra vez':
		'The relay no longer recognizes this Colmena; unpair and pair again',
	'el dueño del relay suspendió esta cuenta': 'The relay owner suspended this account',
	'el relay usa otra versión; actualiza Colmena o el relay': 'The relay runs a different version; update Colmena or the relay',
	'otra Colmena se conectó con esta misma vinculación': 'Another Colmena connected using this same pairing',
	'el relay no admite ese nombre; elige otro': 'The relay does not allow that name; choose another',
	'ese nombre ya lo tiene otra persona en este relay; elige otro': 'Someone else already has that name on this relay; choose another',
	'este relay no permite más túneles a tu cuenta': 'This relay does not allow more tunnels on your account',
	'el relay tuvo un problema': 'The relay ran into a problem',
	'la clave del relay no es la del emparejamiento: puede que alguien se haga pasar por él o que lo reinstalaran':
		'The relay’s key does not match the pairing: someone may be impersonating it or it was reinstalled',
	'quien contesta no es un relay de Colmena': 'The server responding is not a Colmena relay',
	'no se pudo conectar con el relay; comprueba que esté encendido y que su puerto esté abierto':
		'Could not connect to the relay; check that it is running and its port is open',
	'el relay cortó sin contestar': 'The relay closed the connection without replying',
	'el relay contestó algo que no se entiende': 'The relay sent an unreadable response',
	'el relay no dio ninguna credencial': 'The relay did not return a credential',
	'no se pudo descifrar la credencial del relay; desvincúlalo y empareja otra vez':
		'Could not decrypt the relay credential; unpair and pair again',
	'el relay cortó la conexión': 'The relay closed the connection',
	'se cortó la conexión con el relay': 'Connection to the relay was lost',

	// internal/gate
	'esa solicitud ya no existe': 'That request no longer exists',
	'ese jugador no está en la lista': 'That player is not on the list',
	'el código dura entre 1 hora y 30 días': 'Invite code duration must be between 1 hour and 30 days',

	// internal/files & archive
	'la carpeta .colmena es de uso interno': 'The .colmena folder is for internal use',
	'la ruta pasa por un enlace simbólico': 'The path goes through a symbolic link',
	'elige un archivo o una carpeta dentro de la instancia': 'Choose a file or folder inside the server',
	'la ruta pasa por un enlace que sale de la carpeta de la instancia': 'The path goes through a link outside the server folder',
	'eso no es un archivo normal': 'That is not a regular file',
	'ese archivo o carpeta no existe': 'That file or folder does not exist',
	'otro programa está usando ese archivo; apaga la instancia y vuelve a intentarlo':
		'Another program is using that file; stop the server and try again',
	'el sistema no permite tocar ese archivo; puede que el juego lo esté usando':
		'The system does not allow modifying that file; the game may be using it',
	'una parte de la ruta es un archivo, no una carpeta': 'Part of the path is a file, not a folder',
	'los enlaces simbólicos no se pueden abrir': 'Symbolic links cannot be opened',
	'no se pueden abrir enlaces simbólicos': 'Symbolic links cannot be opened',
	'eso es un archivo, no una carpeta': 'That is a file, not a folder',
	'eso es una carpeta, no un archivo': 'That is a folder, not a file',
	'el archivo no es texto UTF-8; descárgalo para verlo': 'The file is not UTF-8 text; download it to view it',
	'el archivo cambió desde que lo abriste; vuelve a cargarlo': 'The file changed since you opened it; reload it',
	'la huella SHA-256 no coincide; el archivo se descartó': 'The SHA-256 checksum does not match; the file was discarded',
	'no se puede escribir sobre un enlace simbólico': 'Cannot overwrite a symbolic link',
	'ya hay una carpeta con ese nombre': 'A folder with that name already exists',
	'ya existe un archivo con ese nombre': 'A file with that name already exists',
	'una carpeta no puede ir dentro de sí misma': 'A folder cannot be moved inside itself',
	'la carpeta de destino no existe': 'The destination folder does not exist',
	'eso ya no está en la papelera': 'That item is no longer in the trash',
	'el nombre debe terminar en .zip, .tar.gz o .tar.zst': 'The filename must end in .zip, .tar.gz or .tar.zst',
	'solo se pueden extraer archivos .zip, .tar.gz y .tar.zst': 'Only .zip, .tar.gz and .tar.zst archives can be extracted',
	'el zip usa una compresión o un cifrado que no se admite': 'The zip archive uses unsupported compression or encryption',
	'el archivo comprimido está dañado o no es de ese tipo': 'The archive is damaged or not of that format',
	'el zip tiene demasiados elementos': 'The zip archive has too many items',
	'el archivo comprimido tiene elementos repetidos': 'The archive contains duplicate items',
	'el contenido descomprimido es demasiado grande': 'The extracted contents are too large',

	// internal/safepath
	'la ruta está vacía': 'The path is empty',
	'la ruta es demasiado larga': 'The path is too long',
	'la ruta debe ser relativa a la instancia': 'The path must be relative to the server',
	'la ruta se sale de la carpeta de la instancia': 'The path escapes the server folder',
	'la ruta tiene caracteres no permitidos': 'The path contains disallowed characters',
	'la ruta usa un nombre reservado de Windows': 'The path uses a reserved Windows name',

	// internal/netguard
	'esa dirección apunta a este equipo o a una red privada y no está permitida':
		'That address points to this machine or a private network and is not allowed',
	'la dirección no es válida': 'The URL is not valid',
	'la dirección debe empezar por https://': 'The URL must start with https://',
	'la dirección debe empezar por http:// o https://': 'The URL must start with http:// or https://',
	'la dirección no puede llevar usuario ni contraseña': 'The URL cannot include a username or password',
	'demasiadas redirecciones': 'Too many redirects',

	// internal/template
	'debe ser verdadero o falso': 'Must be true or false',
	'tienes que aceptarlo para continuar': 'You must accept this to continue',
	'debe ser un texto': 'Must be text',
	'debe ser un número entero': 'Must be an integer',
	'no puede tener saltos de línea ni caracteres de control': 'Cannot contain line breaks or control characters',
	'no tiene el formato esperado': 'Does not match the expected format',
	'esta plantilla no tiene esa variable': 'This template does not have that variable',
	'cpu_percent debe estar entre 0 y 100': 'cpu_percent must be between 0 and 100',
	'max_attempts debe estar entre 1 y 20': 'max_attempts must be between 1 and 20',
	'delay_s debe estar entre 1 y 3600': 'delay_s must be between 1 and 3600',

	// internal/mc/java
	'no hay descargas de Java para este sistema; instálalo a mano': 'No Java downloads are available for this system; install it manually',
	'la memoria se cambia en el ajuste de RAM, no con -Xmx ni -Xms': 'Memory is set in the RAM setting, not with -Xmx or -Xms',
	'el archivo de opciones de Java contiene caracteres nulos': 'The Java options file contains null bytes',
	'el archivo de opciones de Java tiene una comilla sin cerrar': 'The Java options file has an unclosed quote',
	'Temurin cambió el formato de sus descargas': 'Temurin changed its download format',
	'la descarga de Java no trae una huella SHA-256 válida': 'The Java download does not include a valid SHA-256 checksum',

	// internal/mc/restart
	'max_wait_s y on_timeout solo se usan con when_empty': 'max_wait_s and on_timeout only apply with when_empty',
	'solo se usa con countdown': 'Only applies with countdown',
	'este Colmena no sabe actualizar así; usa restart o stop': 'This Colmena cannot update this way; use restart or stop',
	'el servidor no está encendido: no hay a quién avisar': 'The server is not running: there is no one to warn',
	'ya hay un apagado o un reinicio en marcha; cancélalo antes': 'A stop or restart is already in progress; cancel it first',
	'no hay ningún apagado ni reinicio en marcha': 'No stop or restart is in progress',
	'ya se está apagando: es tarde para cancelarlo': 'Already shutting down: too late to cancel',
	'el servidor se apagó mientras tanto': 'The server stopped in the meantime',
	'seguía habiendo gente al acabar el plazo, así que se dejó como estaba':
		'Players were still online when the wait timed out, so nothing was changed',

	// internal/mc/players (prepare & prefs)
	'el comando confirmado no coincide con el que se ejecutaría': 'The confirmed command does not match the one that would run',
	'esa acción no está en el catálogo': 'That action is not in the catalog',
	'esta acción no usa ese dato': 'This action does not use that parameter',
	'elige dos jugadores distintos': 'Choose two different players',
	'solo se admiten acciones del catálogo, sin repetir': 'Only catalog actions are allowed, with no duplicates',
	'El servidor está apagado: enciéndelo primero.': 'The server is stopped: start it first.',
	'El servidor se cayó: enciéndelo primero.': 'The server crashed: start it first.',
	'Está arrancando; espera a que termine.': 'It is starting; wait for it to finish.',
	'Se está apagando; espera a que termine.': 'It is shutting down; wait for it to finish.',
	'El servidor está encendido: apágalo primero.': 'The server is running: stop it first.',
	'El servidor ya está encendido.': 'The server is already running.',
	'Todavía no se sabe en qué estado está el servidor.': 'The server state is not known yet.',

	// internal/mc/content, versions, planner, recipes, perf, updates, push, instance, backup, task, props
	'este servidor no admite plugins ni mods; crea uno con Paper (plugins) o con Fabric o NeoForge (mods)':
		'This server does not support plugins or mods; create one with Paper (plugins) or Fabric or NeoForge (mods)',
	'la versión del cargador solo se elige con Fabric, Quilt, Forge o NeoForge':
		'Loader version can only be chosen for Fabric, Quilt, Forge or NeoForge',
	'ese software no existe': 'That server software does not exist',
	'esa versión del cargador no es válida; elige también la versión de Minecraft':
		'That loader version is not valid; also choose a Minecraft version',
	'elige una opción de la lista': 'Choose an option from the list',
	'un número entre 1 y 500': 'Must be a number between 1 and 500',
	'una versión como 1.21.11, o vacía para que elija Colmena':
		'Enter a version such as 1.21.11, or leave empty to let Colmena choose',
	'ese plan ya no existe; vuelve a armarlo': 'That plan no longer exists; build it again',
	'ese plan ya se está creando': 'That plan is already being created',
	'eso no está en el plan': 'That item is not in the plan',
	'lo que se instalaría cambió desde que lo viste, o no se confirmó: vuelve a mirarlo':
		'What would be installed changed since you reviewed it, or was not confirmed: review it again',
	'esa receta no existe': 'That recipe does not exist',
	'la receta no tiene eso': 'That recipe does not include that item',
	'esa actualización no existe': 'That update does not exist',
	'enciende el servidor antes: solo se puede medir en marcha': 'Start the server first: profiling only works while running',
	'sin spark no hay ningún perfil que subir': 'Without spark there is no profile to upload',
	'el servidor no conoce spark: revisa que se haya cargado en la consola':
		'The server does not recognize spark: check the console to make sure it loaded',
	'spark no contestó a tiempo; el servidor puede estar muy cargado': 'spark did not respond in time; the server may be under heavy load',
	'ya hay un perfil de spark en marcha que empezó otra persona; espera a que termine':
		'A spark profile started by someone else is already running; wait for it to finish',
	'el servidor se apagó mientras se medía': 'The server stopped while profiling',
	'este navegador no tiene los avisos activados': 'Notifications are not enabled in this browser',
	'no se pudo hablar con el servicio de avisos de tu navegador: comprueba que el equipo de Colmena tiene Internet':
		'Could not reach your browser’s push service: check that the Colmena machine has Internet access',
	'la dirección es demasiado larga': 'The URL is too long',
	'Colmena no conoce el servicio de avisos de este navegador': 'Colmena does not recognize this browser’s push service',
	'la clave no es válida': 'The key is not valid',
	'debe ser es o en': 'Must be es or en',
	'la instancia no existe': 'The server does not exist',
	'el nombre es obligatorio': 'Name is required',
	'la plantilla es obligatoria': 'Template is required',
	'no existe esa plantilla': 'That template does not exist',
	'esta plantilla no funciona en este sistema operativo': 'This template does not run on this operating system',
	'el nombre tiene caracteres no permitidos': 'Name contains disallowed characters',
	'zona horaria desconocida; usa un nombre como America/Bogota': 'Unknown time zone; use an IANA name such as America/Bogota',
	'el comando debe ser una sola línea sin caracteres de control': 'Command must be a single line with no control characters',
	'esta plantilla no tiene ese puerto': 'This template does not have that port',
	'no hay puertos libres cerca del habitual; elige uno': 'No free ports available near the default; choose one',
	'la plantilla no se puede cambiar': 'The template cannot be changed',
	'para cambiar la carpeta hay que mover la instancia': 'To change the folder, move the server',
	'apaga la instancia para cambiar variables, puertos o límites': 'Stop the server to change variables, ports or limits',
	'apaga la instancia antes de borrarla': 'Stop the server before deleting it',
	'no se pudo mover la carpeta a la papelera; cierra los programas que la estén usando':
		'Could not move the folder to the trash; close any programs using it',
	'apaga la instancia antes de reinstalar': 'Stop the server before reinstalling',
	'ya se está instalando': 'Already installing',
	'apaga el servidor antes de moverlo de carpeta': 'Stop the server before moving its folder',
	'el servidor ya está en esa carpeta': 'The server is already in that folder',
	'en este sistema los servidores van en la carpeta de datos': 'On this system, servers are stored in the data folder',
	'ahí están los datos o el programa de Colmena; elige una carpeta aparte':
		'That folder contains Colmena’s data or program files; choose a separate folder',
	'ahí se guardan copias de seguridad; elige una carpeta aparte': 'Backups are stored there; choose a separate folder',
	'esa carpeta ya es de otro servidor, o está dentro o alrededor de una que lo es':
		'That folder already belongs to another server, or overlaps with one',
	'no se puede leer esa carpeta': 'Cannot read that folder',
	'la carpeta no está vacía; elige una vacía o escribe el nombre de una nueva':
		'The folder is not empty; choose an empty one or enter a new folder name',
	'esa carpeta cambió o apunta a otro sitio': 'That folder changed or points somewhere else',
	'esta instancia no admite la portería': 'This server does not support “Ask before joining”',
	'no hay puertos libres para la portería': 'No free ports available for “Ask before joining”',
	'la IP real solo se puede pasar con la portería encendida': 'Real IP can only be passed while “Ask before joining” is on',
	'esta instancia no admite encenderse al entrar': 'This server does not support start on join',
	'esta instancia no se puede dormir ahora': 'This server cannot be put to sleep right now',
	'solo el dueño del servidor puede activar «encender al entrar»': 'Only the owner of the server can enable “start on join”',
	'no se pudo dejar el puerto atendido; mira la consola': 'Could not keep the port listening; check the console',
	'ya hay otra tarea en marcha en esta instancia; espera a que termine':
		'Another task is already running on this server; wait for it to finish',
	'la tarea no existe': 'The task does not exist',
	'la tarea ya terminó': 'The task has already finished',
	'la copia no existe': 'The backup does not exist',
	'esa copia no está terminada': 'That backup is not finished',
	'esa copia se está usando; espera a que termine la tarea': 'That backup is in use; wait for the task to finish',
	'ese ajuste no existe': 'That setting does not exist',
	'ese ajuste no se puede cambiar aquí': 'That setting cannot be changed here',
	'tiene caracteres no permitidos o es demasiado largo': 'Contains disallowed characters or is too long',
	'no puede acabar en una barra invertida': 'Cannot end with a backslash',
	'debe ser true o false': 'Must be true or false',
	'debe ser el nombre de una carpeta, sin rutas': 'Must be a folder name, with no path separators',
	'deben ser 40 cifras hexadecimales': 'Must be 40 hexadecimal characters'
};

function labelEn(label: string): string {
	return PARAM_LABELS_EN[label] ?? label;
}

export function translateApiErrorEn(text: string): string {
	if (!text) return text;
	if (EXACT_API_ERRORS_EN[text]) return EXACT_API_ERRORS_EN[text];
	if (text.startsWith('El perfil se sube a spark.lucko.me,')) return PERF_UPLOAD_NOTICE_EN;

	// auth
	let m = /^demasiados intentos; espera (\d+) minutos$/.exec(text);
	if (m) return `Too many attempts; wait ${m[1]} ${m[1] === '1' ? 'minute' : 'minutes'}`;
	m = /^la contraseña debe tener entre (\d+) y (\d+) caracteres$/.exec(text);
	if (m) return `Password must be between ${m[1]} and ${m[2]} characters`;

	// internal/api
	m = /^has pedido demasiados avisos de prueba; espera (\d+) s y vuelve a probar$/.exec(text);
	if (m) return `Too many test notifications requested; wait ${m[1]} s and try again`;
	m = /^has hecho demasiadas consultas a las tiendas de plugins y mods; espera (\d+) s y vuelve a probar$/.exec(text);
	if (m) return `Too many requests to the plugin and mod stores; wait ${m[1]} s and try again`;
	m = /^limit debe estar entre 1 y (\d+)$/.exec(text);
	if (m) return `Limit must be between 1 and ${m[1]}`;
	m = /^máximo (\d+) archivos por envío$/.exec(text);
	if (m) return `Maximum ${m[1]} files per upload`;
	m = /^lo enviado supera el máximo de (\d+) MB$/.exec(text);
	if (m) return `The upload exceeds the ${m[1]} MB maximum`;
	m = /^el archivo supera el máximo de (\d+) MB$/.exec(text);
	if (m) return `The file exceeds the ${m[1]} MB maximum`;
	m = /^el servidor respondió (\d+)$/.exec(text);
	if (m) return `The server responded with ${m[1]}`;
	m = /^debe ser un número entre 1 y (\d+)$/.exec(text);
	if (m) return `Must be a number between 1 and ${m[1]}`;
	m = /^solo el dueño del servidor puede cambiar (.+)$/.exec(text);
	if (m) return `Only the owner of the server can change ${m[1]}`;
	m = /^«(.+)» solo lo cambia la cuenta dueña de este equipo$/.exec(text);
	if (m) return `Only the machine owner changes “${m[1]}”`;
	m = /^sube una imagen PNG, JPG o GIF de hasta (\d+) MB y (\d+) píxeles de lado$/.exec(text);
	if (m) return `Upload a PNG, JPG or GIF image up to ${m[1]} MB and ${m[2]} pixels per side`;
	m = /^no se pudo instalar el servidor: (.+)$/.exec(text);
	if (m) return `Could not install the server: ${translateApiErrorEn(m[1])}`;
	m = /^no se cambió nada porque falló la copia previa: (.+)$/.exec(text);
	if (m) return `Nothing was changed because the pre-change backup failed: ${translateApiErrorEn(m[1])}`;
	m = /^el servicio de avisos de tu navegador respondió (\d+); apágalos y vuelve a activarlos$/.exec(text);
	if (m) return `Your browser’s push service responded with ${m[1]}; turn notifications off and enable them again`;

	// gate
	m = /^para quién es: hasta (\d+) caracteres, en una línea$/.exec(text);
	if (m) return `Recipient label: up to ${m[1]} characters, on one line`;
	m = /^ya hay (\d+) invitaciones sin usar; espera a que se usen o venzan$/.exec(text);
	if (m) return `There are already ${m[1]} unused invites; wait for them to be used or expire`;

	// files & archive
	m = /^el archivo supera (\d+) MB; descárgalo para verlo$/.exec(text);
	if (m) return `The file exceeds ${m[1]} MB; download it to view it`;
	m = /^el archivo supera (\d+) MB$/.exec(text);
	if (m) return `The file exceeds ${m[1]} MB`;
	m = /^ya hay algo en (.+); muévelo antes de restaurar$/.exec(text);
	if (m) return `Something already exists at ${m[1]}; move it before restoring`;
	m = /^elige entre 1 y (\d+) elementos$/.exec(text);
	if (m) return `Choose between 1 and ${m[1]} items`;
	m = /^el archivo comprimido tiene más de (\d+) elementos$/.exec(text);
	if (m) return `The archive contains more than ${m[1]} items`;
	m = /^el archivo comprimido tiene una ruta no permitida \((.+)\): (.+)$/.exec(text);
	if (m) return `The archive contains a disallowed path (${m[1]}): ${translateApiErrorEn(m[2])}`;
	m = /^(.+): hay un enlace simbólico en esa ruta$/.exec(text);
	if (m) return `${m[1]}: there is a symbolic link on that path`;
	m = /^(.+): ya hay un archivo con ese nombre$/.exec(text);
	if (m) return `${m[1]}: a file with that name already exists`;

	// netguard
	m = /^redirección rechazada: (.+)$/.exec(text);
	if (m) return `Redirect rejected: ${translateApiErrorEn(m[1])}`;

	// template
	m = /^el mínimo es (\d+) caracteres$/.exec(text);
	if (m) return `Minimum is ${m[1]} characters`;
	m = /^el máximo es (\d+) caracteres$/.exec(text);
	if (m) return `Maximum is ${m[1]} characters`;
	m = /^el mínimo es (-?\d+)$/.exec(text);
	if (m) return `Minimum is ${m[1]}`;
	m = /^el máximo es (-?\d+)$/.exec(text);
	if (m) return `Maximum is ${m[1]}`;
	m = /^debe ser uno de: \[(.+)\]$/.exec(text);
	if (m) return `Must be one of: ${m[1].split(' ').join(', ')}`;
	m = /^debe ser uno de: (.+)$/.exec(text);
	if (m) return `Must be one of: ${m[1]}`;
	m = /^ram_mb debe ser 0 \(sin límite\) o al menos (\d+)$/.exec(text);
	if (m) return `ram_mb must be 0 (no limit) or at least ${m[1]}`;

	// mc/java
	m = /^Temurin no publica Java (\d+) para este equipo; instálalo a mano o define su carpeta en JAVA_HOME$/.exec(text);
	if (m) return `Temurin does not publish Java ${m[1]} for this machine; install it manually or set JAVA_HOME`;
	m = /^no se pudo descargar Java (\d+) desde Adoptium ni desde los lanzamientos de GitHub; instala Java \d+ a mano o define su carpeta en JAVA_HOME \((.+); respaldo GitHub: (.+)\)$/.exec(text);
	if (m) return `Could not download Java ${m[1]} from Adoptium or GitHub releases; install Java ${m[1]} manually or set JAVA_HOME (${m[2]}; GitHub fallback: ${m[3]})`;
	m = /^la opción de Java (.+) no se admite$/.exec(text);
	if (m) return `Java option ${m[1]} is not allowed`;
	m = /^perfil de arranque desconocido: (.+)$/.exec(text);
	if (m) return `Unknown startup profile: ${m[1]}`;
	m = /^el archivo de opciones de Java contiene una opción no permitida: (.+)$/.exec(text);
	if (m) return `The Java options file contains a disallowed option: ${m[1]}`;
	m = /^el Java (\d+) descargado no funciona en este equipo$/.exec(text);
	if (m) return `The downloaded Java ${m[1]} does not work on this machine`;

	// curseforge, modrinth, hangar, feed, versions, content, library
	m = /^no se pudo preguntar a (.+)$/.exec(text);
	if (m) return `Could not reach ${m[1]}`;
	m = /^(.+) no acepta esa clave; cópiala entera de console\.curseforge\.com$/.exec(text);
	if (m) return `${m[1]} rejected that key; copy the full key from console.curseforge.com`;
	m = /^(.+) rechazó la clave guardada; la cuenta dueña del equipo puede cambiarla en Ajustes$/.exec(text);
	if (m) return `${m[1]} rejected the saved key; the machine owner can change it in Settings`;
	m = /^(.+) pide una clave propia y todavía no la has puesto; la cuenta dueña del equipo puede guardarla en Ajustes$/.exec(text);
	if (m) return `${m[1]} requires your own API key and none is set yet; the machine owner can save it in Settings`;
	m = /^eso no parece una clave de ([^;]+); cópiala entera de console\.curseforge\.com$/.exec(text);
	if (m) return `That does not look like a ${m[1]} key; copy the full key from console.curseforge.com`;
	m = /^eso no parece una clave de (.+)$/.exec(text);
	if (m) return `That does not look like a ${m[1]} key`;
	m = /^(.+) respondió (\d+)$/.exec(text);
	if (m) return `${m[1]} responded with ${m[2]}`;
	m = /^no se pudo consultar ([^;]+); revisa la conexión a Internet e inténtalo otra vez \((.+)\)$/.exec(text);
	if (m) return `Could not reach ${m[1]}; check your Internet connection and try again (${m[2]})`;
	m = /^(.+) no tiene ninguna versión estable ahora mismo$/.exec(text);
	if (m) return `${m[1]} has no stable release right now`;
	m = /^no existe (.+) (.+) para Minecraft (.+)$/.exec(text);
	if (m) return `${m[1]} ${m[2]} does not exist for Minecraft ${m[3]}`;
	m = /^la respuesta de (.+) apunta a una descarga que Colmena no reconoce$/.exec(text);
	if (m) return `${m[1]}’s response points to a download Colmena does not recognize`;
	m = /^no hay (.+); elige otra versión de la lista$/.exec(text);
	if (m) return `${m[1]} is not available; choose another version from the list`;
	m = /^(.+) todavía no tiene una compilación estable; elige una versión anterior$/.exec(text);
	if (m) return `${m[1]} does not have a stable build yet; choose an earlier version`;

	// restart
	m = /^debe estar entre (\d+) y (\d+) segundos$/.exec(text);
	if (m) return `Must be between ${m[1]} and ${m[2]} seconds`;

	// players prepare
	m = /^el comando confirmado no coincide con el que se ejecutaría: (.+)$/.exec(text);
	if (m) return `The confirmed command does not match the one that would run: ${m[1]}`;
	m = /^([^:]+): falta este dato$/.exec(text);
	if (m) return `${labelEn(m[1])}: required`;
	m = /^([^:]+): no es un nombre de Minecraft válido$/.exec(text);
	if (m) return `${labelEn(m[1])}: not a valid Minecraft username`;
	m = /^([^:]+): elige una opción de la lista$/.exec(text);
	if (m) return `${labelEn(m[1])}: choose an option from the list`;
	m = /^([^:]+): escribe un id como minecraft:stone$/.exec(text);
	if (m) return `${labelEn(m[1])}: enter an ID such as minecraft:stone`;
	m = /^([^:]+): un número entre (\d+) y (\d+)$/.exec(text);
	if (m) return `${labelEn(m[1])}: must be a number between ${m[2]} and ${m[3]}`;
	m = /^([^:]+): una sola línea de texto normal, de hasta (\d+) caracteres$/.exec(text);
	if (m) return `${labelEn(m[1])}: must be a single line of plain text, up to ${m[2]} characters`;

	// planner, recipes, perf, updates, instance, backup, props
	m = /^antes de seguir hay que aceptar: (.+)$/.exec(text);
	if (m) return `Before continuing you must accept: ${m[1]}`;
	m = /^no se sabe qué versiones de (.+) hay; prueba más tarde$/.exec(text);
	if (m) return `Could not determine which versions of ${m[1]} are available; try again later`;
	m = /^(.+) no tiene una versión estable para Minecraft ([^;]+); la más nueva es (.+)$/.exec(text);
	if (m) return `${m[1]} has no stable release for Minecraft ${m[2]}; the newest is ${m[3]}`;
	m = /^la receta «(.+)» no es para (.+)$/.exec(text);
	if (m) return `The recipe “${m[1]}” is not for ${m[2]}`;
	m = /^no se puede instalar spark aquí\. (.+)$/.exec(text);
	if (m) return `Cannot install spark here. ${m[1]}`;
	m = /^spark no tiene ninguna versión para (.+)$/.exec(text);
	if (m) return `spark has no version for ${m[1]}`;
	m = /^debe estar entre 0 \(todas\) y (\d+)$/.exec(text);
	if (m) return `Must be between 0 (keep all) and ${m[1]}`;
	m = /^debe estar entre (-?\d+) y (-?\d+)$/.exec(text);
	if (m) return `Must be between ${m[1]} and ${m[2]}`;
	m = /^el nombre debe tener entre 1 y (\d+) caracteres$/.exec(text);
	if (m) return `Name must be between 1 and ${m[1]} characters`;
	m = /^cada etiqueta debe tener entre 1 y (\d+) caracteres$/.exec(text);
	if (m) return `Each tag must be between 1 and ${m[1]} characters`;
	m = /^máximo (\d+) etiquetas$/.exec(text);
	if (m) return `Maximum ${m[1]} tags`;
	m = /^el comando debe tener entre 1 y (\d+) caracteres$/.exec(text);
	if (m) return `Command must be between 1 and ${m[1]} characters`;
	m = /^el puerto debe estar entre (\d+) y (\d+)$/.exec(text);
	if (m) return `Port must be between ${m[1]} and ${m[2]}`;
	m = /^entre 0 \(no apagar\) y (\d+) minutos$/.exec(text);
	if (m) return `Must be between 0 (never stop) and ${m[1]} minutes`;
	m = /^el nombre debe tener como máximo (\d+) caracteres normales$/.exec(text);
	if (m) return `Name must be at most ${m[1]} plain characters`;
	m = /^Minecraft (.+) no tiene ese ajuste en server\.properties$/.exec(text);
	if (m) return `Minecraft ${m[1]} does not have that setting in server.properties`;
	m = /^(.+): (ya existe un archivo con ese nombre|ya hay una carpeta con ese nombre|no se puede escribir sobre un enlace simbólico)$/.exec(text);
	if (m) return `${m[1]}: ${EXACT_API_ERRORS_EN[m[2]]}`;

	return translateSavedErrorEn(text);
}
