import { describe, expect, it } from 'vitest';
import { fromApiInstance, fromApiMetrics, fromApiSecurity, fromApiTemplate, fromApiUpdates, fromApiUser, isInstalling } from '../src/lib/model';
import { coerceVariables, defaultsFor, validateVariable } from '../src/lib/variables';
import type { TemplateVariable } from '../src/lib/types';

// Instancia tal como la documenta docs/API.md.
const raw = {
	id: 'k3f9x2m7qa', name: 'Mundo de prueba',
	template: { id: 'testgame', name: 'Servidor de prueba', version: '1.0.0' },
	cover: 'testgame', category: 'demo', state: 'running',
	install: { status: 'ready', step: '', error: '' },
	ports: [{ key: 'game', label: 'Puerto del juego', protocol: 'udp', port: 27500 }],
	limits: { ram_mb: 256, cpu_percent: 0 }, restart: { enabled: false, max_attempts: 3, delay_s: 5 },
	autostart: false, tags: ['pruebas'], variables: { max_players: 8 }, secrets_set: ['rcon'], dir: 'C:\\x',
	started_at: '2026-12-23T20:00:00Z', exit_code: null, last_error: '',
	metrics: { cpu: 1.2, ram_mb: 34, ram_max_mb: 256, players: 2, players_max: 8 },
	players: ['Ana', 'Leo'], warnings: ['sin cgroups']
};

describe('fromApiInstance', () => {
	const i = fromApiInstance(raw);
	it('aplana plantilla, puertos y métricas', () => {
		expect(i).toMatchObject({ id: 'k3f9x2m7qa', template: 'testgame', template_name: 'Servidor de prueba', port: 27500, players: 2, players_max: 8, cpu: 1.2, ram_mb: 34, ram_max_mb: 256 });
		expect(i.player_names).toEqual(['Ana', 'Leo']);
		expect(i.secrets_set).toEqual(['rcon']);
	});
	it('la semilla de la portada mezcla clave e id (cada instancia es distinta)', () => {
		expect(i.art).toBe('testgame:k3f9x2m7qa');
		expect(fromApiInstance({ ...raw, id: 'otra' }).art).not.toBe(i.art);
	});
	it('apagada: sin métricas usa el límite configurado y 0 significa sin límite', () => {
		const off = fromApiInstance({ ...raw, state: 'stopped', metrics: null });
		expect(off).toMatchObject({ players: 0, cpu: 0, ram_mb: 0, ram_max_mb: 256 });
		expect(fromApiInstance({ ...raw, metrics: null, limits: { ram_mb: 0, cpu_percent: 0 } }).ram_max_mb).toBe(0);
	});
	it('tolera campos ausentes sin lanzar', () => {
		const m = fromApiInstance({ id: 'a', name: 'b', state: 'stopped', template: 'solo-id' });
		expect(m).toMatchObject({ template: 'solo-id', port: 0, tags: [], install: { status: 'ready' }, exit_code: null });
	});
	it('detecta instalación en curso', () => {
		expect(isInstalling(fromApiInstance({ ...raw, install: { status: 'pending', step: '', error: '' } }))).toBe(true);
		expect(isInstalling(i)).toBe(false);
	});
});

describe('otros mapeos', () => {
	it('usuario: rol desconocido cae a member (mínimo privilegio)', () => {
		expect(fromApiUser({ id: '1', username: 'a', role: 'dios' }).role).toBe('member');
		expect(fromApiUser({ id: '1', username: 'a', role: 'owner' }).role).toBe('owner');
	});
	it('usuario: conserva el aviso del equipo', () => {
		expect(fromApiUser({ id: '1', username: 'a', role: 'owner', warning: 'carpeta abierta' }).warning).toBe('carpeta abierta');
		expect(fromApiUser({ id: '1', username: 'a', role: 'owner' }).warning).toBe('');
		expect(fromApiUser({ id: '1', username: 'a' })).toMatchObject({ role: 'member', usage: { servers: 0, running: 0, ram_mb: 0 } });
	});
	it('plantilla: supported ausente cuenta como verdadero, false se respeta', () => {
		expect(fromApiTemplate({ id: 't' }).supported).toBe(true);
		expect(fromApiTemplate({ id: 't', supported: false }).supported).toBe(false);
	});
	it('métricas', () => {
		const m = fromApiMetrics({ range: '24h', step_s: 60, points: [{ ts: 1, cpu: 2, ram_mb: 3, players: 4 }, { ts: 2, cpu: 2, ram_mb: 3 }] }, '24h');
		expect(m.points).toEqual([{ ts: 1, cpu: 2, ram_mb: 3, players: 4 }, { ts: 2, cpu: 2, ram_mb: 3, players: undefined }]);
	});
});

const v = (o: Partial<TemplateVariable> & { type: TemplateVariable['type'] }): TemplateVariable => ({ key: 'k', label: 'K', description: '', required: false, ...o });

describe('variables de plantilla', () => {
	it('entero: obligatorio, tipo y límites', () => {
		const x = v({ type: 'int', required: true, min: 1, max: 100 });
		expect(validateVariable(x, '')).toEqual({ key: 'required' });
		expect(validateVariable(x, '1.5')).toEqual({ key: 'int' });
		expect(validateVariable(x, 0)).toEqual({ key: 'min', n: 1 });
		expect(validateVariable(x, 101)).toEqual({ key: 'max', n: 100 });
		expect(validateVariable(x, '50')).toBeNull();
	});
	it('texto y secreto: min/max son longitudes y hay patrón', () => {
		const s = v({ type: 'secret', min: 8, max: 12, pattern: '^[a-z]+$' });
		expect(validateVariable(s, '')).toBeNull(); // opcional y vacío
		expect(validateVariable(s, 'abc')).toEqual({ key: 'minLen', n: 8 });
		expect(validateVariable(s, 'abcdefghijklm')).toEqual({ key: 'maxLen', n: 12 });
		expect(validateVariable(s, 'ABCDEFGHIJ')).toEqual({ key: 'pattern' });
		expect(validateVariable(s, 'abcdefghij')).toBeNull();
	});
	it('enumerado solo admite sus opciones y un patrón roto no cuelga la interfaz', () => {
		expect(validateVariable(v({ type: 'enum', options: ['a', 'b'] }), 'c')).toEqual({ key: 'option' });
		expect(validateVariable(v({ type: 'string', pattern: '([' }), 'x')).toBeNull();
	});
	it('defaultsFor y coerceVariables', () => {
		const t = { variables: [v({ key: 'n', type: 'int', default: 8 }), v({ key: 'b', type: 'bool' }), v({ key: 's', type: 'secret' }), v({ key: 'e', type: 'enum', default: 'a', options: ['a'] })] };
		expect(defaultsFor(t)).toEqual({ n: 8, b: false, s: '', e: 'a' });
		// el entero llega como texto del input; el secreto vacío no se envía; el booleano siempre
		expect(coerceVariables(t, { n: '12', b: 1, s: '', e: 'a' })).toEqual({ n: 12, b: true, e: 'a' });
		expect(coerceVariables(t, { n: 8, b: false, s: 'clave-nueva', e: 'a' }).s).toBe('clave-nueva');
	});
});

describe('fromApiUpdates', () => {
	it('sin versión nueva no hay enlace ni orden', () => {
		expect(fromApiUpdates({ check: true, current: '0.1.0', latest: '', failed: false })).toEqual({ check: true, current: '0.1.0', latest: '', url: '', command: '', failed: false, others_running: 0, apply: false, installed: '', restarts: false, progress: null });
	});
	it('cuenta cómo va la que se instala sola, y no se inventa estados que no conoce', () => {
		expect(fromApiUpdates({ restarts: true, progress: { state: 'reverted', version: '0.2.0' } })).toMatchObject({ restarts: true, progress: { state: 'reverted', version: '0.2.0' } });
		expect(fromApiUpdates({ progress: { state: 'running' } }).progress).toEqual({ state: 'running', version: '' });
		expect(fromApiUpdates({ progress: { state: 'otra cosa' } }).progress).toBeNull();
	});
	it('solo enlaza a GitHub', () => {
		const url = 'https://github.com/skulls562/colmena/releases/tag/v0.2.0';
		expect(fromApiUpdates({ latest: '0.2.0', url }).url).toBe(url);
		expect(fromApiUpdates({ latest: '0.2.0', url: 'javascript:alert(1)' }).url).toBe('');
	});
});

describe('fromApiSecurity', () => {
	it('lee hasta dónde se confina a los juegos y si se exige', () => {
		const s = fromApiSecurity({ totp_required_roles: ['owner'], require_confinement: true, confinement: { level: 'missing', detail: 'núcleo viejo' } });
		expect(s).toEqual({ totp_required_roles: ['owner'], require_confinement: true, signup_open: false, confinement: { level: 'missing', detail: 'núcleo viejo' } });
	});
	it('ante un servidor anterior o un nivel desconocido no presume de protección', () => {
		expect(fromApiSecurity({ totp_required_roles: [] })).toEqual({ totp_required_roles: [], require_confinement: false, signup_open: false, confinement: { level: 'unsupported', detail: '' } });
		expect(fromApiSecurity({ confinement: { level: 'otro' } }).confinement.level).toBe('unsupported');
	});
});
