import { afterEach, describe, expect, it } from 'vitest';
import { setLocale, t, tSavedError } from '../src/lib/i18n';
import en from '../src/lib/i18n/en.sync';
import es from '../src/lib/i18n/es.sync';
import { canDrop, percent, syncAsk, syncLine } from '../src/lib/sync';
import type { CloudServer, SyncStatus } from '../src/lib/types';

afterEach(() => setLocale('es'));
const st = (o: Partial<SyncStatus> = {}): SyncStatus => ({ on: true, where: 'none', done: 0, total: 0, saved_at: '2026-12-29T10:00:00Z', pending: false, checked_at: '2026-12-29T10:00:00Z', ...o });
const line = (o: Partial<SyncStatus>) => t(syncLine(st(o)).key);

describe('sincronización entre equipos', () => {
	it('dice lo que más importa, en una línea', () => {
		expect(line({ where: 'elsewhere' })).toBe('Ya está funcionando en otro equipo');
		expect(line({ where: 'elsewhere', finishing: true })).toBe('El otro equipo está subiendo lo último');
		expect(line({ where: 'elsewhere', offline_since: 'x' })).toBe('Ya está funcionando en otro equipo');
		expect(line({ where: 'stale' })).toBe('El otro equipo no da señales');
		expect(line({ where: 'here', offline_since: 'x' })).toBe('Sin conexión con la nube');
		expect(line({ where: 'here', problem: { message: 'x', code: 'cloud.full' } })).toBe('No queda espacio en tu Drive');
		expect(line({ where: 'here', phase: 'uploading' })).toBe('Subiendo a tu nube');
		expect(line({ saving_copy: true, phase: 'reading' })).toBe('Guardando aparte lo de este equipo');
		expect(line({})).toBe('Guardado en tu nube');
		expect(line({ saved_at: null })).toBe('Falta la primera subida');
		expect(line({ where: 'here', pending: true })).toBe('Con cambios por subir');
	});
	it('solo ofrece tomar el control si el otro no da señales', () => {
		expect(syncAsk(st({ where: 'elsewhere' }), false)).toBeNull();
		expect(syncAsk(st({ where: 'unknown' }), false)).toBeNull();
		expect(syncAsk(st({ where: 'none' }), false)).toBeNull();
		expect(syncAsk(st({ where: 'stale' }), false)).toBe('takeover');
		expect(syncAsk(st({ where: 'stale' }), true)).toBeNull();
		expect(syncAsk(st({ where: 'stale', phase: 'claiming' }), false)).toBeNull();
		expect(syncAsk(st({ where: 'stale', saving_copy: true }), false)).toBeNull();
		// Sin conexión no se puede tomar nada: solo encender a ciegas.
		expect(syncAsk(st({ where: 'stale', offline_since: 'x' }), false)).toBe('offline');
		expect(syncAsk(st({ where: 'here', offline_since: 'x' }), false)).toBeNull();
		expect(syncAsk(undefined, false)).toBeNull();
	});
	it('no deja borrar de la nube lo que alguien usa', () => {
		const s = (o: Partial<CloudServer>): CloudServer => ({ server: 's', name: 'n', where: 'none', saved_at: null, size: 1, ...o });
		expect(canDrop(s({}))).toBe(true);
		expect(canDrop(s({ instance: 'i1' }))).toBe(false);
		expect(canDrop(s({ where: 'elsewhere' }))).toBe(false);
	});
	it('porcentaje solo si se sabe el total', () => {
		expect(percent({ done: 1, total: 0 })).toBeNull();
		expect(percent({ done: 5, total: 10 })).toBe(50);
		expect(percent({ done: 50, total: 10 })).toBe(100);
	});
	it('tiene los mismos textos en los dos idiomas, con los mismos huecos', () => {
		expect(Object.keys(en).sort()).toEqual(Object.keys(es).sort());
		const holes = (s: string) => [...s.matchAll(/\{\w+\}/g)].map((m) => m[0]).sort();
		for (const k of Object.keys(es) as (keyof typeof es)[]) expect(holes(en[k]), k).toEqual(holes(es[k]));
	});
	it('el motivo de no encender sale traducido por su código', () => {
		const task = { error: 'ya está funcionando en otro equipo', error_code: 'sync.elsewhere' };
		expect(tSavedError(task)).toBe('ya está funcionando en otro equipo');
		setLocale('en');
		expect(tSavedError(task)).toBe('It is already running on another computer');
	});
});
