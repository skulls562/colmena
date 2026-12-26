import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';

const res = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
function harness(r: Response = res(200, {})) {
	const f = vi.fn(async () => r.clone());
	const api = createHttpBackend(f as unknown as typeof fetch, '', null);
	const calls = () => f.mock.calls.map((c) => c as unknown as [string, RequestInit]);
	return { api, calls };
}

describe('cliente de Minecraft', () => {
	it('software y versiones (contrato firme de M1)', async () => {
		const h = harness(res(200, { versions: [{ id: '1.21.4', stable: true, java_major: 21, released_at: 'x' }], cached_at: 'c', offline: true }));
		const r = await h.api.mcVersions('paper');
		expect(h.calls()[0][0]).toBe('/api/minecraft/versions?software=paper');
		expect(r.offline).toBe(true);
		expect(r.versions[0].id).toBe('1.21.4');
		await h.api.mcSoftware();
		expect(h.calls()[1][0]).toBe('/api/minecraft/software');
	});
	it('el resumen, la comprobación previa y los ajustes van por la instancia', async () => {
		const h = harness(res(200, { preflight: [{ id: 'java', state: 'ok', title: 't', detail: 'd' }] }));
		await h.api.mcOverview('i 1');
		expect(h.calls()[0][0]).toBe('/api/instances/i%201/minecraft/overview');
		const items = await h.api.mcPreflight('i1');
		expect(h.calls()[1]).toMatchObject([ '/api/instances/i1/minecraft/preflight', { method: 'POST' }]);
		expect(items).toHaveLength(1);
		await h.api.mcPutProperties('i1', { motd: 'x' });
		expect(h.calls()[2][1].method).toBe('PUT');
		expect(JSON.parse(h.calls()[2][1].body as string)).toEqual({ properties: { motd: 'x' } });
	});
	it('lee los ajustes tanto sueltos como dentro de «properties» y los pasa a texto', async () => {
		expect(await harness(res(200, { properties: { 'max-players': 20, pvp: true } })).api.mcGetProperties('i1')).toMatchObject({ properties: { 'max-players': '20', pvp: 'true' } });
		expect((await harness(res(200, { motd: 'a' })).api.mcGetProperties('i1')).properties).toEqual({ motd: 'a' });
	});
	it('con servidor real trae la lista de ajustes de esa versión', async () => {
		const settings = [{ key: 'motd', label: 'Mensaje', description: '', group: 'simple', type: 'string', default: '' }];
		const r = await harness(res(200, { properties: { motd: 'a' }, settings, restart_required: [] })).api.mcGetProperties('i1');
		expect(r.settings).toEqual(settings);
		expect(r.properties).toEqual({ motd: 'a' });
	});
	it('listas: acepta el arreglo suelto o dentro de un objeto, y nulo como vacío', async () => {
		expect((await harness(res(200, [{ id: 'a' }])).api.mcContentList('i1')).items).toHaveLength(1);
		expect((await harness(res(200, { items: [{ id: 'a' }, { id: 'b' }], undo: null })).api.mcContentList('i1')).items).toHaveLength(2);
		expect(await harness(res(200, null)).api.mcContentList('i1')).toEqual({ items: [], undo: null, offline: undefined });
		const undo = { id: 'u1', action: 'install', names: ['A'], user: 'admin', at: '2026-12-24T20:00:00Z' };
		expect((await harness(res(200, { items: [], undo })).api.mcContentList('i1')).undo).toEqual(undo);
	});
	it('la búsqueda manda solo los filtros pedidos y escapa el texto', async () => {
		const h = harness(res(200, { hits: [], total: 0 }));
		await h.api.mcContentSearch({ source: 'modrinth', q: 'a b&c', kind: 'plugin', mc_version: '1.21.4', loader: 'paper' });
		const u = new URL(h.calls()[0][0], 'http://x');
		expect(u.pathname).toBe('/api/minecraft/content/search');
		expect(Object.fromEntries(u.searchParams)).toEqual({ source: 'modrinth', q: 'a b&c', kind: 'plugin', page: '1', mc_version: '1.21.4', loader: 'paper' });
		await h.api.mcContentSearch({ source: 'modrinth', q: '', kind: 'mod' });
		expect(new URL(h.calls()[1][0], 'http://x').searchParams.has('loader')).toBe(false);
	});
	it('instalar, actualizar y quitar', async () => {
		const h = harness(res(200, { installed: [{ id: 'a' }] }));
		const r = await h.api.mcContentInstall('i1', { source: 'modrinth', content_id: 'essentialsx' });
		expect(r.installed).toHaveLength(1);
		expect(h.calls()[0]).toMatchObject(['/api/instances/i1/content', { method: 'POST' }]);
		await h.api.mcContentUpdate('i1', []);
		expect(h.calls()[1][0]).toBe('/api/instances/i1/content/update-all');
		expect(JSON.parse(h.calls()[1][1].body as string)).toEqual({});
		await h.api.mcContentUpdate('i1', ['a']);
		expect(JSON.parse(h.calls()[2][1].body as string)).toEqual({ ids: ['a'] });
		await h.api.mcContentRemove('i1', 'a/b', 'modrinth').catch(() => {});
		expect(h.calls()[3]).toMatchObject(['/api/instances/i1/content/a%2Fb?source=modrinth', { method: 'DELETE' }]);
		await h.api.mcContentRemove('i1', 'x', 'local', true).catch(() => {});
		expect(h.calls()[4][0]).toBe('/api/instances/i1/content/x?source=local&force=true');
	});
	it('la revisión, deshacer y los modpacks van por sus rutas', async () => {
		const h = harness(res(200, { findings: [{ id: 'f' }], items: [], undo: null, token: 't1', instance: { id: 'n' } }));
		expect(await h.api.mcContentAudit('i1')).toHaveLength(1);
		expect(h.calls()[0][0]).toBe('/api/instances/i1/content/audit');
		await h.api.mcContentRollback('i1');
		expect(h.calls()[1]).toMatchObject(['/api/instances/i1/content/rollback', { method: 'POST' }]);
		await h.api.mcModpackPreview({ source: 'modrinth', id: 'p' });
		expect(h.calls()[2]).toMatchObject(['/api/minecraft/modpacks/preview', { method: 'POST' }]);
		await h.api.mcModpackInstall({ token: 't1', name: 'x', variables: { eula_accepted: true } });
		expect(h.calls()[3][0]).toBe('/api/minecraft/modpacks/install');
	});
	it('una acción manda el comando exacto que se mostró', async () => {
		const h = harness(res(200, { command: 'op Tomas', output: '' }));
		await h.api.mcRunAction('i1', { action: 'op', params: { player: 'Tomas' }, command: 'op Tomas' });
		expect(h.calls()[0][0]).toBe('/api/instances/i1/minecraft/actions/run');
		expect(JSON.parse(h.calls()[0][1].body as string)).toEqual({ action: 'op', params: { player: 'Tomas' }, command: 'op Tomas' });
	});
	it('jugadores, catálogo, vista previa, preferencias, alertas, descartar y autoencendido van por sus rutas', async () => {
		const h = harness(res(200, { actions: [{ id: 'op' }], prefs: { order: ['op'], pinned: [], hidden: [] }, incidents: [{ id: 'i1' }], autorestart: { enabled: true, max: 3 }, command: 'op Ana', output: ['a'] }));
		await h.api.mcPlayers('i1');
		expect(h.calls()[0][0]).toBe('/api/instances/i1/minecraft/players');
		const cat = await h.api.mcActions('i1');
		expect(h.calls()[1][0]).toBe('/api/instances/i1/minecraft/actions');
		expect(cat.actions).toHaveLength(1);
		expect(cat.prefs).toEqual({ order: ['op'], pinned: [], hidden: [] });
		await h.api.mcActionPreview('i1', { action: 'op', params: { player: 'Ana' } });
		expect(h.calls()[2]).toMatchObject(['/api/instances/i1/minecraft/actions/preview', { method: 'POST' }]);
		expect(JSON.parse(h.calls()[2][1].body as string)).toEqual({ action: 'op', params: { player: 'Ana' } });
		await h.api.mcActionPrefs('i1', { order: ['op'], pinned: ['op'], hidden: [] });
		expect(h.calls()[3]).toMatchObject(['/api/instances/i1/minecraft/actions/preferences', { method: 'PUT' }]);
		const inc = await h.api.mcIncidents('i1');
		expect(inc.incidents).toHaveLength(1);
		expect(inc.autorestart).toMatchObject({ enabled: true, max: 3, window_s: 1800, gave_up: false });
		await h.api.mcIncidentDismiss('i1', 'ab/12');
		expect(h.calls()[5]).toMatchObject(['/api/instances/i1/minecraft/incidents/ab%2F12/dismiss', { method: 'POST' }]);
		await h.api.mcAutoRestart('i1', true);
		expect(h.calls()[6]).toMatchObject(['/api/instances/i1/minecraft/autorestart', { method: 'PUT' }]);
		expect(JSON.parse(h.calls()[6][1].body as string)).toEqual({ enabled: true });
	});
	it('el catálogo y las alertas sin datos llegan vacíos y con el autoencendido apagado', async () => {
		expect(await harness(res(200, {})).api.mcActions('i1')).toEqual({ actions: [], prefs: { order: [], pinned: [], hidden: [] } });
		expect(await harness(res(200, {})).api.mcIncidents('i1')).toEqual({ incidents: [], autorestart: { enabled: false, max: 3, window_s: 1800, attempts: 0, gave_up: false, last_attempt_at: null } });
		expect((await harness(res(200, { command: 'save-all' })).api.mcRunAction('i1', { action: 'save', params: {}, command: 'save-all' })).output).toEqual([]);
	});
	it('lo que aún no existe en el servidor llega como error 404 con estado, para mostrar «Llega pronto»', async () => {
		const h = harness(res(404, { error: { code: 'not_found', message: 'ruta desconocida' } }));
		await expect(h.api.mcAssistant('i1')).rejects.toMatchObject({ status: 404 });
		await expect(h.api.mcAccess('i1')).rejects.toMatchObject({ status: 404 });
	});
	it('asistente: aplicar manda el comando de la propuesta; descartar no manda cuerpo', async () => {
		const h = harness(res(200, { message: 'Hecho', output: [] }));
		await h.api.mcAssistantApply('i1', 'p1', 'whitelist add Ana');
		expect(JSON.parse(h.calls()[0][1].body as string)).toEqual({ command: 'whitelist add Ana' });
		await h.api.mcAssistantDismiss('i1', 'p1');
		expect(h.calls()[1][0]).toBe('/api/instances/i1/minecraft/assistant/proposals/p1/dismiss');
	});
});

describe('maqueta de Minecraft', () => {
	it('las rutas del cliente existen en la maqueta y devuelven las formas esperadas', async () => {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		const { mockFetch } = await import('../src/lib/mock');
		const api = createHttpBackend(mockFetch as unknown as typeof fetch);
		const soft = await api.mcSoftware();
		expect(soft.map((s) => s.kind)).toEqual(expect.arrayContaining(['vanilla', 'plugins', 'mods']));
		const v = await api.mcVersions('paper');
		expect(v.versions.some((x) => !x.stable)).toBe(true);
		const ov = await api.mcOverview('k3f9x2m7qa');
		expect(ov.software).toMatchObject({ id: 'paper', mc_version: '1.21.4' });
		expect(ov.preflight.every((p) => ['ok', 'warn', 'bad'].includes(p.state))).toBe(true);
		const { properties: props } = await api.mcGetProperties('k3f9x2m7qa');
		expect(props['max-players']).toBe('20');
		const saved = await api.mcPutProperties('k3f9x2m7qa', { ...props, 'online-mode': 'false', motd: 'Hola' });
		expect(saved.restart_required).toEqual(['online-mode']);
		// el servidor rechaza un comando distinto del que la interfaz mostró
		await expect(api.mcRunAction('k3f9x2m7qa', { action: 'op', params: { player: 'Tomas' }, command: 'op Otro' })).rejects.toMatchObject({ status: 409 });
		const ok = await api.mcRunAction('k3f9x2m7qa', { action: 'op', params: { player: 'Tomas' }, command: 'op Tomas' });
		expect(ok.command).toBe('op Tomas');
		expect((await api.mcPlayers('k3f9x2m7qa')).ops).toContain('Tomas');
		// instalar trae las dependencias obligatorias
		const inst = await api.mcContentInstall('k3f9x2m7qa', { source: 'modrinth', content_id: 'worldguard' }).catch((e) => e);
		expect(inst).toMatchObject({ status: 409 });
		// una acción no se aplica si la propuesta se cambió
		const msgs = await api.mcAssistantAsk('k3f9x2m7qa', 'un amigo no puede entrar');
		const prop = msgs[1].proposals![0];
		await expect(api.mcAssistantApply('k3f9x2m7qa', prop.id, 'stop')).rejects.toMatchObject({ status: 409 });
		expect((await api.mcAssistantApply('k3f9x2m7qa', prop.id, prop.command)).message).toContain(prop.command);
	});

	it('la maqueta sirve jugadores, catálogo, vista previa, ejecución, alertas y autoencendido con las formas reales', async () => {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		const { mockFetch } = await import('../src/lib/mock');
		const api = createHttpBackend(mockFetch as unknown as typeof fetch);
		const id = 'k3f9x2m7qa';

		const pl = await api.mcPlayers(id);
		expect(pl.online.length).toBeGreaterThan(0);
		expect(pl.online.every((o) => !('ping_ms' in o))).toBe(true);
		expect(pl).toMatchObject({ count: { source: 'ping' }, whitelist_enabled: false, offline_mode: false, problems: [] });
		expect(pl.history.length).toBeGreaterThan(0);
		expect(pl.banned[0].reason).toBe('Destrozos');

		const cat = await api.mcActions(id);
		expect(cat.actions.map((a) => a.id)).toEqual(cat.prefs.order);
		expect(cat.actions.find((a) => a.id === 'op')).toMatchObject({ available: true, danger: true, group: 'players' });
		expect(cat.actions.find((a) => a.id === 'start')).toMatchObject({ available: false });
		expect(cat.actions.find((a) => a.id === 'ban')!.params.find((p) => p.key === 'reason')!.options).toEqual(['Trampas', 'Destrozos', 'Mal comportamiento', 'Spam']);
		expect((await api.mcActions('h6v4c9b3ux')).actions.find((a) => a.id === 'op')).toMatchObject({ available: false, why_not: expect.stringContaining('cayó') });

		// vista previa: no hace nada y valida como el servidor
		const pv = await api.mcActionPreview(id, { action: 'ban', params: { player: 'Nerea', reason: 'Spam' } });
		expect(pv).toMatchObject({ command: 'ban Nerea Spam', danger: true, available: true, admin_only: false });
		expect((await api.mcPlayers(id)).banned.map((b) => b.name)).not.toContain('Nerea');
		await expect(api.mcActionPreview(id, { action: 'ban', params: { player: 'Nerea', reason: 'Destruyó la casa' } })).rejects.toMatchObject({ status: 400 });
		await expect(api.mcActionPreview(id, { action: 'op', params: { player: 'a b' } })).rejects.toMatchObject({ status: 400 });
		expect((await api.mcActionPreview(id, { action: 'whitelist_toggle', params: { state: 'on' } })).danger).toBe(false);

		// ejecutar: lo peligroso exige el mismo comando; lo demás, si viene, debe coincidir
		await expect(api.mcRunAction(id, { action: 'ban', params: { player: 'Nerea', reason: 'Spam' }, command: '' })).rejects.toMatchObject({ status: 409 });
		await expect(api.mcRunAction(id, { action: 'save', params: {}, command: 'stop' })).rejects.toMatchObject({ status: 409 });
		const done = await api.mcRunAction(id, { action: 'ban', params: { player: 'Nerea', reason: 'Spam' }, command: pv.command });
		expect(done.output).toEqual(['Banned Nerea']);
		const after = await api.mcPlayers(id);
		expect(after.banned.find((b) => b.name === 'Nerea')).toMatchObject({ reason: 'Spam' });
		expect(after.online.map((o) => o.name)).not.toContain('Nerea');
		await expect(api.mcRunAction('h6v4c9b3ux', { action: 'op', params: { player: 'Ana' }, command: 'op Ana' })).rejects.toMatchObject({ status: 409 });

		// preferencias
		const saved = await api.mcActionPrefs(id, { order: ['say'], pinned: ['say'], hidden: ['give'] });
		expect(saved.order[0]).toBe('say');
		expect(saved.order).toHaveLength(cat.actions.length);
		await expect(api.mcActionPrefs(id, { order: ['nada'], pinned: [], hidden: [] })).rejects.toMatchObject({ status: 400 });
		expect((await api.mcActions(id)).prefs).toMatchObject({ pinned: ['say'], hidden: ['give'] });

		// alertas con arreglos propuestos que nunca se aplican solos
		const run = await api.mcIncidents(id);
		const lag = run.incidents.find((i) => i.rule === 'lag')!;
		expect(lag.fixes[0]).toMatchObject({ action: 'view_distance', command: 'view-distance=8', available: true });
		const crashed = await api.mcIncidents('h6v4c9b3ux');
		expect(crashed.incidents.some((i) => i.severity === 'bad')).toBe(true);
		const oom = crashed.incidents.find((i) => i.rule === 'oom')!;
		expect(oom.fixes[0]).toMatchObject({ action: 'set_ram', available: true, admin_only: true });
		expect((await api.mcPlayers('h6v4c9b3ux')).online).toEqual([]);
		expect(run.autorestart.enabled).toBe(false);
		await api.mcIncidentDismiss(id, lag.id);
		expect((await api.mcIncidents(id)).incidents.some((i) => i.id === lag.id)).toBe(false);
		await expect(api.mcIncidentDismiss(id, lag.id)).rejects.toMatchObject({ status: 404 });
		expect((await api.mcAutoRestart(id, true)).enabled).toBe(true);
		expect((await api.mcIncidents(id)).autorestart.enabled).toBe(true);
		await api.mcAutoRestart(id, false);
	}, 20_000);
});
