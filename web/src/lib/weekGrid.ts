/**
 * Cuadrícula semanal del programador: coloca las tareas en una semana (lunes a domingo) según la hora de la zona
 * horaria de la instancia. Todo se calcula con la hora «de pared» de esa zona, sin librerías.
 */
import { cronOnDay, parseCron } from './cron';
import type { Schedule } from './types';

export interface Wall {
	year: number;
	month: number; // 1–12
	day: number;
	hour: number;
	minute: number;
	/** 0 = domingo. */
	weekday: number;
}

const WEEKDAYS: Record<string, number> = { Sun: 0, Mon: 1, Tue: 2, Wed: 3, Thu: 4, Fri: 5, Sat: 6 };
const fmtCache = new Map<string, Intl.DateTimeFormat>();
function formatter(tz: string): Intl.DateTimeFormat {
	let f = fmtCache.get(tz);
	if (!f) {
		f = new Intl.DateTimeFormat('en-US', { timeZone: tz || undefined, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', weekday: 'short' });
		fmtCache.set(tz, f);
	}
	return f;
}

/** Reloj de pared de un instante en una zona IANA (`''` = la del sistema). Una zona inexistente cae en la del sistema. */
export function wallClock(ms: number, tz: string): Wall {
	let f: Intl.DateTimeFormat;
	try {
		f = formatter(tz);
	} catch {
		f = formatter('');
	}
	const o: Record<string, string> = {};
	for (const p of f.formatToParts(new Date(ms))) o[p.type] = p.value;
	return { year: +o.year, month: +o.month, day: +o.day, hour: +o.hour % 24, minute: +o.minute, weekday: WEEKDAYS[o.weekday] ?? 0 };
}

export const isValidZone = (tz: string) => {
	try {
		formatter(tz);
		return true;
	} catch {
		return false;
	}
};

export const browserZone = (): string => new Intl.DateTimeFormat().resolvedOptions().timeZone;

/** ¿Marcan ahora mismo la misma hora? */
export function sameClock(a: string, b: string, now: number): boolean {
	const [x, y] = [wallClock(now, a), wallClock(now, b)];
	return x.day === y.day && x.hour === y.hour && x.minute === y.minute;
}

export interface WeekDay {
	/** 0 = lunes … 6 = domingo. */
	index: number;
	year: number;
	month: number;
	day: number;
	weekday: number;
}
export interface Week {
	days: WeekDay[];
	/** Posición de «ahora»: día (0 = lunes) y minuto del día. */
	nowDay: number;
	nowMinute: number;
	/** Instantes (ms) de inicio y fin de la semana, aproximados con el desfase actual de la zona. */
	startMs: number;
	endMs: number;
}

export function weekOf(now: number, tz: string): Week {
	const w = wallClock(now, tz);
	const nowDay = (w.weekday + 6) % 7;
	const base = Date.UTC(w.year, w.month - 1, w.day - nowDay);
	const days: WeekDay[] = Array.from({ length: 7 }, (_, i) => {
		const d = new Date(base + i * 86_400_000);
		return { index: i, year: d.getUTCFullYear(), month: d.getUTCMonth() + 1, day: d.getUTCDate(), weekday: (i + 1) % 7 };
	});
	const nowWallMs = Date.UTC(w.year, w.month - 1, w.day, w.hour, w.minute);
	const offset = nowWallMs - Math.floor(now / 60_000) * 60_000;
	return { days, nowDay, nowMinute: w.hour * 60 + w.minute, startMs: base - offset, endMs: base + 7 * 86_400_000 - offset };
}

export interface Mark {
	scheduleId: string;
	day: number;
	minute: number;
}
export interface GridModel {
	marks: Mark[];
	/** Tareas que se repiten tan seguido que no caben como marcas: se dibujan como una franja. */
	frequent: { scheduleId: string; label: number }[];
	/** Tareas por suceso: no tienen hora. */
	events: string[];
	/** Tareas activas sin próxima hora conocida (p. ej. de intervalo recién creadas sin `next_run_at`). */
	unplaced: string[];
}

const MAX_MARKS_PER_TASK = 120;

export function buildGrid(schedules: readonly Schedule[], week: Week, tz: string): GridModel {
	const g: GridModel = { marks: [], frequent: [], events: [], unplaced: [] };
	for (const s of schedules) {
		if (!s.enabled) continue;
		const t = s.trigger;
		if (t.type === 'event') g.events.push(s.id);
		else if (t.type === 'cron') {
			const c = parseCron(t.cron);
			if (!c) {
				g.unplaced.push(s.id);
				continue;
			}
			const found: Mark[] = [];
			for (const d of week.days) {
				if (!cronOnDay(c, d.month, d.day, d.weekday)) continue;
				for (const h of c.hours) for (const m of c.minutes) found.push({ scheduleId: s.id, day: d.index, minute: h * 60 + m });
			}
			if (found.length > MAX_MARKS_PER_TASK) g.frequent.push({ scheduleId: s.id, label: Math.round((7 * 1440) / found.length) });
			else g.marks.push(...found);
		} else {
			const anchor = s.next_run_at ? Date.parse(s.next_run_at) : NaN;
			const step = t.every_s * 1000;
			if (!Number.isFinite(anchor) || !(step > 0)) {
				g.unplaced.push(s.id);
				continue;
			}
			if ((week.endMs - week.startMs) / step > MAX_MARKS_PER_TASK) {
				g.frequent.push({ scheduleId: s.id, label: Math.round(t.every_s / 60) });
				continue;
			}
			for (let at = anchor + Math.ceil((week.startMs - anchor) / step) * step; at < week.endMs; at += step) {
				const w = wallClock(at, tz);
				g.marks.push({ scheduleId: s.id, day: (w.weekday + 6) % 7, minute: w.hour * 60 + w.minute });
			}
		}
	}
	return g;
}

/** Próximas `n` ejecuciones de una expresión cron (instantes en ms), mirando hasta 400 días hacia delante. */
export function nextRuns(expr: string, tz: string, now: number, n = 3): number[] {
	const c = parseCron(expr);
	if (!c) return [];
	const w = wallClock(now, tz);
	const nowWall = Date.UTC(w.year, w.month - 1, w.day, w.hour, w.minute);
	const offset = nowWall - Math.floor(now / 60_000) * 60_000;
	// Con el desfase de ese día, no el de hoy: puede haber un cambio de hora por medio.
	const instant = (wall: number) => {
		const at = wall - offset;
		const x = wallClock(at, tz);
		return at + wall - Date.UTC(x.year, x.month - 1, x.day, x.hour, x.minute);
	};
	const out: number[] = [];
	for (let d = 0; d < 400 && out.length < n; d++) {
		const day = new Date(Date.UTC(w.year, w.month - 1, w.day + d));
		if (!cronOnDay(c, day.getUTCMonth() + 1, day.getUTCDate(), day.getUTCDay())) continue;
		for (const h of c.hours)
			for (const m of c.minutes) {
				const wall = Date.UTC(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate(), h, m);
				if (wall > nowWall && out.length < n) out.push(instant(wall));
			}
	}
	return out;
}

export interface LaidMark extends Mark {
	lane: number;
	lanes: number;
}
/**
 * Reparte en carriles las marcas de un mismo día que se pisarían (cada marca ocupa `span` minutos de alto)
 * para que no se tapen entre sí. Marcas sueltas ocupan todo el ancho.
 */
export function layoutMarks(marks: readonly Mark[], span = 40): LaidMark[] {
	const out: LaidMark[] = [];
	for (let day = 0; day < 7; day++) {
		const mine = marks.filter((m) => m.day === day).sort((a, b) => a.minute - b.minute || a.scheduleId.localeCompare(b.scheduleId));
		let cluster: LaidMark[] = [];
		let laneEnds: number[] = [];
		const flush = () => {
			for (const m of cluster) m.lanes = laneEnds.length;
			out.push(...cluster);
			cluster = [];
			laneEnds = [];
		};
		for (const m of mine) {
			if (cluster.length && m.minute >= Math.max(...laneEnds)) flush();
			let lane = laneEnds.findIndex((end) => m.minute >= end);
			if (lane < 0) lane = laneEnds.length;
			laneEnds[lane] = m.minute + span;
			cluster.push({ ...m, lane, lanes: 1 });
		}
		flush();
	}
	return out;
}
