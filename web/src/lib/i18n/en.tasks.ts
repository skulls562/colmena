// Traducciones al inglés de pasos de tareas, mensajes de cierre y errores guardados:
// - `internal/task`, `internal/backup`, `internal/files`, `internal/instance`, `internal/schedule`
// - `internal/mc/modpack`, `internal/mc/content`, `internal/mc/worlds`, `internal/mc/server`

import { TASK_STEPS_EN } from './en.upkeep';

export type TaskTextFn = string | ((p: Record<string, string>) => string | undefined);

export const CODED_STEPS_EN: Record<string, TaskTextFn> = {
	'backup.step.save_game': 'Asking the game to save',
	'backup.step.cloud_pack': 'Preparing what gets uploaded',
	'backup.step.cloud_upload': (p) => `Uploading to ${p.provider ?? 'the cloud'}`,
	'backup.step.cloud_download': (p) => `Downloading from ${p.provider ?? 'the cloud'}`,
	'sync.step.check': 'Checking whether it runs on another computer',
	'sync.step.compare': 'Comparing the files',
	'sync.step.aside': 'Setting aside what this computer has',
	'sync.step.place': 'Placing the files',
	'sync.step.download': 'Downloading the latest from the cloud',
	'backup.step.measure': 'Calculating size',
	'backup.step.copy': 'Copying',
	'backup.step.check_archive': 'Checking the archive',
	'backup.step.check_files': 'Checking each file',
	'backup.step.extract': 'Extracting',
	'backup.step.stop_instance': 'Stopping the server',
	'backup.step.place_files': 'Placing files',
	'files.step.copy': 'Copying',
	'files.step.compress': 'Compressing',
	'files.step.extract': 'Extracting',
	'instance.move.step.scan': 'Inspecting files',
	'instance.move.step.copy': 'Copying',
	'instance.move.step.verify': 'Verifying the copy',
	'instance.move.step.cleanup': 'Removing the previous folder',
	'modpack.step.download': (p) =>
		p.n && p.size ? `Downloading ${p.n} ${p.n === '1' ? 'file' : 'files'} (${p.size})` : undefined,
	'modpack.step.extract': 'Extracting configuration',
	'modpack.step.separate': 'Separating client-only mods',
	'modpack.step.place': 'Placing files',
	'modpack.step.adopt': 'Recognizing mods',
	'content.step.resolve': 'Checking what is needed',
	'content.step.download': (p) => (p.n ? `Downloading ${p.n} ${p.n === '1' ? 'file' : 'files'}` : undefined),
	'content.step.place': 'Placing files',
	'content.step.check_updates': 'Checking for new versions',
	'worlds.step.extract': 'Extracting the world'
};

const EXACT_STEPS_EN: Record<string, string> = {
	...TASK_STEPS_EN,
	'Pidiendo al juego que guarde': 'Asking the game to save',
	Copiando: 'Copying',
	'Comprobando el archivo': 'Checking the archive',
	'Comprobando cada archivo': 'Checking each file',
	Extrayendo: 'Extracting',
	'Apagando la instancia': 'Stopping the server',
	'Colocando los archivos': 'Placing files',
	Comprimiendo: 'Compressing',
	'Mirando los archivos': 'Inspecting files',
	'Comprobando la copia': 'Verifying the copy',
	'Borrando la carpeta de antes': 'Removing the previous folder',
	'Extrayendo la configuración': 'Extracting configuration',
	'Separando los mods de cliente': 'Separating client-only mods',
	'Reconociendo los mods': 'Recognizing mods',
	'Buscando lo que hace falta': 'Checking what is needed',
	'Buscando versiones nuevas': 'Checking for new versions',
	'Extrayendo el mundo': 'Extracting the world',
	'Vaciando la papelera': 'Emptying trash',
	Conectando: 'Connecting',
	Descargando: 'Downloading',
	'Descargando servidor': 'Downloading server',
	'Cambiando el mundo': 'Switching the world',
	Comprobando: 'Checking',
	'Comprobando las actualizaciones': 'Checking updates',
	Preparando: 'Preparing',
	'Haciendo una copia antes de tocar nada': 'Taking a backup before making changes',
	'Aplicando el cambio': 'Applying the change',
	'Volviendo a la copia anterior': 'Reverting to the earlier backup',
	'Restaurando la copia': 'Restoring the backup'
};

export function translateStepTextEn(step: string): string {
	if (!step) return step;
	const numbered = /^(\d+\/\d+)\s+(.+)$/.exec(step);
	if (numbered) {
		const body = translateStepTextEn(numbered[2]);
		return body === numbered[2] ? step : `${numbered[1]} ${body}`;
	}
	if (EXACT_STEPS_EN[step]) return EXACT_STEPS_EN[step];
	let m = /^Descargando (\d+) archivos \((.+)\)$/.exec(step);
	if (m) return `Downloading ${m[1]} ${m[1] === '1' ? 'file' : 'files'} (${m[2]})`;
	m = /^Descargando (\d+) archivos?$/.exec(step);
	if (m) return `Downloading ${m[1]} ${m[1] === '1' ? 'file' : 'files'}`;
	m = /^Descargando (.+)$/.exec(step);
	if (m) return `Downloading ${m[1]}`;
	m = /^Instalando (.+)$/.exec(step);
	if (m) return `Installing ${m[1]}`;
	m = /^Buscando (.+)$/.exec(step);
	if (m) return `Looking up ${m[1]}`;
	m = /^Descargar (.+)$/.exec(step);
	if (m) return `Downloading ${m[1]}`;
	m = /^Extraer (.+)$/.exec(step);
	if (m) return `Extracting ${m[1]}`;
	m = /^Escribir (.+)$/.exec(step);
	if (m) return `Writing ${m[1]}`;
	return step;
}

export const CODED_MESSAGES_EN: Record<string, TaskTextFn> = {
	'backup.msg.warnings': (p) =>
		p.n ? `Backup finished with ${p.n} ${p.n === '1' ? 'warning' : 'warnings'}` : undefined,
	'backup.msg.restored_leftovers':
		'Restored; leftovers from the previous files will be deleted when Colmena restarts',
	'loan.msg.beside': (p) =>
		p.name ? `What came back does not fit what is here, so it was not touched. The return is in another server: “${p.name}”` : undefined,
	'files.msg.skipped_special': 'Skipped symlinks or special files from the archive',
	'instance.move.msg.leftover': (p) =>
		p.dir
			? `The server is now in its new folder, but the previous one could not be completely removed: ${p.dir}. Colmena will try again on next startup.`
			: undefined
};

export function translateTaskMessageEn(text: string): string {
	if (!text) return text;
	if (text === 'Restaurada; los restos de lo anterior se borrarán al reiniciar Colmena') {
		return CODED_MESSAGES_EN['backup.msg.restored_leftovers'] as string;
	}
	if (text === 'Se omitieron enlaces o archivos especiales del archivo comprimido') {
		return CODED_MESSAGES_EN['files.msg.skipped_special'] as string;
	}
	if (text === 'La instancia de pruebas está lista. Enciéndela cuando quieras.') {
		return 'The test server is ready. Start it whenever you want.';
	}
	let m = /^La copia terminó con (\d+) avisos?$/.exec(text);
	if (m) return `Backup finished with ${m[1]} ${m[1] === '1' ? 'warning' : 'warnings'}`;
	m = /^El servidor ya está en su carpeta nueva, pero la de antes no se pudo borrar del todo: (.+)\. Colmena lo intentará otra vez al arrancar\.$/.exec(text);
	if (m) {
		return `The server is now in its new folder, but the previous one could not be completely removed: ${m[1]}. Colmena will try again on next startup.`;
	}
	// Resumen compuesto de `modpack.Outcome.Summary()`.
	m = /^(.+): (\d+) mods instalados\.(.*)$/.exec(text);
	if (m) {
		const n = m[2];
		let out = `${m[1]}: ${n} ${n === '1' ? 'mod' : 'mods'} installed.`;
		let rest = m[3];
		rest = rest.replace(
			/ Se dejaron fuera (\d+) que son solo para el cliente; la lista está en la revisión\./,
			(_, k: string) => ` Left out ${k} client-only ${k === '1' ? 'mod' : 'mods'}; the list is in Audit.`
		);
		rest = rest.replace(
			' No se pudo preguntar a la tienda de qué lado es cada mod: mira la revisión antes de encenderlo.',
			' Could not ask the store which side each mod runs on: check Audit before starting it.'
		);
		rest = rest.replace(
			/ No se instalaron (\d+) programas o guiones que traía\./,
			(_, k: string) => ` Skipped ${k} bundled ${k === '1' ? 'program or script' : 'programs or scripts'}.`
		);
		rest = rest.replace(
			/ Faltan (\d+) mods que hay que descargar a mano; mira la revisión\./,
			(_, k: string) => ` ${k} ${k === '1' ? 'mod must' : 'mods must'} be downloaded manually; check Audit.`
		);
		out += rest;
		return out;
	}
	return text;
}

function translateJoinAnd(list: string): string {
	return list.replace(/ y ([^,]+)$/, ' and $1').replace(/«([^»]+)»/g, '“$1”');
}

export const CODED_ERRORS_EN: Record<string, TaskTextFn> = {
	'task.canceled': 'Canceled',
	'task.internal': 'Something failed on the server; check its log',
	'backup.err.interrupted': 'Colmena closed before finishing the backup',
	'backup.err.damaged': 'The backup is damaged: its contents do not match its checksums',
	'backup.err.missing_file': 'The backup file is missing',
	'schedule.err.interrupted': 'Colmena closed before it finished',
	'schedule.err.missed': 'Colmena was not running at that time',
	'schedule.err.overlap': 'The previous run had not finished yet',
	'instance.err.missing_template': (p) => (p.template ? `Missing template “${p.template}”` : undefined),
	'instance.err.bad_config': (p) => (p.error ? `Check the configuration: ${p.error}` : undefined),
	'instance.err.missing_port': (p) => (p.port ? `Port “${p.port}” has not been assigned` : undefined),
	'instance.err.missing_dir': 'Its folder was not found on startup; reconnect its drive and restart Colmena',
	'instance.err.start_failed': (p) => (p.error ? `Could not start: ${translateSavedErrorEn(p.error)}` : undefined),
	'instance.err.oom': 'Shut down because it ran out of its memory limit',
	'instance.err.unexpected_exit': (p) => (p.code ? `Exited unexpectedly (code ${p.code})` : undefined)
};

const EXACT_ERRORS_EN: Record<string, string> = {
	cancelada: 'Canceled',
	'se canceló': 'Canceled',
	'algo falló en el servidor; revisa su registro': 'Something failed on the server; check its log',
	'Colmena se está cerrando': 'Colmena is shutting down',
	'Colmena se cerró antes de terminar la copia': 'Colmena closed before finishing the backup',
	'la copia está dañada: su contenido no coincide con sus huellas': 'The backup is damaged: its contents do not match its checksums',
	'el archivo de la copia no está en el disco': 'The backup file is missing from disk',
	'Colmena se cerró antes de que terminara': 'Colmena closed before it finished',
	'Colmena no estaba en marcha a esa hora': 'Colmena was not running at that time',
	'la ejecución anterior no había terminado': 'The previous run had not finished yet',
	'no se encontró su carpeta al arrancar; conecta su disco y reinicia Colmena':
		'Its folder was not found on startup; reconnect its drive and restart Colmena',
	'se cerró porque agotó su límite de memoria': 'Shut down because it ran out of its memory limit',
	'una restauración quedó a medias; cierra los programas que usen la carpeta de la instancia y reinicia Colmena para terminarla':
		'A restore was left unfinished; close any programs using the server folder and restart Colmena to finish it',
	'no queda espacio en el disco': 'Not enough free disk space',
	'no hay espacio libre suficiente en el disco': 'Not enough free disk space',
	'el archivo está siendo usado por otro programa': 'The file is in use by another program',
	'sin permiso para acceder a ese archivo': 'Permission denied for that file',
	'el archivo no existe': 'The file does not exist',
	'ya existe algo con ese nombre': 'Something with that name already exists',
	'los enlaces no se copian': 'Symlinks are not copied',
	'no se encuentra la carpeta de este servidor; conecta su disco o revisa que siga donde estaba':
		'Cannot find this server’s folder; reconnect its drive or check that it is still in the same place',
	'la instancia no llegó a encenderse': 'The server failed to finish starting',
	'la instancia no está encendida': 'The server is not running',
	'la instancia ya está encendida': 'The server is already running',
	'la instancia ya está apagada': 'The server is already stopped',
	'la instalación no está lista': 'Installation is not ready yet',
	'el juego no está atendiendo su consola': 'The game is not responding to its console',
	'se agotó el tiempo esperando a que quedara vacío': 'Timed out waiting for the server to empty',
	'se canceló el reinicio': 'The restart was canceled',
	'el servidor se cerró antes de tiempo': 'The server shut down early',
	'apaga el servidor antes: no se puede cambiar un plugin o mod que está en uso':
		'Stop the server first: cannot change a plugin or mod while it is in use',
	'el servidor cambió mientras se preparaba el modpack; vuelve a empezar':
		'The server changed while preparing the modpack; start over',
	'el instalador terminó, pero no dejó el servidor donde se esperaba':
		'The installer finished, but did not leave the server where expected',
	'los archivos cambiaron durante la copia; el servidor sigue donde estaba. Cierra lo que los esté usando y repite':
		'Files changed during the copy; the server is still in its previous folder. Close whatever is using them and try again',
	'para usar un servidor de Minecraft tienes que aceptar el EULA de Mojang: https://aka.ms/MinecraftEULA':
		'To run a Minecraft server you must accept the Mojang EULA: https://aka.ms/MinecraftEULA',
	'ese archivo no trae ningún mundo: falta level.dat': 'That archive does not contain a world: level.dat is missing',
	'su level.dat está dañado o no es de Minecraft Java': 'Its level.dat is damaged or not from Minecraft Java',
	'no se pudo crear la instancia de pruebas': 'Could not create the test server',
	'no hay ningún cambio que deshacer': 'There is no change to undo',
	'eso no está instalado': 'That is not installed',
	'hay una operación con sus archivos en marcha; espera a que termine':
		'A file operation is already in progress; wait for it to finish',
	'espera a que termine la instalación': 'Wait for the installation to finish',
	'se está restaurando una copia de seguridad': 'A backup is being restored',
	'se está moviendo de carpeta': 'The server is being moved to another folder',
	'la carpeta nueva no está completa; se conserva la anterior': 'The new folder is incomplete; keeping the previous one',
	'su disco no está conectado': 'Its drive is not connected',
	'no tiene ninguna versión que sirva': 'Has no compatible version',
	'la carpeta del mundo es un enlace o un archivo, no una carpeta': 'The world folder is a symlink or file, not a directory',
	'la carpeta de paquetes de datos no es una carpeta válida': 'The datapacks folder is not a valid directory'
};

export function translateSavedErrorEn(text: string): string {
	if (!text) return text;
	if (EXACT_ERRORS_EN[text]) return EXACT_ERRORS_EN[text];
	let m = /^no se pudo encender: (.+)$/.exec(text);
	if (m) return `Could not start: ${translateSavedErrorEn(m[1])}`;
	m = /^no se restauró nada porque falló la copia previa: (.+)$/.exec(text);
	if (m) return `Nothing was restored because the pre-restore backup failed: ${translateSavedErrorEn(m[1])}`;
	m = /^no hay espacio en el disco de copias: hacen falta hasta (\d+) MB y quedan (\d+) MB$/.exec(text);
	if (m) return `Not enough space on the backup drive: up to ${m[1]} MB needed, ${m[2]} MB free`;
	m = /^no hay espacio suficiente en el disco: hacen falta (\d+) MB y quedan (\d+) MB$/.exec(text);
	if (m) return `Not enough free disk space: ${m[1]} MB needed, ${m[2]} MB free`;
	m = /^se cerró de forma inesperada \(código (-?\d+)\)$/.exec(text);
	if (m) return `Exited unexpectedly (code ${m[1]})`;
	m = /^falta la plantilla «(.+)»$/.exec(text);
	if (m) return `Missing template “${m[1]}”`;
	m = /^revisa la configuración: (.+)$/.exec(text);
	if (m) return `Check the configuration: ${m[1]}`;
	m = /^falta asignar el puerto «(.+)»$/.exec(text);
	if (m) return `Port “${m[1]}” has not been assigned`;
	m = /^la plantilla no funciona en (.+)$/.exec(text);
	if (m) return `This template does not run on ${m[1]}`;
	m = /^falta Java (\d+); vuelve a instalar el servidor y Colmena lo descarga$/.exec(text);
	if (m) return `Java ${m[1]} is missing; reinstall the server and Colmena will download it`;
	m = /^el límite de RAM de la instancia \((\d+) MB\) es muy bajo; súbelo al menos a (\d+) MB$/.exec(text);
	if (m) return `The server’s RAM limit (${m[1]} MB) is too low; raise it to at least ${m[2]} MB`;
	m = /^el mundo ya se usó con Minecraft (.+) y abrirlo con (.+) lo estropearía; restaura una copia anterior o crea otra instancia$/.exec(text);
	if (m) {
		return `The world was already used with Minecraft ${m[1]} and opening it with ${m[2]} would corrupt it; restore an earlier backup or create another server`;
	}
	m = /^ese mundo se guardó con Minecraft (.+) y este servidor es (.+): abrirlo lo estropearía\. Actualiza antes el servidor$/.exec(text);
	if (m) {
		return `That world was saved with Minecraft ${m[1]} and this server is ${m[2]}: opening it would corrupt it. Update the server first`;
	}
	m = /^ya hay un mundo «(.+)»; confirma que quieres sustituirlo \(antes se hace una copia\)$/.exec(text);
	if (m) return `There is already a world named “${m[1]}”; confirm that you want to replace it (a backup is saved first)`;
	m = /^el mundo «(.+)» ya tiene paquetes de datos; confirma que quieres sustituirlo \(antes se hace una copia\)$/.exec(text);
	if (m) return `The world “${m[1]}” already has datapacks; confirm that you want to replace it (a backup is saved first)`;
	m = /^ese mundo ya tiene «(.+)»; confirma que quieres cambiarlo$/.exec(text);
	if (m) return `That world already has “${m[1]}”; confirm that you want to replace it`;
	m = /^«(.+)» es un enlace o un archivo especial, que no se puede mover con seguridad; quítalo antes$/.exec(text);
	if (m) return `“${m[1]}” is a symlink or special file that cannot be safely moved; remove it first`;
	m = /^la copia de «(.+)» no salió igual; el servidor sigue donde estaba\. Revisa el disco$/.exec(text);
	if (m) return `The copy of “${m[1]}” did not match; the server is still in its previous folder. Check the drive`;
	m = /^el modpack trae un archivo donde hay una carpeta: (.+)$/.exec(text);
	if (m) return `The modpack includes a file where a folder exists: ${m[1]}`;
	m = /^«(.+)» es solo para el cliente, según su propio archivo: en el servidor no hace nada\. Tus jugadores lo instalan en su juego$/.exec(text);
	if (m) return `“${m[1]}” is client-only according to its own manifest: it does nothing on the server. Your players install it in their own game`;
	m = /^«(.+)» es solo para el cliente: no sirve en un servidor y puede impedir que arranque\. Tus jugadores lo instalan en su juego$/.exec(text);
	if (m) return `“${m[1]}” is client-only: it does not work on a server and may stop it from starting. Your players install it in their own game`;
	m = /^«(.+)» no es para ([^:]+): está hecho para (.+)$/.exec(text);
	if (m) return `“${m[1]}” is not for ${m[2]}: it is made for ${translateJoinAnd(m[3])}`;
	m = /^«(.+)» no es para ([^:]+): no trae la ficha de ningún plugin ni mod$/.exec(text);
	if (m) return `“${m[1]}” is not for ${m[2]}: it does not contain a plugin or mod manifest`;
	m = /^«(.+)» hace falta para (.+); quítalo también o confirma que quieres seguir$/.exec(text);
	if (m) return `“${m[1]}” is required by ${translateJoinAnd(m[2])}; remove them too or confirm that you want to continue`;
	m = /^«(.+)» ya está en (.+); quítalo antes de instalar otro$/.exec(text);
	if (m) return `“${m[1]}” is already in ${m[2]}; remove it before installing another`;
	m = /^hay dos archivos distintos que se llaman (.+)$/.exec(text);
	if (m) return `Two different files are both named ${m[1]}`;
	m = /^la copia guardada de «(.+)» cambió o está dañada; instálalo otra vez desde la tienda$/.exec(text);
	if (m) return `The saved copy of “${m[1]}” changed or is damaged; install it again from the store`;
	m = /^«(.+)» no está instalado$/.exec(text);
	if (m) return `“${m[1]}” is not installed`;
	m = /^«(.+)» ya está instalado \((.+)\)$/.exec(text);
	if (m) return `“${m[1]}” is already installed (${m[2]})`;
	m = /^«(.+)» necesita algo que ya no está en ([^(]+) \(([^)]+)\); instálalo a mano antes$/.exec(text);
	if (m) return `“${m[1]}” needs something no longer on ${m[2]} (${m[3]}); install it manually first`;
	m = /^eso no existe en (.+)$/.exec(text);
	if (m) return `That does not exist on ${m[1]}`;
	m = /^esa versión de «(.+)» no es para (.+)$/.exec(text);
	if (m) return `That version of “${m[1]}” is not for ${m[2]}`;
	m = /^«(.+)» necesita «(.+)», que no tiene ninguna versión para (.+)$/.exec(text);
	if (m) return `“${m[1]}” requires “${m[2]}”, which has no version for ${m[3]}`;
	m = /^«(.+)» no tiene ninguna versión para (.+)$/.exec(text);
	if (m) return `“${m[1]}” has no version for ${m[2]}`;
	m = /^«(.+)» no funciona junto a «(.+)»; quita uno de los dos$/.exec(text);
	if (m) return `“${m[1]}” does not work alongside “${m[2]}”; remove one of them`;
	m = /^el autor de «(.+)», que necesita «(.+)» no deja que lo descargue un programa: bájalo de (.+) y súbelo aquí$/.exec(text);
	if (m) return `The author of “${m[1]}” (required by “${m[2]}”) does not allow automated downloads: download it from ${m[3]} and upload it here`;
	m = /^el autor de «(.+)» no deja que lo descargue un programa: bájalo de (.+) y súbelo aquí$/.exec(text);
	if (m) return `The author of “${m[1]}” does not allow automated downloads: download it from ${m[2]} and upload it here`;
	m = /^el autor de (.+) no deja que lo descargue un programa: bájalo de (.+) y súbelo aquí$/.exec(text);
	if (m) return `The author of ${m[1]} does not allow automated downloads: download it from ${m[2]} and upload it here`;
	m = /^instalar esto arrastra más de (\d+) archivos; hazlo por partes$/.exec(text);
	if (m) return `Installing this pulls in more than ${m[1]} files; do it in smaller batches`;
	m = /^el puerto (\d+) ya lo usa (.+)$/.exec(text);
	if (m) return `Port ${m[1]} is already used by ${m[2].replace(/«([^»]+)»/g, '“$1”')}`;
	return text;
}
