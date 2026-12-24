import { describe, expect, it } from 'vitest';
import { buildGrid, layoutMarks, nextRuns, wallClock, weekOf } from '../src/lib/weekGrid';
import { fromApiSchedule } from '../src/lib/model';

const TZ = 'America/Bogota'; // UTC-5, sin cambio de hora
// Miércoles 23 de diciembre de 2026, 14:32 en Bogotá = 19:32 UTC.
const NOW = Date.UTC(2026, 11, 23, 19, 32);
const sch = (o: Record<string, unknown>) => fromApiSchedule({ id: 's', name: 'x', enabled: true, steps: [], ...o });

describe('semana del programador', () => {
	it('reloj de pared en la zona de la instancia', () => {
		expect(wallClock(NOW, TZ)).toMatchObject({ year: 2026, month: 12, day: 23, hour: 14, minute: 32, weekday: 3 });
		expect(wallClock(Date.UTC(2026, 11, 24, 3, 0), TZ)).toMatchObject({ day: 23, hour: 22 });
		expect(wallClock(Date.UTC(2026, 11, 24, 5, 0), TZ)).toMatchObject({ day: 24, hour: 0 }); // medianoche, no «24»
	});
	it('la semana empieza el lunes y «ahora» cae en su día y minuto', () => {
		const w = weekOf(NOW, TZ);
		expect(w.days.map((d) => d.day)).toEqual([21, 22, 23, 24, 25, 26, 27]);
		expect(w.days.map((d) => d.weekday)).toEqual([1, 2, 3, 4, 5, 6, 0]);
		expect(w.nowDay).toBe(2);
		expect(w.nowMinute).toBe(14 * 60 + 32);
		expect(w.endMs - w.startMs).toBe(7 * 86_400_000);
	});
	it('la semana cruza el cambio de mes', () => {
		const w = weekOf(Date.UTC(2026, 11, 31, 12), TZ); // jueves 31
		expect(w.days.map((d) => [d.month, d.day])).toEqual([[12, 28], [12, 29], [12, 30], [12, 31], [1, 1], [1, 2], [1, 3]]);
	});
	it('coloca las tareas por reloj en su día y hora', () => {
		const w = weekOf(NOW, TZ);
		const g = buildGrid([sch({ id: 'a', trigger: { type: 'cron', cron: '0 4 * * *' } }), sch({ id: 'b', trigger: { type: 'cron', cron: '30 18 * * 5,6' } })], w, TZ);
		expect(g.marks.filter((m) => m.scheduleId === 'a')).toHaveLength(7);
		expect(g.marks.filter((m) => m.scheduleId === 'b')).toEqual([
			{ scheduleId: 'b', day: 4, minute: 18 * 60 + 30 },
			{ scheduleId: 'b', day: 5, minute: 18 * 60 + 30 }
		]);
	});
	it('separa lo frecuente, lo que va por suceso y lo desactivado', () => {
		const w = weekOf(NOW, TZ);
		const g = buildGrid(
			[
				sch({ id: 'f', trigger: { type: 'cron', cron: '*/5 * * * *' } }),
				sch({ id: 'e', trigger: { type: 'event', event: 'crashed' } }),
				sch({ id: 'o', enabled: false, trigger: { type: 'cron', cron: '0 4 * * *' } }),
				sch({ id: 'i', trigger: { type: 'interval', every_s: 21600 }, next_run_at: new Date(Date.UTC(2026, 11, 23, 23, 0)).toISOString() }),
				sch({ id: 'n', trigger: { type: 'interval', every_s: 21600 } })
			],
			w,
			TZ
		);
		expect(g.frequent).toEqual([{ scheduleId: 'f', label: 5 }]);
		expect(g.events).toEqual(['e']);
		expect(g.unplaced).toEqual(['n']);
		expect(g.marks.some((m) => m.scheduleId === 'o')).toBe(false);
		const iv = g.marks.filter((m) => m.scheduleId === 'i');
		expect(iv).toHaveLength(28); // cada 6 h durante 7 días
		expect(new Set(iv.map((m) => m.minute % 360)).size).toBe(1);
	});
	it('próximas ejecuciones de un cron', () => {
		const r = nextRuns('0 4 * * *', TZ, NOW, 2);
		expect(r).toEqual([Date.UTC(2026, 11, 24, 9, 0), Date.UTC(2026, 11, 25, 9, 0)]);
		expect(nextRuns('0 15 * * *', TZ, NOW, 1)).toEqual([Date.UTC(2026, 11, 23, 20, 0)]); // hoy a las 15:00
		expect(nextRuns('basura', TZ, NOW)).toEqual([]);
		expect(nextRuns('0 0 31 2 *', TZ, NOW)).toEqual([]);
	});
	it('reparte en carriles lo que se pisa y deja suelto lo demás', () => {
		const L = layoutMarks([
			{ scheduleId: 'a', day: 0, minute: 240 },
			{ scheduleId: 'b', day: 0, minute: 250 },
			{ scheduleId: 'c', day: 0, minute: 600 },
			{ scheduleId: 'd', day: 1, minute: 240 }
		]);
		const by = Object.fromEntries(L.map((m) => [m.scheduleId, m]));
		expect([by.a.lane, by.a.lanes, by.b.lane, by.b.lanes]).toEqual([0, 2, 1, 2]);
		expect([by.c.lane, by.c.lanes]).toEqual([0, 1]);
		expect([by.d.lane, by.d.lanes]).toEqual([0, 1]);
	});
});
