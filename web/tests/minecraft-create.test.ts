import { describe, expect, it } from 'vitest';
import { accessProperties, buildCreateBody, buildModpackBody, emptyDraft, filterVersions, firstInvalidStep, hasErrors, latestStable, recommendedAccess, recommendedRam, softwareForKind, suggestPort, validateAll, validateStep, type CreateDraft } from '../src/lib/minecraft/create';
import type { McSoftware, McVersion } from '../src/lib/minecraft/types';

const V = (id: string, stable = true): McVersion => ({ id, stable, java_major: 21, released_at: '2026-01-01' });
const versions = [V('1.21.5-rc1', false), V('1.21.4'), V('1.21.3'), V('1.20.6')];
const ctx = { usedPorts: new Set<number>([25565]), versions };
const ok = (): CreateDraft => ({ ...emptyDraft(), kind: 'plugins', software: 'paper', version: '1.21.4', name: 'Mi mundo', port: 25566, eula: true });

describe('versiones', () => {
	it('la lista trae también las inestables (para enseñarlas apagadas) y se busca por texto', () => {
		expect(filterVersions(versions, '')).toHaveLength(4);
		expect(filterVersions(versions, '1.20').map((v) => v.id)).toEqual(['1.20.6']);
		expect(filterVersions(versions, '  RC ').map((v) => v.id)).toEqual(['1.21.5-rc1']);
	});
	it('una versión sin estable no se puede elegir', () => {
		const d = { ...ok(), version: '1.21.5-rc1' };
		expect(validateStep('software', d, ctx).version).toBe('version.unstable');
		expect(validateStep('software', ok(), ctx)).toEqual({});
	});
	it('la última estable salta las inestables', () => {
		expect(latestStable(versions)?.id).toBe('1.21.4');
		expect(latestStable([V('x', false)])).toBeUndefined();
	});
	it('software por tipo; el modpack no lista software', () => {
		const list: McSoftware[] = [
			{ id: 'vanilla', kind: 'vanilla', name: 'Vanilla', description: '', experimental: false },
			{ id: 'paper', kind: 'plugins', name: 'Paper', description: '', experimental: false },
			{ id: 'fabric', kind: 'mods', name: 'Fabric', description: '', experimental: false }
		];
		expect(softwareForKind(list, 'plugins').map((s) => s.id)).toEqual(['paper']);
		expect(softwareForKind(list, 'modpack')).toEqual([]);
		expect(softwareForKind(list, null)).toEqual([]);
	});
});

describe('validación del asistente de creación', () => {
	it('cada paso pide lo suyo', () => {
		const d = emptyDraft();
		expect(validateStep('kind', d, ctx).kind).toBe('kind.required');
		expect(validateStep('software', { ...d, kind: 'plugins' }, ctx)).toEqual({ software: 'software.required', version: 'version.required' });
		expect(validateStep('software', { ...d, kind: 'modpack' }, ctx).modpack).toBe('modpack.required');
		expect(validateStep('eula', d, ctx).eula).toBe('eula.required');
	});
	it('versión desconocida si no está en la lista', () => {
		expect(validateStep('software', { ...ok(), version: '9.9' }, ctx).version).toBe('version.unknown');
		expect(validateStep('software', { ...ok(), version: '9.9' }, { ...ctx, versions: [] }).version).toBeUndefined();
	});
	it('recursos: nombre, RAM, puerto libre, jugadores y MOTD', () => {
		const d = ok();
		expect(hasErrors(validateStep('resources', d, ctx))).toBe(false);
		expect(validateStep('resources', { ...d, name: '  ' }, ctx).name).toBe('name.empty');
		expect(validateStep('resources', { ...d, name: 'x'.repeat(61) }, ctx).name).toBe('name.long');
		expect(validateStep('resources', { ...d, ram_mb: 256 }, ctx).ram_mb).toBe('ram.range');
		expect(validateStep('resources', { ...d, port: 80 }, ctx).port).toBe('port.range');
		expect(validateStep('resources', { ...d, port: 25565 }, ctx).port).toBe('port.taken');
		expect(validateStep('resources', { ...d, max_players: 0 }, ctx).max_players).toBe('players.range');
		expect(validateStep('resources', { ...d, motd: 'x'.repeat(60) }, ctx).motd).toBe('motd.long');
	});
	it('el EULA es obligatorio: sin él no se puede crear', () => {
		const d = { ...ok(), eula: false };
		expect(validateAll(d, ctx).eula).toBe('eula.required');
		expect(firstInvalidStep(d, ctx)).toBe('eula');
		expect(firstInvalidStep(ok(), ctx)).toBeNull();
	});
	it('la revisión final detecta un puerto que otro ocupó mientras tanto', () => {
		expect(firstInvalidStep(ok(), { ...ctx, usedPorts: new Set([25566]) })).toBe('resources');
	});
});

describe('cuerpo de la creación', () => {
	it('usa la plantilla y las variables firmes', () => {
		const b = buildCreateBody(ok());
		expect(b.template).toBe('minecraft-java');
		expect(b.name).toBe('Mi mundo');
		expect(b.variables).toMatchObject({ software: 'paper', mc_version: '1.21.4', eula_accepted: true, max_players: 20, difficulty: 'normal', gamemode: 'survival', online_mode: true, ram_mb: 4096, jvm_profile: 'recommended' });
		expect(b.ports).toEqual({ game: 25566 });
	});
	it('limits.ram_mb va a 0: la memoria del juego es variables.ram_mb (con un límite igual el juego recibiría un 80 %)', () => {
		const b = buildCreateBody({ ...ok(), ram_mb: 6144 });
		expect(b.limits).toEqual({ ram_mb: 0 });
		expect(b.variables?.ram_mb).toBe(6144);
	});
	it('no manda variables que la plantilla no declara (la red y quién entra se guardan aparte)', () => {
		expect(Object.keys(buildCreateBody(ok()).variables ?? {}).sort()).toEqual(['difficulty', 'eula_accepted', 'gamemode', 'jvm_profile', 'max_players', 'mc_version', 'motd', 'online_mode', 'ram_mb', 'software', 'whitelist']);
	});
	it('eula_accepted nunca es true sin marcar', () => {
		expect(buildCreateBody({ ...ok(), eula: false }).variables?.eula_accepted).toBe(false);
	});
	it('modpack manda el paquete y no la versión', () => {
		const b = buildCreateBody({ ...ok(), kind: 'modpack', software: '', version: '', modpack: 'aventura-cuevas' });
		expect(b.variables).toMatchObject({ software: 'modpack', modpack: 'aventura-cuevas', mc_version: '' });
	});
	it('RAM recomendada crece con el tipo y los jugadores; el puerto sugerido salta los usados', () => {
		expect(recommendedRam('vanilla', 10)).toBe(2048);
		expect(recommendedRam('modpack', 10)).toBeGreaterThan(recommendedRam('mods', 10));
		expect(recommendedRam('plugins', 40)).toBe(3072 + 3 * 512);
		expect(suggestPort(new Set([25565, 25566]))).toBe(25567);
	});
});

describe('quién puede entrar', () => {
	it('solo en tu red: cualquiera con la dirección; abierto a internet: lista blanca', () => {
		expect(recommendedAccess('lan')).toBe('open');
		expect(recommendedAccess('home')).toBe('whitelist');
		expect(recommendedAccess('tunnel')).toBe('whitelist');
		expect(emptyDraft()).toMatchObject({ network: 'lan', access: 'open', online_mode: true });
	});
	it('se traduce al ajuste white-list, no a una variable de la plantilla', () => {
		expect(accessProperties({ access: 'open' })).toEqual({ 'white-list': 'false' });
		expect(accessProperties({ access: 'whitelist' })).toEqual({ 'white-list': 'true' });
		expect(Object.keys(buildCreateBody(ok()).variables ?? {})).not.toContain('white_list');
	});
});

describe('instalar un modpack', () => {
	it('manda el token, no el software ni la versión (los pone el paquete), la memoria en variables y ningún guion', () => {
		const d = { ...ok(), kind: 'modpack' as const, modpack: 'aventura-cuevas', software: '', version: '', ram_mb: 6144 };
		const b = buildModpackBody(d, 'tok1');
		expect(b.token).toBe('tok1');
		expect(b.variables).toMatchObject({ eula_accepted: true, ram_mb: 6144, online_mode: true });
		expect(Object.keys(b.variables)).not.toContain('software');
		expect(Object.keys(b.variables)).not.toContain('mc_version');
		expect(Object.keys(b.variables)).not.toContain('modpack');
		expect(b.limits).toEqual({ ram_mb: 0 });
		expect(b.keep_scripts).toEqual([]);
		expect(b.ports).toEqual({ game: 25566 });
	});
});
