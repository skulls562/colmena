import { describe, expect, it } from 'vitest';
import { autoRestartState, fixBlock, sortIncidents, summarize, windowMinutes } from '../src/lib/minecraft/doctor';
import type { McAutoRestart, McFix, McIncident } from '../src/lib/minecraft/types';

const inc = (id: string, severity: 'warn' | 'bad', last_at: string): McIncident => ({ id, rule: id, severity, title: id, detail: '', count: 1, first_at: last_at, last_at, source: 'console', examples: [], fixes: [] });
const fix = (over: Partial<McFix> = {}): McFix => ({ action: 'set_ram', title: 'Subir', command: 'memoria del juego: 6144 MB', danger: false, admin_only: false, available: true, ...over });
const ar = (over: Partial<McAutoRestart> = {}): McAutoRestart => ({ enabled: false, max: 3, window_s: 1800, attempts: 0, gave_up: false, last_attempt_at: null, ...over });
const op = { operate: true, admin: false };
const admin = { operate: true, admin: true };

describe('incidentes del doctor', () => {
	it('los graves van primero y, dentro de cada gravedad, el más reciente', () => {
		const list = [inc('a', 'warn', '2026-12-25T10:05:00Z'), inc('b', 'bad', '2026-12-25T10:00:00Z'), inc('c', 'warn', '2026-12-25T10:09:00Z'), inc('d', 'bad', '2026-12-25T10:07:00Z')];
		expect(sortIncidents(list).map((i) => i.id)).toEqual(['d', 'b', 'c', 'a']);
		expect(list[0].id).toBe('a'); // no toca la lista original
	});
	it('resume cuántos hay y cuántos graves', () => {
		expect(summarize([])).toEqual({ bad: 0, warn: 0, total: 0 });
		expect(summarize([inc('a', 'warn', 'x'), inc('b', 'bad', 'x'), inc('c', 'bad', 'x')])).toEqual({ bad: 2, warn: 1, total: 3 });
	});
});

describe('arreglos propuestos: cuándo se pueden aplicar', () => {
	it('sin bloqueo si el rol, los datos y el servidor lo permiten', () => {
		expect(fixBlock(fix(), op)).toBeNull();
	});
	it('un viewer solo mira y un operator no aplica lo de administrador', () => {
		expect(fixBlock(fix(), { operate: false, admin: false })).toEqual({ kind: 'viewer' });
		expect(fixBlock(fix({ admin_only: true }), op)).toEqual({ kind: 'admin' });
		expect(fixBlock(fix({ admin_only: true }), admin)).toBeNull();
	});
	it('si faltan datos no se aplica, y si el servidor no está en la fase, dice por qué', () => {
		expect(fixBlock(fix({ command: '', needs: ['player'] }), op)).toEqual({ kind: 'needs', keys: ['player'] });
		expect(fixBlock(fix({ available: false, why_not: 'El servidor está encendido: apágalo primero.' }), admin)).toEqual({ kind: 'phase', why: 'El servidor está encendido: apágalo primero.' });
	});
});

describe('autoencendido', () => {
	it('apagado por defecto', () => {
		expect(autoRestartState(ar())).toBe('off');
		expect(autoRestartState(ar({ attempts: 2 }))).toBe('off');
	});
	it('encendido: vigila, reintenta o se rinde', () => {
		expect(autoRestartState(ar({ enabled: true }))).toBe('watching');
		expect(autoRestartState(ar({ enabled: true, attempts: 1 }))).toBe('retrying');
		expect(autoRestartState(ar({ enabled: true, attempts: 3, gave_up: true }))).toBe('gave_up');
	});
	it('la ventana se dice en minutos', () => {
		expect(windowMinutes(ar())).toBe(30);
		expect(windowMinutes(ar({ window_s: 90 }))).toBe(2);
		expect(windowMinutes(ar({ window_s: 10 }))).toBe(1);
	});
});
