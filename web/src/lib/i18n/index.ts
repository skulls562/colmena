import es from './es';
import en from './en';
import { PROPS_EN, SOFTWARE_EN, type PropCatalogField } from './en.catalog';
import { RECIPES_EN, RECIPE_DEP_WHY_EN, type RecipeCatalogField } from './en.recipes';
import { DOCTOR_FIXES_EN, DOCTOR_RULES_EN, FIX_WARNINGS_EN, type DiagnosticTextFn } from './en.doctor';
import { PREFLIGHT_BY_ID_EN, PREFLIGHT_CHECKS_EN } from './en.preflight';
import { AUDIT_FINDINGS_EN, KNOWN_ISSUES_EN } from './en.audit';
import {
	ASSISTANT_MESSAGES_EN,
	ASSISTANT_MISSING_EN,
	ASSISTANT_MISSING_FALLBACK_EN,
	ASSISTANT_NOTICES_EN,
	PLAN_DROPS_EN,
	PLAN_NOTES_EN,
	PLAN_STEPS_EN,
	PLAN_WHY_EN,
	PROPOSAL_WARNINGS_EN,
	PROPOSAL_WHY_NOT_EN,
	translateExplainNoticeEn,
	type CodedTextFn
} from './en.assistant';
import {
	PERF_ADVICE_EN,
	PERF_NOTES_EN,
	PERF_TITLES_EN,
	PERF_UPLOAD_NOTICE_EN,
	STAGING_WARNINGS_EN,
	UPDATE_CHECK_ERRORS_EN,
	UPDATE_ERRORS_EN,
	UPDATE_NOTES_EN,
	UPDATE_REVERT_EN,
	UPDATE_RISKS_EN,
	UPDATE_TITLES_EN
} from './en.upkeep';
import {
	CODED_ERRORS_EN,
	CODED_MESSAGES_EN,
	CODED_STEPS_EN,
	translateSavedErrorEn,
	translateStepTextEn,
	translateTaskMessageEn
} from './en.tasks';
import {
	BACKUP_WARNINGS_EN,
	translateBackupWarningEn,
	translateContentWarningEn,
	translateInstanceWarningEn,
	translateModpackWarningEn,
	translateSystemLineEn,
	translateWorldNoteEn,
	translateWorldProblemEn
} from './en.system';
import { ACCESS_WARNINGS_EN, buildInviteStepsEn, buildInviteTextEn, INVITE_WARNINGS_EN, type InviteCardInput } from './en.invite';

export type { PropCatalogField, PropCatalogText } from './en.catalog';
export type { RecipeCatalogField, RecipeCatalogText } from './en.recipes';
export type { DoctorFixText, DoctorRuleText } from './en.doctor';
export type { PreflightCheckText } from './en.preflight';
export type { AuditFindingText } from './en.audit';
export type { InviteCardInput } from './en.invite';

export type MessageKey = keyof typeof es;
type Dict = Partial<Record<MessageKey, string>>;

export const LOCALES = ['es', 'en'] as const;
export type Locale = (typeof LOCALES)[number];
export const LOCALE_STORAGE_KEY = 'colmena.lang';

const dicts: Record<string, Dict> = { es, en };
let locale: Locale = 'es';

const isLocale = (l: unknown): l is Locale => (LOCALES as readonly unknown[]).includes(l);

export function setLocale(l: string) {
	if (!isLocale(l)) return;
	locale = l;
	if (typeof document !== 'undefined') document.documentElement.lang = l;
}
export function getLocale(): Locale {
	return locale;
}

/** Idioma para `Intl` y `toLocaleString`: el mismo que el de la interfaz. */
export const intlLocale = (): string => locale;

/** Idioma del navegador (`navigator.language`) reducido a uno de los nuestros; si no lo tenemos, español. */
export function detectLocale(languages: readonly string[] | undefined): Locale {
	for (const raw of languages ?? []) {
		const base = raw.toLowerCase().split('-')[0];
		if (isLocale(base)) return base;
	}
	return 'es';
}

/**
 * Arranque: usa el idioma guardado; en la primera visita mira `navigator.language`, lo guarda y no envía nada fuera.
 * Sin `localStorage` (pruebas, modo privado estricto) deja el español.
 */
export function initLocale(): Locale {
	if (typeof localStorage === 'undefined') return locale;
	let chosen: string | null = null;
	try {
		chosen = localStorage.getItem(LOCALE_STORAGE_KEY);
	} catch {
		/* almacenamiento bloqueado: se usa el idioma del navegador sin guardarlo */
	}
	if (!isLocale(chosen)) {
		chosen = detectLocale(typeof navigator === 'undefined' ? undefined : [...(navigator.languages ?? []), navigator.language]);
		try {
			localStorage.setItem(LOCALE_STORAGE_KEY, chosen);
		} catch {
			/* sin guardar */
		}
	}
	setLocale(chosen);
	return locale;
}

/** Cambio explícito del usuario: se guarda y la interfaz se recarga para que todo el texto cambie a la vez. */
export function chooseLocale(l: Locale, reload: () => void = () => location.reload()) {
	try {
		localStorage.setItem(LOCALE_STORAGE_KEY, l);
	} catch {
		/* sin guardar: vale para esta visita */
	}
	setLocale(l);
	reload();
}

/**
 * Traduce con marcadores {nombre}. Si falta la clave en el idioma actual, cae al español.
 * Plural: con `n: 1`, si existe la clave hermana `<clave>One` se usa esa («1 cosa», no «1 cosas»).
 */
export function t(key: MessageKey, params?: Record<string, string | number>): string {
	const one = params?.n === 1 ? (`${key}One` as MessageKey) : undefined;
	const raw = (one && (dicts[locale]?.[one] ?? es[one])) || dicts[locale]?.[key] || es[key] || key;
	if (!params) return raw;
	return raw.replace(/\{(\w+)\}/g, (_, k: string) => String(params[k] ?? `{${k}}`));
}

/**
 * Traduce un texto de `server.properties` (Label, Description o Locked) por `Setting.Key`.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tProp(key: string, field: PropCatalogField, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return PROPS_EN[key]?.[field] ?? fallback;
}

/**
 * Traduce la descripción de un software de Minecraft por `Software.ID`.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tSoftware(id: string, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return SOFTWARE_EN[id] ?? fallback;
}

/**
 * Traduce el nombre o el resumen de una receta por `Recipe.ID`.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tRecipe(id: string, field: RecipeCatalogField, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return RECIPES_EN[id]?.[field] ?? fallback;
}

/**
 * Traduce el motivo (`why`) de un elemento de una receta por `Recipe.ID` e `Item.ID`.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tRecipeWhy(recipeId: string, itemId: string, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	const hit = RECIPES_EN[recipeId]?.why[itemId];
	if (hit) return hit;
	if (fallback === 'Lo necesita otro de la receta.') return RECIPE_DEP_WHY_EN;
	return fallback;
}

/**
 * Traduce una nota de una receta por `Recipe.ID` y posición.
 * En español, si el valor llega vacío o si no hay traducción, devuelve tal cual lo que mandó la API.
 */
export function tRecipeNote(recipeId: string, index: number, fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return RECIPES_EN[recipeId]?.notes?.[index] ?? fallback;
}

function resolveDiag(spec: DiagnosticTextFn | undefined, params: Record<string, string>, fallback: string): string {
	if (!fallback || !spec) return fallback;
	return (typeof spec === 'function' ? spec(params) : spec) ?? fallback;
}

/**
 * Traduce título, detalle y consejo de un incidente del doctor por `Incident.rule` + `Incident.params`.
 * En español o si falta traducción/datos, devuelve el texto de la API como respaldo.
 */
export function tIncident(incident: {
	rule: string;
	title: string;
	detail: string;
	hint?: string;
	params?: Record<string, string>;
}): { title: string; detail: string; hint?: string } {
	const base = { title: incident.title, detail: incident.detail, ...(incident.hint !== undefined ? { hint: incident.hint } : {}) };
	if (locale !== 'en') return base;
	const spec = DOCTOR_RULES_EN[incident.rule];
	if (!spec) return base;
	const p = incident.params ?? {};
	return {
		title: resolveDiag(spec.title, p, incident.title),
		detail: resolveDiag(spec.detail, p, incident.detail),
		...(incident.hint !== undefined ? { hint: resolveDiag(spec.hint, p, incident.hint) } : {})
	};
}

/**
 * Traduce título, detalle y aviso de un arreglo propuesto (`doctor.Fix`) por `Fix.code` + `Fix.params`.
 * Nunca toca `command`. Con datos desconocidos cae al texto de la API.
 */
export function tFix(fix: {
	action: string;
	code?: string;
	title: string;
	detail?: string;
	params?: Record<string, string>;
	warning?: string;
}): { title: string; detail?: string; warning?: string } {
	const base = {
		title: fix.title,
		...(fix.detail !== undefined ? { detail: fix.detail } : {}),
		...(fix.warning !== undefined ? { warning: fix.warning } : {})
	};
	if (locale !== 'en') return base;
	const spec = fix.code ? DOCTOR_FIXES_EN[fix.code] : undefined;
	const p = fix.params ?? {};
	return {
		title: resolveDiag(spec?.title, p, fix.title),
		...(fix.detail !== undefined ? { detail: resolveDiag(spec?.detail, p, fix.detail) } : {}),
		...(fix.warning !== undefined ? { warning: FIX_WARNINGS_EN[fix.warning] ?? fix.warning } : {})
	};
}

/**
 * Traduce título, detalle y consejo de una comprobación previa (`server.Check`) por `Check.code` (o `Check.id`) + `Check.params`.
 * En español o sin coincidencia devuelve el texto de la API como respaldo.
 */
export function tCheck(check: {
	id: string;
	code?: string;
	title: string;
	detail: string;
	fix?: string;
	params?: Record<string, string>;
}): { title: string; detail: string; fix?: string } {
	const base = { title: check.title, detail: check.detail, ...(check.fix !== undefined ? { fix: check.fix } : {}) };
	if (locale !== 'en') return base;
	const spec = (check.code ? PREFLIGHT_CHECKS_EN[check.code] : undefined) ?? PREFLIGHT_BY_ID_EN[check.id];
	if (!spec) return base;
	const p = check.params ?? {};
	return {
		title: resolveDiag(spec.title, p, check.title),
		detail: resolveDiag(spec.detail, p, check.detail),
		...(check.fix !== undefined ? { fix: resolveDiag(spec.fix, p, check.fix) } : {})
	};
}

/**
 * Traduce título, detalle y consejo de un hallazgo de revisión (`content.Finding`) por `Finding.code` + `Finding.params`.
 * Si el hallazgo no trae `params` (p. ej. generado en cliente por `compat.ts` ya localizado), se conserva tal cual.
 */
export function tFinding(finding: {
	id: string;
	code: string;
	title: string;
	detail: string;
	fix?: string;
	params?: Record<string, string>;
}): { title: string; detail: string; fix?: string } {
	const base = { title: finding.title, detail: finding.detail, ...(finding.fix !== undefined ? { fix: finding.fix } : {}) };
	if (locale !== 'en') return base;
	const p = finding.params;
	if (finding.code === 'known_issue') {
		const issue = p?.issue ?? (finding.id.startsWith('known:') ? finding.id.slice('known:'.length) : '');
		const spec = KNOWN_ISSUES_EN[issue];
		if (!spec) return base;
		const params = p ?? {};
		return {
			title: resolveDiag(spec.title, params, finding.title),
			detail: resolveDiag(spec.detail, params, finding.detail),
			...(finding.fix !== undefined ? { fix: resolveDiag(spec.fix, params, finding.fix) } : {})
		};
	}
	if (!p) return base;
	const spec = AUDIT_FINDINGS_EN[finding.code];
	if (!spec) return base;
	return {
		title: resolveDiag(spec.title, p, finding.title),
		detail: resolveDiag(spec.detail, p, finding.detail),
		...(finding.fix !== undefined ? { fix: resolveDiag(spec.fix, p, finding.fix) } : {})
	};
}

function resolveCoded(spec: CodedTextFn | undefined, params: Record<string, string> | undefined, fallback: string): string {
	if (!spec) return fallback;
	return (typeof spec === 'function' ? spec(params ?? {}) : spec) ?? fallback;
}

/* ---------- Asistente y guía de creación ---------- */

export function tAssistantMissing(code: string | undefined, fallback: string | undefined): string {
	if (!fallback || locale !== 'en') return fallback ?? '';
	if (code && ASSISTANT_MISSING_EN[code]) return ASSISTANT_MISSING_EN[code];
	return ASSISTANT_MISSING_FALLBACK_EN[fallback] ?? fallback;
}

export function tAssistantMessage(msg: { text: string; code?: string; params?: Record<string, string> }): string {
	if (locale !== 'en' || !msg.code) return msg.text;
	return resolveCoded(ASSISTANT_MESSAGES_EN[msg.code], msg.params, msg.text);
}

export function tAssistantNotice(
	text: string,
	coded?: { code?: string; params?: Record<string, string> },
	actionTitle?: (id: string, fallback: string) => string
): string {
	if (!text || locale !== 'en') return text;
	if (coded?.code && ASSISTANT_NOTICES_EN[coded.code]) {
		const params = { ...(coded.params ?? {}) };
		if (params.key && PROPS_EN[params.key]?.label) params.label = PROPS_EN[params.key].label;
		if (params.action && params.title && actionTitle) params.title = actionTitle(params.action, params.title);
		return resolveCoded(ASSISTANT_NOTICES_EN[coded.code], params, text);
	}
	return translateExplainNoticeEn(text);
}

export function tProposalTitle(
	p: { kind: string; title: string; action?: string; key?: string; value?: string; content?: { name: string } },
	actionTitle?: (id: string, fallback: string) => string
): string {
	if (locale !== 'en') return p.title;
	if (p.kind === 'action' && p.action && actionTitle) return actionTitle(p.action, p.title);
	if (p.kind === 'setting' && p.key) {
		const lbl = PROPS_EN[p.key]?.label;
		if (lbl) {
			const idx = p.title.indexOf(': ');
			return idx >= 0 ? `${lbl}${p.title.slice(idx)}` : `${lbl}: ${p.value ?? ''}`.trim();
		}
	}
	if (p.kind === 'install' && p.content?.name) return `Install ${p.content.name}`;
	if (p.kind === 'remove' && p.content?.name) return `Remove ${p.content.name}`;
	if (p.kind === 'version' && p.value) return `Switch to Minecraft ${p.value}`;
	return p.title;
}

export function tProposalWarning(p: { warning?: string; warning_code?: string; warning_params?: Record<string, string> }): string {
	const raw = p.warning ?? '';
	if (!raw || locale !== 'en') return raw;
	if (p.warning_code && PROPOSAL_WARNINGS_EN[p.warning_code]) {
		return resolveCoded(PROPOSAL_WARNINGS_EN[p.warning_code], p.warning_params, raw);
	}
	return FIX_WARNINGS_EN[raw] ?? raw;
}

export function tProposalWhyNot(
	p: { why_not?: string; why_not_code?: string },
	localizePhrase?: (s: string) => string
): string {
	const raw = p.why_not ?? '';
	if (!raw || locale !== 'en') return raw;
	if (p.why_not_code && PROPOSAL_WHY_NOT_EN[p.why_not_code]) return PROPOSAL_WHY_NOT_EN[p.why_not_code];
	return localizePhrase ? localizePhrase(raw) : raw;
}

export function tPlanStep<T extends { key: string; label: string; options?: { value: string; label: string; detail?: string }[] }>(step: T): T {
	if (locale !== 'en') return step;
	const spec = PLAN_STEPS_EN[step.key];
	if (!spec) return step;
	return {
		...step,
		label: spec.label,
		...(step.options
			? {
					options: step.options.map((o) => {
						const ov = spec.options?.[o.value];
						return ov ? { ...o, label: ov.label, ...(o.detail !== undefined ? { detail: ov.detail ?? o.detail } : {}) } : o;
					})
				}
			: {})
	};
}

export function tPlanSummary(d: { software_name: string; mc_version: string; ram_mb: number; max_players: number; items: { name: string; version: string }[]; summary: string }): string {
	if (locale !== 'en') return d.summary;
	const list = d.items.map((x) => `${x.name} ${x.version}`.trim()).filter(Boolean);
	const players = d.max_players === 1 ? '1 player' : `${d.max_players} players`;
	let out = `create a ${d.software_name} ${d.mc_version} server with ${d.ram_mb} MB for ${players}`;
	if (list.length) out += ` and install ${list.join(', ')}`;
	return out;
}

export function tPlanReply(d: { software_name: string; mc_version: string; players: number; reply: string; used_ai: boolean }): string {
	if (!d.reply || locale !== 'en') return d.reply;
	const fallbackEs = `Un servidor ${d.software_name} ${d.mc_version} para ${d.players} jugadores.`;
	if (d.reply === fallbackEs) {
		return `A ${d.software_name} ${d.mc_version} server for ${d.players} ${d.players === 1 ? 'player' : 'players'}.`;
	}
	return d.reply;
}

export function tPlanWhy(item: { why: string; why_code?: string }): string {
	if (!item.why || locale !== 'en') return item.why;
	return (item.why_code && PLAN_WHY_EN[item.why_code]) || item.why;
}

export function tPlanNote(text: string, coded?: { code?: string; params?: Record<string, string> }): string {
	if (!text || locale !== 'en') return text;
	if (coded?.code && PLAN_NOTES_EN[coded.code]) return resolveCoded(PLAN_NOTES_EN[coded.code], coded.params, text);
	return text;
}

export function tPlanDrop(drop: { name: string; reason: string; code?: string; params?: Record<string, string> }): string {
	if (!drop.reason || locale !== 'en') return drop.reason;
	if (drop.code && PLAN_DROPS_EN[drop.code]) return resolveCoded(PLAN_DROPS_EN[drop.code], drop.params, drop.reason);
	return drop.reason;
}

/* ---------- Actualizaciones, staging y rendimiento ---------- */

export function tUpdateTitle(u: { title: string; title_code?: string; title_params?: Record<string, string> }): string {
	if (!u.title || locale !== 'en') return u.title;
	if (u.title_code && UPDATE_TITLES_EN[u.title_code]) return resolveCoded(UPDATE_TITLES_EN[u.title_code], u.title_params, u.title);
	if (u.title === 'Instalar spark') return 'Install spark';
	if (u.title.startsWith('Receta: ')) {
		const rawName = u.title.slice('Receta: '.length);
		return `Recipe: ${rawName}`;
	}
	return u.title;
}

export function tUpdateRisk(risk: { id: string; title: string; detail: string; params?: Record<string, string> }): { title: string; detail: string } {
	if (locale !== 'en') return { title: risk.title, detail: risk.detail };
	const spec = UPDATE_RISKS_EN[risk.id];
	if (!spec) return { title: risk.title, detail: risk.detail };
	return {
		title: resolveCoded(spec.title, risk.params, risk.title),
		detail: resolveCoded(spec.detail, risk.params, risk.detail)
	};
}

export function tUpdateNote(text: string, coded?: { code?: string; params?: Record<string, string> }): string {
	if (!text || locale !== 'en') return text;
	if (coded?.code && UPDATE_NOTES_EN[coded.code]) {
		const params = coded.params ? { ...coded.params } : undefined;
		if (params?.reason) params.reason = translateContentWarningEn(params.reason);
		return resolveCoded(UPDATE_NOTES_EN[coded.code], params, text);
	}
	const skipped = /^«(.+)» no se instala: (.+)$/.exec(text);
	if (skipped) return `“${skipped[1]}” will not be installed: ${translateContentWarningEn(skipped[2])}`;
	return text;
}

export function tUpdateChange(c: { name: string; detail?: string }): { name: string; detail?: string } {
	if (locale !== 'en') return { name: c.name, detail: c.detail };
	const name = c.name === 'Mundo' ? 'World' : c.name;
	let detail = c.detail;
	if (detail === 'lo necesita otro') detail = 'required by another';
	else if (detail === 'el de la copia sustituye al de aquí') detail = 'the copy’s world replaces this one';
	else if (detail?.startsWith('sin versión para ')) detail = `no version for ${detail.slice('sin versión para '.length)}`;
	else if (detail) {
		const files = /^(\d+) archivos?$/.exec(detail);
		if (files) detail = `${files[1]} ${files[1] === '1' ? 'file' : 'files'}`;
	}
	return { name, detail };
}

export function tUpdateRevertNote(u: { revert_note: string; revert_code?: string; revert_params?: Record<string, string> }): string {
	if (!u.revert_note || locale !== 'en') return u.revert_note;
	if (u.revert_code && UPDATE_REVERT_EN[u.revert_code]) return resolveCoded(UPDATE_REVERT_EN[u.revert_code], u.revert_params, u.revert_note);
	return u.revert_note;
}

function tCheckReason(check: { error: string; error_code?: string; error_params?: Record<string, string>; incidents?: { rule: string; title: string; detail: string; hint?: string; params?: Record<string, string> }[]; findings?: { id: string; code: string; title: string; detail: string; fix?: string; params?: Record<string, string> }[] } | null | undefined): string {
	if (!check) return '';
	const parts: string[] = [];
	if (check.error) {
		parts.push(check.error_code && UPDATE_CHECK_ERRORS_EN[check.error_code] ? resolveCoded(UPDATE_CHECK_ERRORS_EN[check.error_code], check.error_params, check.error) : check.error);
	}
	for (const inc of (check.incidents ?? []).slice(0, 3)) parts.push(tIncident(inc).title);
	for (const f of (check.findings ?? []).slice(0, 3)) parts.push(tFinding(f).title);
	return parts.join('; ');
}

export function tUpdateError(u: {
	error: string;
	error_code?: string;
	check?: { error: string; error_code?: string; error_params?: Record<string, string>; incidents?: { rule: string; title: string; detail: string; hint?: string; params?: Record<string, string> }[]; findings?: { id: string; code: string; title: string; detail: string; fix?: string; params?: Record<string, string> }[] } | null;
	revert_check?: { error: string; error_code?: string; error_params?: Record<string, string>; incidents?: { rule: string; title: string; detail: string; hint?: string; params?: Record<string, string> }[]; findings?: { id: string; code: string; title: string; detail: string; fix?: string; params?: Record<string, string> }[] } | null;
}): string {
	if (!u.error || locale !== 'en') return u.error;
	const base = u.error_code ? UPDATE_ERRORS_EN[u.error_code] : undefined;
	if (!base) return translateSavedErrorEn(u.error);
	if (u.error_code === 'update.check_failed' || u.error_code === 'update.auto_reverted') {
		const why = tCheckReason(u.check);
		return why ? `${base}: ${why}` : base;
	}
	if (u.error_code === 'update.revert_check_failed') {
		const why = tCheckReason(u.revert_check);
		return why ? `${base}: ${why}` : base;
	}
	return base;
}

export function tStagingWarning(text: string, coded?: { code?: string; params?: Record<string, string> }): string {
	if (!text || locale !== 'en') return text;
	if (coded?.code && STAGING_WARNINGS_EN[coded.code]) return resolveCoded(STAGING_WARNINGS_EN[coded.code], coded.params, text);
	return text;
}

export function tPerfNote(p: { note: string; note_code?: string; note_params?: Record<string, string> }): string {
	if (!p.note || locale !== 'en') return p.note;
	if (p.note_code && PERF_NOTES_EN[p.note_code]) return resolveCoded(PERF_NOTES_EN[p.note_code], p.note_params, p.note);
	return p.note;
}

export function tPerfUploadNotice(fallback: string): string {
	if (!fallback || locale !== 'en') return fallback;
	return PERF_UPLOAD_NOTICE_EN;
}

export function tPerfTitle(r: { title: string; title_code?: string; title_params?: Record<string, string> }): string {
	if (!r.title || locale !== 'en') return r.title;
	if (r.title_code && PERF_TITLES_EN[r.title_code]) return resolveCoded(PERF_TITLES_EN[r.title_code], r.title_params, r.title);
	return r.title;
}

export function tPerfAdvice(text: string, coded?: { code?: string; params?: Record<string, string> }): string {
	if (!text || locale !== 'en') return text;
	if (coded?.code && PERF_ADVICE_EN[coded.code]) return resolveCoded(PERF_ADVICE_EN[coded.code], coded.params, text);
	return text;
}

export function tTaskStep(
	input: string | { step: string; step_code?: string; step_params?: Record<string, string> }
): string {
	const step = typeof input === 'string' ? input : input.step;
	if (!step || locale !== 'en') return step;
	if (typeof input !== 'string' && input.step_code && CODED_STEPS_EN[input.step_code]) {
		return resolveCoded(CODED_STEPS_EN[input.step_code], input.step_params, step);
	}
	return translateStepTextEn(step);
}

export function tTaskMessage(
	input: string | { message: string; message_code?: string; message_params?: Record<string, string> }
): string {
	const message = typeof input === 'string' ? input : input.message;
	if (!message || locale !== 'en') return message;
	if (typeof input !== 'string' && input.message_code && CODED_MESSAGES_EN[input.message_code]) {
		return resolveCoded(CODED_MESSAGES_EN[input.message_code], input.message_params, message);
	}
	return translateTaskMessageEn(message);
}

export function tSavedError(
	input: string | { error?: string; error_code?: string; error_params?: Record<string, string> } | null | undefined
): string {
	const error = typeof input === 'string' ? input : (input?.error ?? '');
	if (!error || locale !== 'en') return error;
	if (input && typeof input !== 'string' && input.error_code && CODED_ERRORS_EN[input.error_code]) {
		return resolveCoded(CODED_ERRORS_EN[input.error_code], input.error_params, error);
	}
	return translateSavedErrorEn(error);
}

export function tInstanceError(inst: {
	last_error: string;
	last_error_code?: string;
	last_error_params?: Record<string, string>;
}): string {
	return tSavedError({
		error: inst.last_error,
		error_code: inst.last_error_code,
		error_params: inst.last_error_params
	});
}

export function tBackupWarning(text: string, coded?: { code?: string; params?: Record<string, string> }): string {
	if (!text || locale !== 'en') return text;
	if (coded?.code && BACKUP_WARNINGS_EN[coded.code]) {
		return resolveCoded(BACKUP_WARNINGS_EN[coded.code], coded.params, text);
	}
	return translateBackupWarningEn(text);
}

export function tInstanceWarning(text: string, coded?: { code?: string; params?: Record<string, string> }): string {
	if (!text || locale !== 'en') return text;
	void coded;
	return translateInstanceWarningEn(text);
}

export function tModpackWarning(text: string): string {
	if (!text || locale !== 'en') return text;
	return translateModpackWarningEn(text);
}

export function tContentWarning(text: string): string {
	if (!text || locale !== 'en') return text;
	return translateContentWarningEn(text);
}

export function tContentReason(text: string): string {
	if (!text || locale !== 'en') return text;
	return translateContentWarningEn(text);
}

export function tWorldNote(text: string): string {
	if (!text || locale !== 'en') return text;
	return translateWorldNoteEn(text);
}

export function tWorldProblem(text: string): string {
	if (!text || locale !== 'en') return text;
	return translateWorldProblemEn(text);
}

export function tSystemLine(text: string): string {
	if (!text || locale !== 'en') return text;
	return translateSystemLineEn(text);
}

/* ---------- Acceso e invitación ---------- */

export function tAccessWarning(text: string, code?: string): string {
	if (!text || locale !== 'en') return text;
	return (code && ACCESS_WARNINGS_EN[code]) || text;
}

export function tInviteCard(card: InviteCardInput): { steps: string[]; text: string; warnings: string[] } {
	if (locale !== 'en') return { steps: card.steps, text: card.text, warnings: card.warnings };
	const steps = buildInviteStepsEn(card);
	const text = buildInviteTextEn(card, steps);
	const warnings = card.warnings.map((w, i) => {
		const code = card.warning_codes?.[i];
		return (code && INVITE_WARNINGS_EN[code]) || w;
	});
	return { steps, text, warnings };
}
