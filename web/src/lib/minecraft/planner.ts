/**
 * Lógica pura de «Ayúdame a armarlo»: las respuestas del cuestionario, el borrador del plan que devuelve el servidor y cómo rellena el
 * asistente de creación. Sin interfaz ni red, para poder probarla.
 */
import { getLocale } from '../i18n';
import { lowDistance, type CreateDraft } from './create';
import { cleanText, oneLine } from './text';
import type { CodedText, PlanAnswers, PlanContent, PlanDraft, PlanItem, PlanStep } from './types';

/** Sitios de tiendas donde una ficha de plugin o mod puede estar. Cualquier otro sitio no se enseña como enlace. */
const STORE_HOSTS = ['modrinth.com', 'hangar.papermc.io', 'www.curseforge.com', 'curseforge.com'];

/**
 * La dirección de la ficha de un plugin o mod, SOLO si es https y de una tienda conocida. Se enseña con un enlace que la persona
 * decide abrir; el texto de fuera nunca se vuelve un enlace. Un `javascript:`, un `data:` o un sitio raro dan `null`.
 */
export function safeHref(raw: unknown): string | null {
	if (typeof raw !== 'string' || raw.length > 300) return null;
	try {
		const u = new URL(raw);
		if (u.protocol !== 'https:' || u.username || u.password || u.port) return null;
		return STORE_HOSTS.includes(u.hostname.toLowerCase()) ? u.href : null;
	} catch {
		return null;
	}
}

/** 1234 → «1,2 mil» (en: «1.2k»); 1 200 000 → «1,2 M» (en: «1.2M»). Siempre un número corto para las descargas. */
export function formatCount(n: number): string {
	if (!Number.isFinite(n) || n <= 0) return '0';
	if (n < 1000) return String(Math.round(n));
	if (getLocale() === 'en') {
		if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)}k`;
		return `${(n / 1_000_000).toFixed(1)}M`;
	}
	if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0).replace('.', ',')} mil`;
	return `${(n / 1_000_000).toFixed(1).replace('.', ',')} M`;
}

/* ---------- Leer lo que llega con desconfianza ---------- */

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const str = (v: unknown, max = 4000): string => (typeof v === 'string' ? cleanText(v).slice(0, max) : '');
const nat = (v: unknown): number => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? Math.floor(v) : 0);
const strList = (v: unknown, max = 20): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').map((x) => cleanText(x).slice(0, 500)).slice(0, max) : []);
const strMap = (v: unknown): Record<string, string> | undefined =>
	isObj(v) ? Object.fromEntries(Object.entries(v).filter(([, x]) => typeof x === 'string' || typeof x === 'number').map(([k, x]) => [k.slice(0, 40), cleanText(String(x)).slice(0, 300)])) : undefined;
const codedList = (v: unknown, max = 20): CodedText[] | undefined =>
	Array.isArray(v)
		? v.slice(0, max).map((x) => {
				if (!isObj(x)) return {};
				const p = strMap(x.params);
				return { ...(typeof x.code === 'string' && x.code ? { code: x.code.slice(0, 80) } : {}), ...(p ? { params: p } : {}) };
			})
		: undefined;
function normalizeContent(v: unknown): PlanContent | undefined {
	if (!isObj(v)) return undefined;
	const name = oneLine(v.name, 120);
	if (!name) return undefined;
	return {
		source: str(v.source, 40),
		id: str(v.id, 200),
		...(typeof v.version_id === 'string' ? { version_id: str(v.version_id, 200) } : {}),
		name,
		version: oneLine(v.version, 60),
		...(typeof v.summary === 'string' ? { summary: str(v.summary, 600) } : {}),
		...(typeof v.author === 'string' ? { author: oneLine(v.author, 80) } : {}),
		...(typeof v.url === 'string' ? { url: str(v.url, 300) } : {}),
		...(typeof v.downloads === 'number' ? { downloads: nat(v.downloads) } : {}),
		...(Array.isArray(v.needs) ? { needs: strList(v.needs).map((n) => oneLine(n, 80)) } : {})
	};
}

/** Un borrador de plan con formas seguras (todo texto, limpio). `null` si no trae lo mínimo para crear algo. */
export function normalizeDraft(v: unknown): PlanDraft | null {
	if (!isObj(v) || typeof v.id !== 'string' || !v.id || typeof v.software !== 'string' || !v.software || typeof v.mc_version !== 'string') return null;
	const items: PlanItem[] = (Array.isArray(v.items) ? v.items : []).flatMap((x) => {
		const c = normalizeContent(x);
		if (!c || !isObj(x) || !c.id) return [];
		return [
			{
				...c,
				requested: x.requested !== false,
				why: str(x.why, 400),
				...(typeof x.why_code === 'string' && x.why_code ? { why_code: x.why_code.slice(0, 80) } : {})
			}
		];
	});
	const dropped = (Array.isArray(v.dropped) ? v.dropped : []).flatMap((x) => {
		if (!isObj(x) || typeof x.name !== 'string') return [];
		const p = strMap(x.params);
		return [
			{
				name: oneLine(x.name, 80),
				reason: str(x.reason, 300),
				...(typeof x.code === 'string' && x.code ? { code: x.code.slice(0, 80) } : {}),
				...(p ? { params: p } : {})
			}
		];
	});
	const note_codes = codedList(v.note_codes);
	return {
		id: v.id.slice(0, 80),
		kind: str(v.kind, 20),
		software: v.software,
		software_name: oneLine(v.software_name, 40) || v.software,
		mc_version: v.mc_version,
		java_major: nat(v.java_major),
		ram_mb: nat(v.ram_mb),
		players: nat(v.players),
		max_players: nat(v.max_players),
		difficulty: str(v.difficulty, 20),
		gamemode: str(v.gamemode, 20),
		items,
		dropped,
		notes: strList(v.notes),
		...(note_codes?.length ? { note_codes } : {}),
		summary: str(v.summary, 600),
		expires_at: typeof v.expires_at === 'string' ? v.expires_at : ''
	};
}

/* ---------- Guía y borrador del plan ---------- */

export type PlanForm = { kind: string; style: string; players: number | null; mc_version: string };
export const emptyPlanForm = (): PlanForm => ({ kind: '', style: '', players: null, mc_version: '' });

/** Respuestas para `POST …/plans`: solo lo que la persona dijo. */
export function planAnswers(f: PlanForm): PlanAnswers {
	const a: PlanAnswers = {};
	if (f.kind) a.kind = f.kind;
	if (f.style) a.style = f.style;
	if (f.players && Number.isInteger(f.players) && f.players > 0) a.players = Math.min(500, f.players);
	if (f.mc_version.trim()) a.mc_version = f.mc_version.trim();
	return a;
}

export const stepByKey = (steps: readonly PlanStep[], key: string): PlanStep | undefined => steps.find((s) => s.key === key);

/** Casillas marcadas al empezar: lo que la persona pidió. Las dependencias (`requested:false`) no son una casilla: van con quien las necesita. */
export const defaultSelection = (d: PlanDraft): string[] => d.items.filter((i) => i.requested).map((i) => i.id);
export const dependencyItems = (d: PlanDraft): PlanItem[] => d.items.filter((i) => !i.requested);

/** Los ids que se mandan en `items`: siempre un arreglo (sin él, el servidor instalaría todos); `[]` es «ninguno». */
export const itemsToSend = (d: PlanDraft, selected: ReadonlySet<string>): string[] => d.items.filter((i) => i.requested && selected.has(i.id)).map((i) => i.id);

/** El borrador caduca a las 2 horas: pasado ese momento hay que pedirlo otra vez. */
export const planExpired = (d: PlanDraft, now = Date.now()): boolean => {
	const t = Date.parse(d.expires_at);
	return Number.isFinite(t) && t <= now;
};

/** Las vías del asistente de creación que el borrador rellena: el tipo sale de la lista de software (el borrador no tiene una clase más fiable). */
export function wizardFromPlan(base: CreateDraft, d: PlanDraft, kind: CreateDraft['kind']): CreateDraft {
	const sw = oneLine(d.software_name, 30);
	const fallbackName = getLocale() === 'en' ? (sw ? `My ${sw} server` : 'My server') : `Mi servidor ${sw}`.trim();
	const name = base.name.trim() ? base.name : fallbackName;
	const difficulty = (['peaceful', 'easy', 'normal', 'hard'] as const).find((x) => x === d.difficulty) ?? base.difficulty;
	const gamemode = (['survival', 'creative', 'adventure'] as const).find((x) => x === d.gamemode) ?? base.gamemode;
	return { ...base, kind, software: d.software, version: d.mc_version, name, ram_mb: d.ram_mb || base.ram_mb, max_players: d.max_players || base.max_players, difficulty, gamemode };
}

/** Cuerpo de `POST …/plans/{plan}/create`: la casilla del EULA solo sale `true` si la persona la marcó. */
export function planCreateBody(w: Pick<CreateDraft, 'name' | 'eula' | 'ram_mb' | 'port' | 'access' | 'kind' | 'max_players'>, d: PlanDraft, selected: ReadonlySet<string>) {
	const distance = lowDistance(w);
	return { name: w.name.trim(), eula_accepted: w.eula === true, items: itemsToSend(d, selected), ram_mb: w.ram_mb, port: w.port, ...(w.access === 'gate' ? {} : { whitelist: w.access === 'whitelist' }), ...(distance ? { view_distance: distance } : {}) };
}
