import { t, type MessageKey } from './i18n';
/**
 * Expresiones cron de 5 campos (minuto hora día-del-mes mes día-de-la-semana), con las mismas reglas que el servidor
 * (internal/schedule/cron.go): números, `*`, listas, rangos y pasos; 0 y 7 son domingo; si se restringen a la vez el día
 * del mes y el de la semana, basta con que se cumpla uno.
 */
export interface ParsedCron {
	minutes: number[];
	hours: number[];
	days: number[];
	months: number[];
	weekdays: number[]; // 0 = domingo
	everyDay: boolean;
	everyWeekday: boolean;
}

function parseField(text: string, lowest: number, highest: number): number[] | null {
	const out = new Set<number>();
	for (const part of text.split(',')) {
		const [span, stepText, extra] = part.split('/');
		if (extra !== undefined || span === '') return null;
		const hasStep = stepText !== undefined;
		let step = 1;
		if (hasStep) {
			if (!/^\d+$/.test(stepText)) return null;
			step = Number(stepText);
			if (step < 1 || step > highest) return null;
		}
		let from = lowest;
		let to = highest;
		if (span !== '*') {
			const [a, b, c] = span.split('-');
			if (c !== undefined || !/^\d+$/.test(a)) return null;
			from = Number(a);
			if (b !== undefined) {
				if (!/^\d+$/.test(b)) return null;
				to = Number(b);
			} else if (!hasStep) to = from;
		}
		if (from < lowest || to > highest || from > to) return null;
		for (let v = from; v <= to; v += step) out.add(v);
	}
	return [...out].sort((x, y) => x - y);
}

export function parseCron(text: string): ParsedCron | null {
	const f = text.trim().split(/\s+/);
	if (f.length !== 5 || text.length > 200) return null;
	const bounds: [number, number][] = [[0, 59], [0, 23], [1, 31], [1, 12], [0, 7]];
	const parsed = f.map((x, i) => parseField(x, bounds[i][0], bounds[i][1]));
	if (parsed.some((p) => !p || !p.length)) return null;
	const wd = [...new Set((parsed[4] as number[]).map((d) => d % 7))].sort((a, b) => a - b);
	return {
		minutes: parsed[0]!,
		hours: parsed[1]!,
		days: parsed[2]!,
		months: parsed[3]!,
		weekdays: wd,
		everyDay: f[2].startsWith('*'),
		everyWeekday: f[4].startsWith('*')
	};
}

export const isValidCron = (text: string) => parseCron(text) !== null;

/** ¿Cae el cron en este día (año, mes 1–12, día 1–31, día de la semana 0 = domingo)? */
export function cronOnDay(c: ParsedCron, month: number, day: number, weekday: number): boolean {
	if (!c.months.includes(month)) return false;
	const d = c.days.includes(day);
	const w = c.weekdays.includes(weekday);
	if (c.everyDay && c.everyWeekday) return true;
	if (c.everyDay) return w;
	if (c.everyWeekday) return d;
	return d || w;
}

/* ---------- Editor amigable ---------- */
export type CronMode = 'minutes' | 'hours' | 'daily' | 'weekly' | 'monthly' | 'custom';
export interface CronDraft {
	mode: CronMode;
	/** Cada cuántos minutos u horas. */
	every: number;
	minute: number;
	hour: number;
	/** Días de la semana, 0 = domingo. */
	days: number[];
	dom: number;
	raw: string;
}

export const DEFAULT_CRON: CronDraft = { mode: 'daily', every: 15, minute: 0, hour: 4, days: [1, 2, 3, 4, 5], dom: 1, raw: '0 4 * * *' };

export function draftToCron(d: CronDraft): string {
	const days = [...new Set(d.days)].sort((a, b) => a - b).join(',');
	switch (d.mode) {
		case 'minutes':
			return `*/${d.every} * * * *`;
		case 'hours':
			return `${d.minute} */${d.every} * * *`;
		case 'daily':
			return `${d.minute} ${d.hour} * * *`;
		case 'weekly':
			return `${d.minute} ${d.hour} * * ${days || '*'}`;
		case 'monthly':
			return `${d.minute} ${d.hour} ${d.dom} * *`;
		default:
			return d.raw.trim();
	}
}

const isInt = (s: string) => /^\d+$/.test(s);
/** Reconoce las formas que el editor sabe dibujar; el resto cae en «avanzado» sin perder nada. */
export function cronToDraft(expr: string): CronDraft {
	const base = { ...DEFAULT_CRON, raw: expr };
	const f = expr.trim().split(/\s+/);
	if (f.length !== 5 || !isValidCron(expr)) return { ...base, mode: 'custom' };
	const [mi, h, dom, mo, dow] = f;
	const step = (s: string) => (/^\*\/\d+$/.test(s) ? Number(s.slice(2)) : 0);
	if (step(mi) && h === '*' && dom === '*' && mo === '*' && dow === '*') return { ...base, mode: 'minutes', every: step(mi) };
	if (isInt(mi) && step(h) && dom === '*' && mo === '*' && dow === '*') return { ...base, mode: 'hours', every: step(h), minute: Number(mi) };
	if (isInt(mi) && isInt(h) && mo === '*') {
		if (dom === '*' && dow === '*') return { ...base, mode: 'daily', minute: Number(mi), hour: Number(h) };
		if (dom === '*' && /^[0-7](,[0-7])*$/.test(dow) )
			return { ...base, mode: 'weekly', minute: Number(mi), hour: Number(h), days: dow.split(',').map((x) => Number(x) % 7) };
		if (dom === '*' && /^[0-7]-[0-7]$/.test(dow)) {
			const [a, b] = dow.split('-').map(Number);
			const days: number[] = [];
			for (let d = a; d <= b; d++) days.push(d % 7);
			return { ...base, mode: 'weekly', minute: Number(mi), hour: Number(h), days };
		}
		if (isInt(dom) && dow === '*') return { ...base, mode: 'monthly', minute: Number(mi), hour: Number(h), dom: Number(dom) };
	}
	return { ...base, mode: 'custom' };
}

/** Problemas del borrador: `null` si la expresión resultante es válida. */
export function draftError(d: CronDraft): 'invalid' | 'days' | null {
	if (d.mode === 'weekly' && !d.days.length) return 'days';
	if (d.mode === 'minutes' && !(d.every >= 1 && d.every <= 59)) return 'invalid';
	if (d.mode === 'hours' && !(d.every >= 1 && d.every <= 23)) return 'invalid';
	if (d.mode !== 'minutes' && d.mode !== 'custom' && !(d.minute >= 0 && d.minute <= 59)) return 'invalid';
	if ((d.mode === 'daily' || d.mode === 'weekly' || d.mode === 'monthly') && !(d.hour >= 0 && d.hour <= 23)) return 'invalid';
	if (d.mode === 'monthly' && !(d.dom >= 1 && d.dom <= 31)) return 'invalid';
	return isValidCron(draftToCron(d)) ? null : 'invalid';
}

/* ---------- Descripción (en el idioma de la interfaz) ---------- */
export const dayName = (i: number): string => t(`cron.day.${i}` as MessageKey);
export const dayLetter = (i: number): string => t(`cron.letter.${i}` as MessageKey);
const p2 = (n: number) => String(n).padStart(2, '0');
export const clock = (h: number, m: number) => `${p2(h)}:${p2(m)}`;

function listDays(days: number[]): string {
	const d = [...new Set(days)].sort((a, b) => a - b);
	const order = [1, 2, 3, 4, 5, 6, 0];
	const key = order.filter((x) => d.includes(x)).join();
	if (key === '1,2,3,4,5') return t('cron.days.weekdays');
	if (key === '6,0') return t('cron.days.weekend');
	if (d.length === 7) return t('cron.days.all');
	const names = order.filter((x) => d.includes(x)).map((x) => t(`cron.dayPl.${x}` as MessageKey));
	return t('cron.days.list', { names: names.length > 1 ? `${names.slice(0, -1).join(', ')}${t('cron.days.and')}${names[names.length - 1]}` : names[0] });
}

export function describeCron(expr: string): string {
	const d = cronToDraft(expr);
	const time = clock(d.hour, d.minute);
	switch (d.mode) {
		case 'minutes':
			return d.every === 1 ? t('cron.everyMinute') : t('cron.everyMinutes', { n: d.every });
		case 'hours':
			return d.every === 1 ? t('cron.descHour', { m: d.minute }) : t('cron.descHours', { n: d.every, m: d.minute });
		case 'daily':
			return t('cron.daily', { time });
		case 'weekly': {
			const s = listDays(d.days);
			return t('cron.weekly', { days: `${s.charAt(0).toUpperCase()}${s.slice(1)}`, time });
		}
		case 'monthly':
			return t('cron.monthly', { day: d.dom, time });
		default:
			return t('cron.custom', { expr: expr.trim() });
	}
}
