import { readdirSync, readFileSync } from 'node:fs';
import { afterEach, describe, expect, it } from 'vitest';
import { actionLabel, groupLabel } from '../src/lib/audit';
import { announceText } from '../src/lib/consoleLogic';
import { ApiError } from '../src/lib/errors';
import { sentence, setLocale, tApiError, tTemplate } from '../src/lib/i18n';
import es from '../src/lib/i18n/es';
import en from '../src/lib/i18n/en';
import { TEMPLATES_EN } from '../src/lib/i18n/en.catalog';
import { validName, validPath } from '../src/lib/paths';
import { noCloudYet } from '../src/lib/sync';

afterEach(() => setLocale('es'));
const root = new URL('../../', import.meta.url);
const read = (p: string) => readFileSync(new URL(p, root), 'utf8');

describe('auditoría legible', () => {
	const api = readdirSync(new URL('internal/api/', root))
		.filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
		.map((f) => read(`internal/api/${f}`))
		.join('\n');
	const machine = /var machineActions = \[\]string\{([^}]*)\}/.exec(api)![1].match(/[a-z_.]+(?=")/g)!;
	const recorded = [...api.matchAll(/(?:audited|record|recordAuth|confirmActor)\([^"\n]*"([a-z]+(?:\.[a-z_]+)*)"/g)].map((m) => m[1]).filter((a) => a.includes('.'));

	it('cada acción y grupo del servidor tiene nombre en los dos idiomas', () => {
		for (const a of new Set([...machine, ...recorded])) {
			for (const dict of [es, en] as Record<string, string>[]) {
				expect(dict[`act.${a}`], `act.${a}`).toBeTruthy();
				expect(dict[`actg.${a.split('.')[0]}`], `actg de ${a}`).toBeTruthy();
			}
		}
	});
	it('traduce códigos y deja tal cual los que no conoce', () => {
		expect(actionLabel('login')).toBe('Inicio de sesión');
		expect(groupLabel('setup')).toBe('Primera cuenta');
		expect(actionLabel('file.copy.end')).toBe('Archivo copiado (al terminar)');
		expect(actionLabel('algo.nuevo')).toBe('algo.nuevo');
		setLocale('en');
		expect(actionLabel('register')).toBe('Account created');
	});
});

describe('textos', () => {
	it('los errores del servidor empiezan con mayúscula', () => {
		expect(tApiError('usuario o contraseña incorrectos')).toBe('Usuario o contraseña incorrectos');
		expect(sentence('server.properties no se pudo leer')).toBe('server.properties no se pudo leer');
		expect(sentence('«x» no está')).toBe('«x» no está');
	});
	it('cada cuenta de líneas nuevas lleva su singular', () => {
		expect(announceText({ total: 2, warn: 1, error: 1 })).toBe('2 líneas nuevas, 1 aviso y 1 error.');
		expect(announceText({ total: 1, warn: 0, error: 0 })).toBe('1 línea nueva, 0 avisos y 0 errores.');
		expect(announceText({ total: 0, warn: 0, error: 0 })).toBe('');
	});
	it('las plantillas que vienen con Colmena tienen descripción en inglés', () => {
		for (const f of readdirSync(new URL('templates/', root)).filter((f) => f.endsWith('.yaml'))) {
			const id = /^id: (.+)$/m.exec(read(`templates/${f}`))![1].trim();
			expect(TEMPLATES_EN[id], id).toBeTruthy();
		}
		setLocale('en');
		expect(tTemplate('minecraft-java', 'Servidor')).toBe(TEMPLATES_EN['minecraft-java']);
		expect(tTemplate('propia', 'Mía')).toBe('Mía');
	});
	it('una barra en el nombre y una ruta absoluta se explican distinto', () => {
		expect(validName('../fuera')).toBe('slash');
		expect(validPath('/fuera')).toBe('absolute');
		expect(es['files.err.slash']).not.toContain('ruta completa');
	});
	it('sin Drive o sin clave no hay error que reintentar', () => {
		expect(noCloudYet(new ApiError(409, 'x', 'cloud.no_key'))).toBe(true);
		expect(noCloudYet(new ApiError(409, 'x', 'cloud.no_drive'))).toBe(true);
		expect(noCloudYet(new ApiError(503, 'x', 'cloud.unreachable'))).toBe(false);
	});
});
