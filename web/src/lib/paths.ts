/** Rutas relativas a la carpeta de la instancia, siempre con «/». La raíz es «.». Lógica sin DOM. */

import { t } from './i18n';

export const ROOT = '.';

export function normalize(p: string): string {
	const parts = p
		.replace(/\\/g, '/')
		.split('/')
		.filter((s) => s !== '' && s !== '.');
	return parts.length ? parts.join('/') : ROOT;
}

export function join(dir: string, name: string): string {
	return normalize(`${dir}/${name}`);
}

export function parent(p: string): string {
	const parts = normalize(p).split('/');
	return parts.length <= 1 ? ROOT : parts.slice(0, -1).join('/');
}

export function baseName(p: string): string {
	const n = normalize(p);
	return n === ROOT ? '' : n.slice(n.lastIndexOf('/') + 1);
}

export interface Crumb {
	name: string;
	path: string;
}
/** Migas de pan: la raíz (name vacío) y una por carpeta. */
export function crumbs(p: string): Crumb[] {
	const n = normalize(p);
	const out: Crumb[] = [{ name: '', path: ROOT }];
	if (n === ROOT) return out;
	const parts = n.split('/');
	parts.forEach((name, i) => out.push({ name, path: parts.slice(0, i + 1).join('/') }));
	return out;
}

export function extension(name: string): string {
	const base = name.toLowerCase();
	if (base.endsWith('.tar.gz')) return 'tar.gz';
	if (base.endsWith('.tar.zst')) return 'tar.zst';
	const i = base.lastIndexOf('.');
	return i <= 0 ? '' : base.slice(i + 1);
}

export type NameError = 'empty' | 'slash' | 'absolute' | 'dots' | 'reserved' | 'long' | 'control' | 'internal';

const RESERVED = /^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\..*)?$/i;

/** Valida UN nombre de archivo o carpeta con las mismas reglas que el servidor (docs/API.md, «Archivos»). */
export function validName(name: string): NameError | null {
	if (!name.trim()) return 'empty';
	if (/[\\/]/.test(name)) return 'slash';
	if (name === '.' || name === '..') return 'dots';
	// eslint-disable-next-line no-control-regex
	if (/[\u0000-\u001f<>:"|?*]/.test(name)) return 'control';
	if (name.length > 255) return 'long';
	if (RESERVED.test(name.trim()) || /[. ]$/.test(name)) return 'reserved';
	if (name === '.colmena') return 'internal';
	return null;
}

/** Valida una ruta relativa entera (cada tramo con `validName`). */
export function validPath(p: string): NameError | null {
	const t = p.trim().replace(/\\/g, '/');
	if (!t || t === '.') return 'empty';
	if (t.startsWith('/') || /^[a-z]:/i.test(t)) return 'absolute';
	for (const part of t.split('/').filter(Boolean)) {
		const e = validName(part);
		if (e) return e;
	}
	return null;
}

/** «a.txt» → «a (copia).txt»; si ya existe, «a (copia 2).txt». */
export function copyName(name: string, taken: ReadonlySet<string>): string {
	const dot = name.lastIndexOf('.');
	const stem = dot > 0 ? name.slice(0, dot) : name;
	const ext = dot > 0 ? name.slice(dot) : '';
	let candidate = t('files.copyName', { name: stem }) + ext;
	for (let n = 2; taken.has(candidate); n++) candidate = t('files.copyNameNum', { name: stem, n }) + ext;
	return candidate;
}
