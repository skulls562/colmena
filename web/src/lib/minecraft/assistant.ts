/**
 * Lógica pura del asistente de IA (M5): cómo se trata lo que escribe el modelo, qué se puede hacer con una propuesta, los ajustes del
 * proveedor y el borrador del plan. Sin interfaz ni red, para poder probarla.
 *
 * REGLA DE ORO: todo lo que viene del modelo (y de lo que él leyó: registros, nombres de plugins o jugadores) es texto plano no
 * confiable. Aquí solo se convierte en segmentos de texto; la interfaz los pinta como texto (Svelte los escapa) y nunca como HTML,
 * ni como enlace, ni como algo que se ejecute. Lo único que hace algo es un clic en «Aplicar» sobre una propuesta que el servidor ya validó.
 */
import { getLocale } from '../i18n';
import type { CreateDraft } from './create';
import type { AssistantContent, AssistantExplanation, AssistantMessage, AssistantProposal, AssistantSettings, AssistantSettingsBody, AssistantUsage, CodedText, McFix, PlanAnswers, PlanDraft, PlanItem, PlanStep } from './types';

/* ---------- Texto no confiable ---------- */

export type TextSegment = { kind: 'text' | 'bold' | 'code'; text: string };

/** Hasta dónde se pinta de un mensaje: un modelo desbocado no debe colgar la página. */
export const MAX_SHOWN_CHARS = 20_000;

/**
 * Quita lo que no es texto legible: caracteres de control (menos salto de línea y tabulador), marcas de dirección (que reordenan lo que
 * se ve) y caracteres invisibles. No es una defensa contra HTML (eso lo da pintar como texto), sino contra texto que engaña a la vista.
 */
export function cleanText(raw: unknown): string {
	const s = typeof raw === 'string' ? raw : '';
	// eslint-disable-next-line no-control-regex
	return s.replace(/\r\n?/g, '\n').replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f\u200b-\u200f\u202a-\u202e\u2060-\u2064\u2066-\u2069\ufeff]/g, '').slice(0, MAX_SHOWN_CHARS);
}

/**
 * Convierte texto del modelo en segmentos. Solo reconoce `**negrita**` y `` `código` ``; todo lo demás (HTML, enlaces Markdown
 * `[a](b)`, imágenes `![a](b)`, direcciones) queda como texto literal y nada se vuelve enlace.
 */
export function textSegments(raw: unknown): TextSegment[] {
	const s = cleanText(raw);
	const out: TextSegment[] = [];
	const re = /\*\*([^*\n][^\n]*?)\*\*|`([^`\n]+)`/g;
	let last = 0;
	for (let m = re.exec(s); m; m = re.exec(s)) {
		if (m.index > last) out.push({ kind: 'text', text: s.slice(last, m.index) });
		if (m[1] !== undefined) out.push({ kind: 'bold', text: m[1] });
		else out.push({ kind: 'code', text: m[2] });
		last = m.index + m[0].length;
	}
	if (last < s.length) out.push({ kind: 'text', text: s.slice(last) });
	return out;
}

/** Párrafos (separados por línea en blanco), cada uno en segmentos. Un texto vacío da cero párrafos. */
export function textParagraphs(raw: unknown): TextSegment[][] {
	return cleanText(raw)
		.split(/\n{2,}/)
		.map((p) => p.trim())
		.filter(Boolean)
		.map(textSegments);
}

/** Una línea suelta sin saltos, para títulos y nombres (de un plugin, de una propuesta) que también son datos no confiables. */
export const oneLine = (raw: unknown, max = 200): string => cleanText(raw).replace(/\s+/g, ' ').trim().slice(0, max);

/** Sitios de tiendas donde una ficha de plugin o mod puede estar. Cualquier otro sitio no se enseña como enlace. */
const STORE_HOSTS = ['modrinth.com', 'hangar.papermc.io', 'www.curseforge.com', 'curseforge.com'];

/**
 * La dirección de la ficha de un plugin o mod, SOLO si es https y de una tienda conocida. Se enseña con un enlace que la persona
 * decide abrir; el texto del modelo nunca se vuelve un enlace. Un `javascript:`, un `data:` o un sitio raro dan `null`.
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

/* ---------- Propuestas ---------- */

export type ProposalBlock = { kind: 'done' | 'dismissed' | 'viewer' | 'modify' | 'admin' | 'unavailable' | 'unknown'; why?: string } | null;

/** Por qué una propuesta no se puede aplicar ahora, o `null` si sí. El servidor vuelve a comprobarlo todo al aplicar. */
export function proposalBlock(p: AssistantProposal, who: { operate: boolean; modify: boolean; admin: boolean }): ProposalBlock {
	// Una clase que no es de las cinco conocidas, o sin comando, no tiene botón: la interfaz no inventa cómo aplicarla.
	if (!KINDS.has(p.kind) || !p.command) return { kind: 'unknown' };
	if (p.state === 'applied') return { kind: 'done' };
	if (p.state === 'dismissed') return { kind: 'dismissed' };
	if (!who.operate) return { kind: 'viewer' };
	if ((p.kind === 'install' || p.kind === 'remove') && !who.modify) return { kind: 'modify' };
	if (p.admin_only && !who.admin) return { kind: 'admin' };
	if (!p.available) return { kind: 'unavailable', why: oneLine(p.why_not, 300) };
	return null;
}

const ALWAYS_CONFIRM = new Set<AssistantProposal['kind']>(['install', 'remove', 'version']);
/** Instalar, quitar y subir de versión SIEMPRE se confirman (aunque el servidor no lo marcara); lo peligroso del catálogo también. */
export const needsConfirm = (p: AssistantProposal): boolean => p.danger || ALWAYS_CONFIRM.has(p.kind);

/** El comando exacto que se mandará al aplicar: el de la propuesta, sin tocar. */
export const commandOf = (p: AssistantProposal): string => p.command;

/** Cambia el estado de una propuesta en la conversación sin mutarla. */
export function withProposalState(messages: readonly AssistantMessage[], id: string, state: AssistantProposal['state']): AssistantMessage[] {
	return messages.map((m) => (m.proposals?.some((p) => p.id === id) ? { ...m, proposals: m.proposals.map((p) => (p.id === id ? { ...p, state } : p)) } : m));
}

/** ¿Hay alguna propuesta abierta? (para el aviso de «tienes propuestas sin resolver»). */
export const openProposals = (messages: readonly AssistantMessage[]): number => messages.reduce((n, m) => n + (m.proposals ?? []).filter((p) => p.state === 'open').length, 0);

/** Texto corto de la clase de propuesta. */
export const KIND_KEYS = { action: 'mc.as.kind.action', setting: 'mc.as.kind.setting', install: 'mc.as.kind.install', remove: 'mc.as.kind.remove', version: 'mc.as.kind.version' } as const;

/** Nombre de lo que se instala o quita, ya limpio. */
export const contentLabel = (c: AssistantContent): string => `${oneLine(c.name, 80)} ${oneLine(c.version, 40)}`.trim();

/* ---------- Conversación, tokens y límites ---------- */

export const totalTokens = (u: AssistantUsage | undefined | null): number => (u ? (u.input_tokens || 0) + (u.output_tokens || 0) : 0);

/** 1234 → «1,2 mil» (en: «1.2k»); 1 200 000 → «1,2 M» (en: «1.2M»). Siempre un número corto para la barra pequeña. */
export function formatTokens(n: number): string {
	if (!Number.isFinite(n) || n <= 0) return '0';
	if (n < 1000) return String(Math.round(n));
	if (getLocale() === 'en') {
		if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)}k`;
		return `${(n / 1_000_000).toFixed(1)}M`;
	}
	if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0).replace('.', ',')} mil`;
	return `${(n / 1_000_000).toFixed(1).replace('.', ',')} M`;
}

/** Cuánto del tope del día se gastó, de 0 a 1; `null` si no hay tope (0). */
export const budgetShare = (used: AssistantUsage | undefined, daily: number): number | null => (daily > 0 ? Math.min(1, totalTokens(used) / daily) : null);

/** Segundos que pide esperar un error 429 (cabecera `Retry-After` ya leída por la API), o `null`. */
export const retryAfter = (e: unknown): number | null => {
	const r = (e as { retryAfter?: number } | null)?.retryAfter;
	return typeof r === 'number' && r > 0 ? Math.ceil(r) : null;
};

/** Código de error de la API (`assistant_off`, `canceled`, `too_many_requests`…). */
export const errorCode = (e: unknown): string => String((e as { code?: string } | null)?.code ?? '');

/** Mensajes locales que enseña la conversación mientras tanto (la pregunta propia, antes de que conteste el modelo). */
export function pendingQuestion(text: string, incident?: string): AssistantMessage {
	return { id: 'pending-question', role: 'user', text, at: new Date().toISOString(), ...(incident ? { incident } : {}) };
}

/** Un mensaje que escribió Colmena (no el modelo): «Hecho: …». */
export const isSystemNote = (m: AssistantMessage): boolean => m.system === true;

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
const KINDS = new Set<string>(['action', 'setting', 'install', 'remove', 'version']);

export const normalizeUsage = (v: unknown): AssistantUsage => ({ input_tokens: isObj(v) ? nat(v.input_tokens) : 0, output_tokens: isObj(v) ? nat(v.output_tokens) : 0 });

function normalizeContent(v: unknown): AssistantContent | undefined {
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

/**
 * Una propuesta tal como llegó, con formas seguras. Una propuesta sin id o sin comando no es una propuesta (`null`). La CLASE no se
 * corrige aquí: una clase desconocida se conserva tal cual para que `proposalBlock` la deje sin botón.
 */
export function normalizeProposal(v: unknown): AssistantProposal | null {
	if (!isObj(v) || typeof v.id !== 'string' || !v.id || typeof v.command !== 'string' || !v.command) return null;
	const state = v.state === 'applied' || v.state === 'dismissed' ? v.state : 'open';
	const params = isObj(v.params) ? Object.fromEntries(Object.entries(v.params).filter(([, x]) => typeof x === 'string' || typeof x === 'number').map(([k, x]) => [k.slice(0, 40), String(x).slice(0, 200)])) : undefined;
	return {
		id: v.id.slice(0, 80),
		kind: (typeof v.kind === 'string' ? v.kind : '') as AssistantProposal['kind'],
		title: oneLine(v.title, 200),
		detail: str(v.detail, 1500),
		// El comando se conserva tal cual (hay que devolverlo idéntico); solo se limita su tamaño al pintarlo.
		command: v.command,
		state,
		...(typeof v.action === 'string' ? { action: v.action } : {}),
		...(params ? { params } : {}),
		...(typeof v.key === 'string' ? { key: v.key } : {}),
		...(typeof v.value === 'string' ? { value: v.value } : {}),
		...(normalizeContent(v.content) ? { content: normalizeContent(v.content) } : {}),
		danger: v.danger === true,
		admin_only: v.admin_only === true,
		...(typeof v.warning === 'string' && v.warning ? { warning: str(v.warning, 800) } : {}),
		...(typeof v.warning_code === 'string' && v.warning_code ? { warning_code: v.warning_code.slice(0, 80) } : {}),
		...(strMap(v.warning_params) ? { warning_params: strMap(v.warning_params) } : {}),
		available: v.available !== false,
		...(typeof v.why_not === 'string' ? { why_not: str(v.why_not, 300) } : {}),
		...(typeof v.why_not_code === 'string' && v.why_not_code ? { why_not_code: v.why_not_code.slice(0, 80) } : {})
	};
}

export function normalizeMessage(v: unknown): AssistantMessage | null {
	if (!isObj(v) || typeof v.id !== 'string' || !v.id) return null;
	const proposals = Array.isArray(v.proposals) ? v.proposals.map(normalizeProposal).filter((p): p is AssistantProposal => p !== null) : [];
	const notices = strList(v.notices);
	const notice_codes = codedList(v.notice_codes);
	const params = strMap(v.params);
	return {
		id: v.id.slice(0, 80),
		role: v.role === 'user' ? 'user' : 'assistant',
		text: str(v.text),
		...(typeof v.code === 'string' && v.code ? { code: v.code.slice(0, 80) } : {}),
		...(params ? { params } : {}),
		at: typeof v.at === 'string' ? v.at : '',
		...(typeof v.user === 'string' ? { user: oneLine(v.user, 60) } : {}),
		...(typeof v.incident === 'string' ? { incident: v.incident.slice(0, 80) } : {}),
		...(proposals.length ? { proposals } : {}),
		...(notices.length ? { notices } : {}),
		...(notice_codes?.length ? { notice_codes } : {}),
		...(typeof v.model === 'string' ? { model: oneLine(v.model, 80) } : {}),
		...(isObj(v.usage) ? { usage: normalizeUsage(v.usage) } : {}),
		...(v.system === true ? { system: true } : {})
	};
}
export const normalizeMessages = (v: unknown): AssistantMessage[] => (Array.isArray(v) ? v.map(normalizeMessage).filter((m): m is AssistantMessage => m !== null) : []);

function normalizeFix(v: unknown): McFix | null {
	if (!isObj(v) || typeof v.action !== 'string' || !v.action) return null;
	const params = isObj(v.params) ? Object.fromEntries(Object.entries(v.params).filter(([, x]) => typeof x === 'string' || typeof x === 'number').map(([k, x]) => [k, String(x)])) : undefined;
	return {
		action: v.action,
		...(typeof v.code === 'string' && v.code ? { code: v.code.slice(0, 60) } : {}),
		title: oneLine(v.title, 200),
		...(typeof v.detail === 'string' ? { detail: str(v.detail, 600) } : {}),
		...(params ? { params } : {}),
		...(typeof v.command === 'string' ? { command: v.command } : {}),
		danger: v.danger === true,
		admin_only: v.admin_only === true,
		...(Array.isArray(v.needs) ? { needs: strList(v.needs) } : {}),
		available: v.available !== false,
		...(typeof v.why_not === 'string' ? { why_not: str(v.why_not, 300) } : {}),
		...(typeof v.warning === 'string' && v.warning ? { warning: str(v.warning, 600) } : {})
	};
}

/** La explicación de un aviso. Sin texto no hay explicación (`null`): la interfaz dice que la respuesta no se entiende. */
export function normalizeExplanation(v: unknown): AssistantExplanation | null {
	if (!isObj(v) || typeof v.text !== 'string' || !v.text.trim()) return null;
	const fixes = Array.isArray(v.fixes) ? v.fixes.map(normalizeFix).filter((f): f is McFix => f !== null) : [];
	const notices = strList(v.notices);
	return { text: str(v.text), ...(typeof v.model === 'string' ? { model: oneLine(v.model, 80) } : {}), ...(fixes.length ? { fixes } : {}), ...(notices.length ? { notices } : {}) };
}

/** Un borrador de plan con formas seguras (todo texto del modelo, limpio). `null` si no trae lo mínimo para crear algo. */
export function normalizeDraft(v: unknown): PlanDraft | null {
	if (!isObj(v) || typeof v.id !== 'string' || !v.id || typeof v.software !== 'string' || !v.software || typeof v.mc_version !== 'string') return null;
	const items: PlanItem[] = (Array.isArray(v.items) ? v.items : []).flatMap((x) => {
		const c = normalizeContent(x);
		if (!c || !isObj(x) || !c.id) return [];
		const wp = strMap(x.warning_params);
		return [
			{
				...c,
				requested: x.requested !== false,
				why: str(x.why, 400),
				...(typeof x.why_code === 'string' && x.why_code ? { why_code: x.why_code.slice(0, 80) } : {}),
				origin: x.origin === 'ia' ? ('ia' as const) : ('colmena' as const),
				...(typeof x.warning === 'string' && x.warning ? { warning: str(x.warning, 300) } : {}),
				...(typeof x.warning_code === 'string' && x.warning_code ? { warning_code: x.warning_code.slice(0, 80) } : {}),
				...(wp ? { warning_params: wp } : {})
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
		modpacks: (Array.isArray(v.modpacks) ? v.modpacks : []).flatMap((x) => normalizeContent(x) ?? []),
		reply: str(v.reply, 2000),
		notes: strList(v.notes),
		...(note_codes?.length ? { note_codes } : {}),
		questions: strList(v.questions),
		used_ai: v.used_ai === true,
		...(typeof v.model === 'string' ? { model: oneLine(v.model, 80) } : {}),
		usage: normalizeUsage(v.usage),
		summary: str(v.summary, 600),
		expires_at: typeof v.expires_at === 'string' ? v.expires_at : ''
	};
}

/** Los arreglos del asistente que no repiten uno que el doctor ya enseña (misma acción y mismos datos). */
export function newFixes(extra: readonly McFix[] | undefined, known: readonly McFix[]): McFix[] {
	const key = (f: McFix) => `${f.action}|${JSON.stringify(Object.entries(f.params ?? {}).sort(([a], [b]) => a.localeCompare(b)))}`;
	const have = new Set(known.map(key));
	return (extra ?? []).filter((f) => !have.has(key(f)));
}

/* ---------- Ajustes del proveedor ---------- */

export const PROVIDERS = ['ollama', 'openai', 'anthropic'] as const;
export const DEFAULT_URLS: Record<AssistantSettings['provider'], string> = {
	ollama: 'http://127.0.0.1:11434',
	openai: 'https://api.openai.com/v1',
	anthropic: ''
};
export const DEFAULT_MAX_TOKENS = 4000;
export const DEFAULT_TIMEOUT_S = 300;
export const DEFAULT_DAILY_TOKENS = 500_000;

/** Lo que ya se puede decir de un proveedor sin preguntarle. */
export const providerNeedsKey = (p: AssistantSettings['provider']): boolean => p !== 'ollama';
export const providerHasFixedUrl = (p: AssistantSettings['provider']): boolean => p === 'anthropic';

const MODEL_RE = /^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$/;
const KEY_RE = /^[\x21-\x7e]{8,400}$/;

/** Dónde acabarían los datos: en este equipo, en la red local o en Internet. Decide qué se le dice a la persona sobre su privacidad. */
export type Reach = 'local' | 'lan' | 'internet';
export function reachOf(provider: AssistantSettings['provider'], url: string): Reach {
	if (providerHasFixedUrl(provider)) return 'internet';
	const raw = url.trim() || DEFAULT_URLS[provider];
	let host = '';
	try {
		host = new URL(raw).hostname.toLowerCase().replace(/^\[|\]$/g, '');
	} catch {
		return 'internet';
	}
	if (host === 'localhost' || host === '::1' || /^127\./.test(host)) return 'local';
	if (/^10\./.test(host) || /^192\.168\./.test(host) || /^172\.(1[6-9]|2\d|3[01])\./.test(host) || /^169\.254\./.test(host) || /^f[cd][0-9a-f]{2}:/.test(host) || host.endsWith('.local') || !host.includes('.')) return 'lan';
	return 'internet';
}

/** `allow_lan` hace falta para todo lo que no sea Ollama en este mismo equipo. */
export const needsAllowLan = (provider: AssistantSettings['provider'], url: string): boolean => {
	const r = reachOf(provider, url);
	return r === 'lan' || (r === 'local' && provider !== 'ollama');
};

export type SettingsFieldError = 'model.required' | 'model.invalid' | 'url.invalid' | 'url.https' | 'key.invalid' | 'key.required' | 'tokens.range' | 'timeout.range' | 'daily.range';
export interface SettingsForm {
	enabled: boolean;
	provider: AssistantSettings['provider'];
	url: string;
	model: string;
	allow_lan: boolean;
	max_tokens: number;
	timeout_s: number;
	daily_tokens: number;
	/** Lo que se escribió en el campo de la clave (vacío: no se toca la guardada). */
	key: string;
	/** Se marcó «Quitar la clave guardada». */
	clearKey: boolean;
}
export type SettingsErrors = Partial<Record<'model' | 'url' | 'key' | 'max_tokens' | 'timeout_s' | 'daily_tokens', SettingsFieldError>>;

export function formFromSettings(s: AssistantSettings): SettingsForm {
	return { enabled: s.enabled, provider: s.provider, url: s.url ?? '', model: s.model ?? '', allow_lan: s.allow_lan, max_tokens: s.max_tokens, timeout_s: s.timeout_s, daily_tokens: s.daily_tokens, key: '', clearKey: false };
}

/** Comprueba el formulario como lo hace el servidor; el servidor sigue siendo quien manda. */
export function validateSettings(f: SettingsForm, keySet: boolean): SettingsErrors {
	const e: SettingsErrors = {};
	if (f.enabled && !f.model.trim()) e.model = 'model.required';
	else if (f.model.trim() && !MODEL_RE.test(f.model.trim())) e.model = 'model.invalid';
	const url = f.url.trim();
	if (url && !providerHasFixedUrl(f.provider)) {
		try {
			const u = new URL(url);
			if (u.protocol !== 'http:' && u.protocol !== 'https:') e.url = 'url.invalid';
			else if (u.protocol === 'http:' && reachOf(f.provider, url) === 'internet') e.url = 'url.https';
		} catch {
			e.url = 'url.invalid';
		}
	}
	if (f.key && !KEY_RE.test(f.key)) e.key = 'key.invalid';
	else if (f.enabled && providerNeedsKey(f.provider) && !f.key && (!keySet || f.clearKey)) e.key = 'key.required';
	if (!Number.isInteger(f.max_tokens) || f.max_tokens < 100 || f.max_tokens > 200_000) e.max_tokens = 'tokens.range';
	if (!Number.isInteger(f.timeout_s) || f.timeout_s < 10 || f.timeout_s > 1800) e.timeout_s = 'timeout.range';
	if (!Number.isInteger(f.daily_tokens) || f.daily_tokens < 0 || f.daily_tokens > 1_000_000_000) e.daily_tokens = 'daily.range';
	return e;
}

/**
 * Cuerpo de `PUT /api/settings/assistant`. Sin `key` el servidor conserva la guardada; `key: ''` la borra. Si cambia el proveedor o la
 * dirección y no se escribe otra clave, el servidor borra la guardada (está atada a su servicio): `keyWillBeLost` lo avisa antes.
 */
export function settingsBody(f: SettingsForm): AssistantSettingsBody {
	const body: AssistantSettingsBody = {
		enabled: f.enabled,
		provider: f.provider,
		url: providerHasFixedUrl(f.provider) ? '' : f.url.trim(),
		model: f.model.trim(),
		allow_lan: f.allow_lan,
		max_tokens: f.max_tokens,
		timeout_s: f.timeout_s,
		daily_tokens: f.daily_tokens
	};
	if (f.key) body.key = f.key;
	else if (f.clearKey) body.key = '';
	return body;
}

export function keyWillBeLost(saved: AssistantSettings, f: SettingsForm): boolean {
	if (!saved.key_set || f.key || f.clearKey) return false;
	const sameUrl = providerHasFixedUrl(f.provider) || (f.url.trim() || DEFAULT_URLS[f.provider]) === (saved.url || DEFAULT_URLS[saved.provider]);
	return f.provider !== saved.provider || !sameUrl;
}

export const settingsDirty = (saved: AssistantSettings, f: SettingsForm): boolean => {
	const a = formFromSettings(saved);
	return f.key !== '' || f.clearKey || (Object.keys(a) as (keyof SettingsForm)[]).some((k) => a[k] !== f[k]);
};

/* ---------- Guía y borrador del plan ---------- */

export type PlanForm = { kind: string; style: string; players: number | null; mc_version: string; text: string };
export const emptyPlanForm = (): PlanForm => ({ kind: '', style: '', players: null, mc_version: '', text: '' });

/** Respuestas para `POST …/plans`: solo lo que la persona dijo; `text` solo si el asistente puede usarlo. */
export function planAnswers(f: PlanForm, aiReady: boolean, previous?: string): PlanAnswers {
	const a: PlanAnswers = {};
	if (f.kind) a.kind = f.kind;
	if (f.style) a.style = f.style;
	if (f.players && Number.isInteger(f.players) && f.players > 0) a.players = Math.min(500, f.players);
	if (f.mc_version.trim()) a.mc_version = f.mc_version.trim();
	const text = f.text.trim();
	if (aiReady && text) a.text = text.slice(0, 4000);
	if (previous) a.previous = previous;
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
export function planCreateBody(w: Pick<CreateDraft, 'name' | 'eula' | 'ram_mb' | 'port' | 'access'>, d: PlanDraft, selected: ReadonlySet<string>) {
	return { name: w.name.trim(), eula_accepted: w.eula === true, items: itemsToSend(d, selected), ram_mb: w.ram_mb, port: w.port, ...(w.access === 'gate' ? {} : { whitelist: w.access === 'whitelist' }) };
}
