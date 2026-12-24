import { describe, expect, it } from 'vitest';
import { cronOnDay, cronToDraft, DEFAULT_CRON, describeCron, draftError, draftToCron, isValidCron, parseCron } from '../src/lib/cron';

describe('cron', () => {
	it('acepta y rechaza lo mismo que el servidor', () => {
		for (const ok of ['0 4 * * *', '*/15 * * * *', '0 4 * * 1-5', '30 18 * * 5,6', '0 0 1 */2 *', '0 11 * * 7', '5/10 * * * *']) expect(isValidCron(ok), ok).toBe(true);
		for (const bad of ['', '0 4 * *', '60 * * * *', '* 24 * * *', '* * 0 * *', '* * * 13 *', '* * * * 8', '*/0 * * * *', 'a b c d e', '1-0 * * * *', '0 4 * * * *']) expect(isValidCron(bad), bad).toBe(false);
	});
	it('el 7 es domingo y los pasos se expanden', () => {
		expect(parseCron('0 0 * * 7')?.weekdays).toEqual([0]);
		expect(parseCron('*/20 * * * *')?.minutes).toEqual([0, 20, 40]);
		expect(parseCron('5/20 * * * *')?.minutes).toEqual([5, 25, 45]);
	});
	it('si se restringen día del mes y de la semana, basta con uno', () => {
		const c = parseCron('0 4 13 * 5')!;
		expect(cronOnDay(c, 12, 13, 2)).toBe(true); // día 13, martes
		expect(cronOnDay(c, 12, 18, 5)).toBe(true); // viernes
		expect(cronOnDay(c, 12, 18, 3)).toBe(false);
		expect(cronOnDay(parseCron('0 4 * * 1')!, 12, 21, 1)).toBe(true);
		expect(cronOnDay(parseCron('0 4 * 6 *')!, 12, 21, 1)).toBe(false);
	});
	it('del editor amigable a la expresión y de vuelta', () => {
		const d = { ...DEFAULT_CRON };
		expect(draftToCron({ ...d, mode: 'daily', hour: 4, minute: 30 })).toBe('30 4 * * *');
		expect(draftToCron({ ...d, mode: 'weekly', hour: 18, minute: 0, days: [6, 5] })).toBe('0 18 * * 5,6');
		expect(draftToCron({ ...d, mode: 'monthly', hour: 3, minute: 5, dom: 15 })).toBe('5 3 15 * *');
		expect(draftToCron({ ...d, mode: 'hours', every: 6, minute: 10 })).toBe('10 */6 * * *');
		expect(draftToCron({ ...d, mode: 'minutes', every: 15 })).toBe('*/15 * * * *');
		for (const e of ['30 4 * * *', '0 18 * * 5,6', '5 3 15 * *', '10 */6 * * *', '*/15 * * * *']) expect(draftToCron(cronToDraft(e))).toBe(e);
		expect(cronToDraft('0 4 * * 1-5')).toMatchObject({ mode: 'weekly', days: [1, 2, 3, 4, 5] });
		expect(cronToDraft('0 4 1 6 *').mode).toBe('custom');
		expect(cronToDraft('basura').mode).toBe('custom');
	});
	it('marca los borradores incompletos', () => {
		expect(draftError({ ...DEFAULT_CRON, mode: 'weekly', days: [] })).toBe('days');
		expect(draftError({ ...DEFAULT_CRON, mode: 'minutes', every: 0 })).toBe('invalid');
		expect(draftError({ ...DEFAULT_CRON, mode: 'daily', hour: 25 })).toBe('invalid');
		expect(draftError({ ...DEFAULT_CRON, mode: 'custom', raw: '* * *' })).toBe('invalid');
		expect(draftError(DEFAULT_CRON)).toBeNull();
	});
	it('describe en español', () => {
		expect(describeCron('0 4 * * *')).toBe('Todos los días a las 04:00');
		expect(describeCron('0 4 * * 1-5')).toBe('De lunes a viernes a las 04:00');
		expect(describeCron('30 18 * * 5,6')).toBe('Los viernes y sábados a las 18:30');
		expect(describeCron('0 11 * * 0,6')).toBe('Los fines de semana a las 11:00');
		expect(describeCron('*/5 * * * *')).toBe('Cada 5 minutos');
		expect(describeCron('0 */6 * * *')).toBe('Cada 6 horas, en el minuto 0');
		expect(describeCron('0 3 15 * *')).toBe('El día 15 de cada mes a las 03:00');
		expect(describeCron('0 4 1 6 *')).toContain('Según la expresión');
	});
});
