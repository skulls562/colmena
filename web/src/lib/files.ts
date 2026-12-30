import { t } from './i18n/index';
import { baseName, extension, join } from './paths';
import { deny, allow, need, hasAccess, type Perm } from './perms';
import type { FileEntry, Access } from './types';

/** El servidor rechaza abrir más de 2 MiB (413); a partir de 256 KiB avisamos antes de cargar. */
export const MAX_TEXT_BYTES = 2 * 1024 * 1024;
export const WARN_TEXT_BYTES = 256 * 1024;

export type SortKey = 'name' | 'size' | 'modified';
export interface Sort {
	key: SortKey;
	desc: boolean;
}

const collator = new Intl.Collator('es', { numeric: true, sensitivity: 'base' });

/** Las carpetas siempre van primero; dentro de cada grupo, por el criterio elegido. */
export function sortEntries(list: readonly FileEntry[], s: Sort): FileEntry[] {
	const dir = (e: FileEntry) => (e.type === 'dir' ? 0 : 1);
	const dirn = s.desc ? -1 : 1;
	return [...list].sort((a, b) => {
		if (dir(a) !== dir(b)) return dir(a) - dir(b);
		let r = 0;
		if (s.key === 'size') r = a.size - b.size;
		else if (s.key === 'modified') r = Date.parse(a.modified_at) - Date.parse(b.modified_at);
		if (!r) r = collator.compare(a.name, b.name);
		return r * dirn;
	});
}

const ARCHIVES = ['zip', 'tar', 'tar.gz', 'tgz', 'tar.zst'];
export const isArchive = (name: string) => ARCHIVES.includes(extension(name));

const BINARY_EXT = new Set('jar zip gz zst tar tgz 7z rar exe dll so dylib png jpg jpeg gif webp ico dat mca mcr nbt db sqlite bin pak class jar bak'.split(' '));

export type FileKind = 'folder' | 'link' | 'archive' | 'text' | 'binary' | 'other';
export function fileKind(e: Pick<FileEntry, 'name' | 'type'>): FileKind {
	if (e.type === 'dir') return 'folder';
	if (e.type === 'link') return 'link';
	if (e.type === 'other') return 'other';
	if (isArchive(e.name)) return 'archive';
	return BINARY_EXT.has(extension(e.name)) ? 'binary' : 'text';
}

export type TextVerdict = 'ok' | 'large' | 'toobig' | 'binary';
/** Qué se puede esperar al abrir un archivo como texto (el servidor decide al final: 413 y 415). */
export function textVerdict(e: Pick<FileEntry, 'name' | 'type' | 'size'>): TextVerdict {
	if (e.type !== 'file') return 'binary';
	const x = extension(e.name);
	if (BINARY_EXT.has(x) || isArchive(e.name)) return 'binary';
	if (e.size > MAX_TEXT_BYTES) return 'toobig';
	return e.size > WARN_TEXT_BYTES ? 'large' : 'ok';
}

/** Permisos de la pestaña Archivos según el rol (docs/API.md, tabla de rutas). */
export interface FilePerms {
	read: Perm;
	download: Perm;
	write: Perm;
	fetch: Perm;
	emptyTrash: Perm;
	/** `allow_private` al descargar desde una URL solo lo puede usar el dueño, si administra el equipo. */
	fetchPrivate: Perm;
}
/** `admin`: además administra el equipo. */
export function filePerms(access: Access | undefined, hasSecrets: boolean, admin: boolean): FilePerms {
	const write = need(access, 'editor');
	// Quien solo mira no puede descargar si la instancia guarda claves: los archivos podrían contenerlas.
	const download = hasSecrets && !hasAccess(access, 'operator') ? deny(t('files.secretsNoDownload')) : allow;
	return {
		read: allow,
		download,
		write,
		fetch: write,
		emptyTrash: need(access, 'owner'),
		fetchPrivate: admin ? need(access, 'owner') : deny(t('perm.machineAdmin'))
	};
}

/** Nombre propuesto para comprimir: el de la carpeta o archivo único, o «archivos» si son varios. */
export function suggestArchive(dir: string, names: string[]): string {
	const stem = names.length === 1 ? names[0].replace(/\.[^.]+$/, '') || names[0] : names.length ? 'archivos' : baseName(dir) || 'carpeta';
	return join(dir, `${stem}.zip`);
}

/** Nombres que ya existen en la carpeta: sirven para avisar antes de subir sobre ellos. */
export function uploadConflicts(files: readonly { name: string }[], existing: readonly FileEntry[]): string[] {
	const have = new Set(existing.map((e) => e.name));
	return files.filter((f) => have.has(f.name)).map((f) => f.name);
}

export const UPLOAD_MAX_FILES = 1000;
export const UPLOAD_MAX_BYTES = 8 * 1024 * 1024 * 1024;
export type UploadProblem = 'many' | 'big' | null;
export function checkUpload(files: readonly { size: number }[]): UploadProblem {
	if (files.length > UPLOAD_MAX_FILES) return 'many';
	if (files.reduce((s, f) => s + f.size, 0) > UPLOAD_MAX_BYTES) return 'big';
	return null;
}

const CONFIG_EXT = new Set('yml yaml toml json properties conf cfg ini env secret'.split(' '));
/**
 * ¿Es de los archivos donde plugins y juegos guardan claves (configuración de plugins, `config/`, `server.properties`, `.env`)?
 * Solo es una pista para atenuarlo a quien solo puede mirar: el servidor decide al abrirlo (`403`, solo operador).
 */
export function mayHoldSecrets(e: Pick<FileEntry, 'path' | 'name' | 'type'>): boolean {
	if (e.type !== 'file') return false;
	const name = e.name.toLowerCase();
	const x = extension(e.name);
	if (name === 'server.properties' || name === '.env' || x === 'env') return true;
	if (!CONFIG_EXT.has(x)) return false;
	const parts = e.path.split('/').filter(Boolean);
	return parts.length > 1 && (parts[0] === 'plugins' || parts[0] === 'config');
}
