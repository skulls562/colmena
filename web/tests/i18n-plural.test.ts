import { afterEach, describe, expect, it } from 'vitest';
import es from '../src/lib/i18n/es';
import { setLocale, t, type MessageKey } from '../src/lib/i18n';

afterEach(() => setLocale('es'));

describe('plural', () => {
	it('con n = 1 usa la forma en singular', () => {
		expect(t('mc.ov.someWarn', { n: 1 })).toBe('1 cosa para revisar');
		expect(t('mc.ov.someWarn', { n: 3 })).toBe('3 cosas para revisar');
		expect(t('mc.ov.someBad', { n: 1 })).toBe('1 cosa que arreglar antes de arrancar');
		expect(t('lib.players', { n: 1 })).toBe('1 jugador conectado');
		expect(t('files.nSelected', { n: 1 })).toBe('1 elegido');
		expect(t('backups.summary', { n: 1, size: '2 MB' })).toBe('1 copia, 2 MB en total');
	});
	it('n = 0 y n > 1 usan el plural; sin n no cambia nada', () => {
		expect(t('mc.ov.someWarn', { n: 0 })).toBe('0 cosas para revisar');
		expect(t('mc.ct.found', { n: 12 })).toBe('12 resultados');
		expect(t('common.close')).toBe('Cerrar');
	});
	it('en inglés cae al español si falta la forma, sin dejar «1 cosas»', () => {
		setLocale('en');
		expect(t('mc.ov.someWarn', { n: 1 })).toBe('1 cosa para revisar');
	});
	it('ninguna frase con {n} contado en plural queda en plural cuando n es 1', () => {
		const countable = /^\{n\} (cosas|jugadores|resultados|elegidos|archivos|copias|entradas|actualizaciones|instalados|actualizados|intentos|cambios|mods|comprobaciones|detenidas)\b/;
		for (const [k, v] of Object.entries(es)) {
			if (k.endsWith('One') || !countable.test(v)) continue;
			expect(es[`${k}One` as MessageKey], `falta ${k}One`).toBeTruthy();
		}
	});
});
