// Traducciones al inglés de avisos de copias, aislamiento, modpacks, contenido, mundos
// y líneas «system» de la consola.

import { translateSavedErrorEn, translateStepTextEn, type TaskTextFn } from './en.tasks';

/** Nombres que pone Colmena (internal/backup, internal/tandem, internal/api/minecraft_worlds.go, internal/mc). */
export const BACKUP_NAMES_EN: Record<string, string> = {
	'Antes de restaurar': 'Before restoring',
	'Antes de sincronizar': 'Before syncing',
	'Antes de la devolución': 'Before the return',
	'Antes de reiniciar el mundo': 'Before resetting the world',
	'Antes de subir un mundo': 'Before uploading a world',
	'Copia aparte': 'Separate copy',
	'De otro equipo': 'From another computer',
	'Para la instancia de pruebas': 'For the test server'
};

export const BACKUP_WARNINGS_EN: Record<string, TaskTextFn> = {
	'backup.warn.hot_no_hook':
		'Backed up while the game was running and the template cannot ask it to save',
	'backup.warn.hook_unconfirmed': (p) =>
		p.command ? `The game did not confirm “${p.command}”; the backup may have half-written data` : undefined,
	'backup.warn.skip_utf8': (p) =>
		p.path ? `${p.path}: filename is not valid UTF-8 and was skipped` : undefined,
	'backup.warn.skip_special': (p) =>
		p.path ? `${p.path}: symlink or special file, skipped` : undefined,
	'backup.warn.started_during':
		'The server started while being backed up; the backup may have half-written data',
	'backup.warn.changed': (p) =>
		p.path ? `${p.path}: changed while being backed up` : undefined,
	'backup.warn.skip_locked': (p) =>
		p.path ? `${p.path}: locked by the game and was skipped` : undefined,
	'backup.warn.redacted': (p) =>
		p.path ? `${p.path}: passwords and keys were left out` : undefined
};

export function translateBackupWarningEn(text: string): string {
	if (!text) return text;
	if (text === 'se copió con el juego encendido y la plantilla no sabe pedirle que guarde') {
		return BACKUP_WARNINGS_EN['backup.warn.hot_no_hook'] as string;
	}
	if (text === 'la instancia se encendió mientras se copiaba; la copia puede tener datos a medias') {
		return BACKUP_WARNINGS_EN['backup.warn.started_during'] as string;
	}
	let m = /^el juego no confirmó «(.+)»; la copia puede tener datos a medias$/.exec(text);
	if (m) return `The game did not confirm “${m[1]}”; the backup may have half-written data`;
	m = /^(.+): el nombre no es UTF-8 y no se copió$/.exec(text);
	if (m) return `${m[1]}: filename is not valid UTF-8 and was skipped`;
	m = /^(.+): es un enlace o un archivo especial y no se copió$/.exec(text);
	if (m) return `${m[1]}: symlink or special file, skipped`;
	m = /^(.+): cambió mientras se copiaba$/.exec(text);
	if (m) return `${m[1]}: changed while being backed up`;
	m = /^(.+): el juego lo tiene bloqueado y no se copió$/.exec(text);
	if (m) return `${m[1]}: locked by the game and was skipped`;
	return text;
}

function translateConfinementDetailEn(detail: string): string {
	if (detail === 'Landlock está apagado en este núcleo (falta «landlock» en la opción lsm= de arranque)') {
		return 'Landlock is disabled in this kernel (“landlock” is missing from the boot lsm= option)';
	}
	let m = /^el núcleo no tiene Landlock, que llegó con Linux 5\.13 y aquí hace falta el de 5\.19: (.+)$/.exec(detail);
	if (m) return `This kernel lacks Landlock (added in Linux 5.13; 5.19 is required here): ${m[1]}`;
	m = /^el Landlock de este núcleo es la versión (\d+) y hace falta la (\d+) \(Linux 5\.19\)$/.exec(detail);
	if (m) return `This kernel’s Landlock is version ${m[1]}, while version ${m[2]} (Linux 5.19) is required`;
	return detail;
}

export function translateInstanceWarningEn(text: string): string {
	if (!text) return text;
	if (text === 'este sistema no tiene aislamiento de recursos: los límites de RAM y CPU no se aplican') {
		return 'This system has no resource isolation: RAM and CPU limits are not enforced';
	}
	if (
		text ===
		'este juego corre confinado, pero con este núcleo un plugin malicioso aún podría vaciar archivos de Colmena sin leerlos; se arregla con Linux 6.2 o posterior'
	) {
		return 'This game runs confined, but on this kernel a malicious plugin could still truncate Colmena files without reading them; fixed in Linux 6.2 or newer';
	}
	if (
		text ===
		'este juego no corre confinado porque Colmena se arrancó con --no-confine: sus plugins y mods pueden leer los datos de Colmena y los de otras instancias'
	) {
		return 'This game is not confined because Colmena was started with --no-confine: its plugins and mods can read Colmena’s data and other servers’ files';
	}
	let m = /^este juego no corre confinado: sus plugins y mods pueden leer los datos de Colmena y los de otras instancias\. (.+)$/.exec(text);
	if (m) {
		return `This game is not confined: its plugins and mods can read Colmena’s data and other servers’ files. ${translateConfinementDetailEn(m[1])}`;
	}
	m = /^Windows no permitió limitar la CPU de esta instancia: (.+)$/.exec(text);
	if (m) return `Windows did not allow limiting this server’s CPU: ${m[1]}`;
	m = /^sin cgroups v2, los límites de RAM y CPU no se aplican: (.+)$/.exec(text);
	if (m) {
		const why = m[1] === 'el sistema no usa cgroups v2' ? 'this system does not use cgroups v2' : m[1];
		return `Without cgroups v2, RAM and CPU limits are not enforced: ${why}`;
	}
	m = /^no se pudo crear el cgroup de la instancia: (.+)$/.exec(text);
	if (m) return `Could not create the server’s cgroup: ${m[1]}`;
	m = /^la instancia corre fuera de su cgroup: (.+)$/.exec(text);
	if (m) return `The server is running outside its cgroup: ${m[1]}`;
	m = /^no se pudo aplicar el límite ([^:]+): (.+)$/.exec(text);
	if (m) return `Could not apply the ${m[1]} limit: ${m[2]}`;
	m = /^«(.+)» es un enlace a (.+) y el juego, confinado a su carpeta, no puede abrirlo: mueve ahí los archivos o monta esa carpeta con «mount --bind» \(docs\/SEGURIDAD\.md\)$/.exec(text);
	if (m) {
		return `“${m[1]}” is a symlink to ${m[2]} and the game, confined to its folder, cannot open it: move the files there or mount that folder with “mount --bind” (docs/SEGURIDAD.md)`;
	}
	return text;
}

export function translateModpackWarningEn(text: string): string {
	if (!text) return text;
	if (
		text ===
		'No se pudo preguntar a la tienda de qué lado es cada mod: puede quedar alguno de cliente sin separar. Vuelve a elegir el modpack más tarde o mira la revisión después de instalarlo.'
	) {
		return 'Could not ask the store which side each mod runs on: some client-only mods may remain mixed in. Pick the modpack again later or check Audit after installing.';
	}
	if (text === 'El modpack trae mods opcionales que no se instalan; añádelos desde la tienda si los quieres.') {
		return 'The modpack includes optional mods that are not installed; add them from the store if you want them.';
	}
	let m = /^El autor publica un paquete para servidores, pero no se pudo usar: (.+)\. Se usa el pack normal, sin los mods que son solo de cliente\.$/.exec(text);
	if (m) {
		let cause = m[1];
		if (cause === 'es de otro proyecto') cause = 'it belongs to another project';
		else if (cause === 'no trae ningún mod') cause = 'it does not contain any mods';
		else {
			const man = /^su autor no deja que lo descargue un programa \(está en (.+)\)$/.exec(cause);
			cause = man ? `its author does not allow automated downloads (it is at ${man[1]})` : translateSavedErrorEn(cause);
		}
		return `The author publishes a server pack, but it could not be used: ${cause}. Using the regular pack without client-only mods.`;
	}
	m = /^(\d+) archivos? del modpack ya no existen en CurseForge\.$/.exec(text);
	if (m) return `${m[1]} ${m[1] === '1' ? 'file' : 'files'} from the modpack no longer exist on CurseForge.`;
	m = /^Se saltan (\d+) archivos? que no son mods, como texturas o sombreados\.$/.exec(text);
	if (m) return `Skipping ${m[1]} non-mod ${m[1] === '1' ? 'file' : 'files'}, such as resource packs or shaders.`;
	m = /^(\d+) archivos? se descargan? de GitHub o GitLab, no de una tienda de mods: (.+)\. La huella la pone el propio modpack, así que no dice de quién son: instálalo solo si te fías de su autor\.$/.exec(text);
	if (m) {
		const list = m[2].replace(/ y (\d+) sitios más$/, (_, more: string) => ` and ${more} more ${more === '1' ? 'site' : 'sites'}`);
		return `${m[1]} ${m[1] === '1' ? 'file is' : 'files are'} downloaded from GitHub or GitLab rather than a mod store: ${list}. Its checksum comes from the modpack itself, so it does not prove who built it: only install if you trust its author.`;
	}
	m = /^(\d+) mods? vienen? dentro del modpack, sin descargarse de una tienda: Colmena no comprueba si son los originales\.$/.exec(text);
	if (m) {
		return `${m[1]} ${m[1] === '1' ? 'mod is' : 'mods are'} bundled inside the modpack instead of downloaded from a store: Colmena cannot verify whether ${m[1] === '1' ? 'it is' : 'they are'} the original.`;
	}
	return text;
}

export function translateContentWarningEn(text: string): string {
	if (!text) return text;
	let m = /^«(.+)» pide «(.+)», que es solo para el cliente: no se instala en el servidor$/.exec(text);
	if (m) return `“${m[1]}” asks for “${m[2]}”, which is client-only: not installed on the server`;
	m = /^«(.+)» necesita «(.+)», que no está en ([^:]+): súbelo a mano$/.exec(text);
	if (m) return `“${m[1]}” requires “${m[2]}”, which is not on ${m[3]}: upload it manually`;
	return translateSavedErrorEn(text);
}

export function translateWorldNoteEn(text: string): string {
	if (!text) return text;
	if (text === 'Se dejaron fuera enlaces o archivos especiales que traía.') {
		return 'Skipped symlinks or special files included in the archive.';
	}
	if (text === 'No se sabe con qué versión de Minecraft se guardó; si es más nueva que la del servidor, no funcionará.') {
		return 'Unknown Minecraft version; if it is newer than the server’s, it will not work.';
	}
	if (text === 'Se juntaron las carpetas del Nether y del End, como las usa este servidor.') {
		return 'Merged the Nether and End folders to match how this server uses them.';
	}
	let m = /^Se guardó con una versión de prueba \((.+)\): puede que este servidor no lo abra bien\.$/.exec(text);
	if (m) return `Saved with a prerelease version (${m[1]}): this server may not open it properly.`;
	m = /^Se guardó con Minecraft (.+); al abrirlo se convertirá a (.+) y ya no se podrá usar con la anterior\.$/.exec(text);
	if (m) {
		return `Saved with Minecraft ${m[1]}; opening it will convert it to ${m[2]} and it will no longer work with the earlier version.`;
	}
	return text;
}

export function translateWorldProblemEn(text: string): string {
	if (!text) return text;
	if (text === 'no se reconoce como paquete de datos: falta pack.mcmeta o está dañado') {
		return 'Not recognized as a datapack: pack.mcmeta is missing or damaged';
	}
	return translateSavedErrorEn(text);
}

export function translateSystemLineEn(text: string): string {
	if (!text) return text;
	if (text === 'Instalación terminada') return 'Installation finished';
	if (text === 'El servidor se cerró solo') return 'The server stopped on its own';
	if (text === 'El servidor se cerró porque agotó su límite de memoria') {
		return 'The server shut down because it ran out of its memory limit';
	}
	if (text === 'No se cerró a tiempo; se fuerza el cierre') return 'Did not stop in time; forcing shutdown';
	if (text === 'Cierre forzado') return 'Forced shutdown';
	if (text === 'Alguien quiere entrar: se enciende el servidor') {
		return 'Someone is trying to join: starting the server';
	}
	let m = /^La instalación falló: (.+)$/.exec(text);
	if (m) return `Installation failed: ${translateSavedErrorEn(m[1])}`;
	m = /^no se pudo encender: (.+)$/.exec(text);
	if (m) return `Could not start: ${translateSavedErrorEn(m[1])}`;
	m = /^El servidor se cerró de forma inesperada \(código (-?\d+)\)$/.exec(text);
	if (m) return `The server exited unexpectedly (code ${m[1]})`;
	m = /^Se agotaron los (\d+) reintentos$/.exec(text);
	if (m) return `Exhausted all ${m[1]} restart ${m[1] === '1' ? 'attempt' : 'attempts'}`;
	m = /^Reintento (\d+) de (\d+) en (\d+) s$/.exec(text);
	if (m) return `Retry ${m[1]} of ${m[2]} in ${m[3]} s`;
	m = /^No se podrá encender al entrar: (.+)$/.exec(text);
	if (m) return `Cannot enable start-on-join: ${translateSavedErrorEn(m[1])}`;
	m = /^(\d+) min sin jugadores: se apaga el servidor$/.exec(text);
	if (m) return `${m[1]} min with no players: stopping the server`;

	const warn = translateInstanceWarningEn(text);
	if (warn !== text) return warn;
	const step = translateStepTextEn(text);
	if (step !== text) return step;
	return text;
}
