import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import {
	applyAccessEvent,
	badgeText,
	cleanAddr,
	cleanName,
	durationText,
	hasOfflineWarning,
	modeChanges,
	needsConfirm,
	normalizeAccess,
	normalizeTunnel,
	pairCodeLooksValid,
	shareText,
	sortRequests,
	suggestTunnelName,
	tunnelNameError
} from '../src/lib/minecraft/access';
import type { AccessRequest } from '../src/lib/minecraft/types';
import { parseServerMessage } from '../src/lib/protocol';

const res = (status: number, body?: unknown) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
function harness(r: Response = res(200, {})) {
	const f = vi.fn(async () => r.clone());
	const api = createHttpBackend(f as unknown as typeof fetch, '', null);
	const calls = () => f.mock.calls.map((c) => c as unknown as [string, RequestInit]);
	return { api, calls };
}
const rq = (o: Partial<AccessRequest>): AccessRequest => ({ id: 'a', name: 'Ana', ip: '1.2.3.4', via: 'direct', at: '2026-12-24T15:00:00Z', last_at: '2026-12-24T15:00:00Z', attempts: 1, name_known: false, invited: false, invite: '', ...o });

describe('nombres y direcciones de desconocidos', () => {
	it('quita marcas de dirección, ceros de ancho y saltos de línea', () => {
		expect(cleanName('ñandú\u202egpj.exe')).toBe('ñandúgpj.exe');
		expect(cleanName('A\u200bB\nC\t D')).toBe('AB C D');
		expect(cleanName('\u200b\u200b')).toBe('(sin nombre)');
		expect(cleanName(null)).toBe('(sin nombre)');
	});
	it('acota los nombres largos sin partir un carácter', () => {
		const n = cleanName('😀'.repeat(60));
		expect([...n]).toHaveLength(32);
		expect(n.endsWith('…')).toBe(true);
		expect(cleanName('A'.repeat(64)).length).toBe(32);
	});
	it('el HTML queda como texto: lo escapa la interfaz, aquí no se toca', () => {
		expect(cleanName('<img src=x onerror=alert(1)>')).toBe('<img src=x onerror=alert(1)>');
	});
	it('acota una dirección IPv6 enorme', () => {
		const ip = '2001:db8:1234:5678:9abc:def0:1234:5678:9abc:def0:1234:5678';
		expect([...cleanAddr(ip)]).toHaveLength(45);
		expect(cleanAddr('203.0.113.x')).toBe('203.0.113.x');
	});
});

describe('solicitudes', () => {
	it('un nombre ya aprobado desde otra dirección pide confirmación', () => {
		expect(needsConfirm(rq({ name_known: true }))).toBe(true);
		expect(needsConfirm(rq({}))).toBe(false);
	});
	it('la última que llegó va primero', () => {
		const list = sortRequests([rq({ id: 'viejo', last_at: '2026-12-24T10:00:00Z' }), rq({ id: 'nuevo', last_at: '2026-12-24T16:00:00Z' })]);
		expect(list.map((r) => r.id)).toEqual(['nuevo', 'viejo']);
	});
	it('el contador no desborda y el aviso en vivo manda su número', () => {
		expect(badgeText(3)).toBe('3');
		expect(badgeText(30)).toBe('9+');
		expect(applyAccessEvent({ a: 1 }, 'a', { pending: 5 })).toEqual({ a: 5 });
		expect(applyAccessEvent({ a: 1 }, 'a', { pending: 0 })).toEqual({ a: 2 });
		expect(applyAccessEvent({}, 'b', { pending: Number.NaN })).toEqual({ b: 1 });
	});
});

describe('modos', () => {
	it('pasar a la portería deja el juego solo en este equipo y apaga la lista blanca', () => {
		expect(modeChanges('whitelist', 'gate')).toEqual({ changes: true, localOnly: true, offWhitelist: true, leavesGate: false });
		expect(modeChanges('open', 'gate')).toMatchObject({ localOnly: true, offWhitelist: false });
		expect(modeChanges('gate', 'open')).toMatchObject({ leavesGate: true, localOnly: false });
		expect(modeChanges('open', 'open').changes).toBe(false);
	});
	it('no repite el aviso del modo en línea si el servidor ya lo da', () => {
		expect(hasOfflineWarning(['El modo en línea del servidor está apagado'])).toBe(true);
		expect(hasOfflineWarning(['Para el juego, quien pasa por Colmena viene de 127.0.0.1'])).toBe(false);
	});
	it('normaliza un acceso incompleto sin inventar permisos', () => {
		const a = normalizeAccess({ mode: 'raro', pending: -3, warnings: ['x', 7, ''], tunnel: { phase: 'zzz', address: '' } });
		expect(a).toMatchObject({ mode: 'open', pending: 0, warnings: ['x'], offline_mode: false, restart_required: false });
		expect(a.tunnel).toMatchObject({ phase: 'off', address: null, enabled: false });
	});
});

describe('túnel propio', () => {
	it('valida el subdominio como el servidor', () => {
		expect(tunnelNameError('amigos')).toBeNull();
		expect(tunnelNameError('ab')).toBe('short');
		expect(tunnelNameError('a'.repeat(33))).toBe('long');
		expect(tunnelNameError('Amigos')).toBe('chars');
		expect(tunnelNameError('mi_server')).toBe('chars');
	});
	it('propone un subdominio a partir del nombre del servidor', () => {
		expect(suggestTunnelName('Supervivencia familiar')).toBe('supervivencia-familiar');
		expect(suggestTunnelName('Año Nuevo!!')).toBe('ano-nuevo');
		expect(suggestTunnelName('ñ')).toBe('');
	});
	it('reconoce un código de emparejamiento', () => {
		expect(pairCodeLooksValid(' colmena-AbCdEf123456 ')).toBe(true);
		expect(pairCodeLooksValid('hola')).toBe(false);
		expect(pairCodeLooksValid('colmena-corto')).toBe(false);
	});
	it('sin relay no hay latencia ni dominio', () => {
		expect(normalizeTunnel(undefined)).toMatchObject({ phase: 'off', latency_ms: null, since: null, domain: '' });
		expect(normalizeTunnel({ phase: 'connected', latency_ms: 38, bytes_in: 5 })).toMatchObject({ phase: 'connected', latency_ms: 38, bytes_in: 5 });
	});
});

describe('textos', () => {
	it('duración de una entrada', () => {
		expect(durationText('2026-12-24T15:00:00Z', '2026-12-24T15:00:20Z')).toBe('< 1 min');
		expect(durationText('2026-12-24T15:00:00Z', '2026-12-24T15:42:00Z')).toBe('42 min');
		expect(durationText('2026-12-24T15:00:00Z', '2026-12-24T17:05:00Z')).toBe('2 h 5 min');
		expect(durationText('2026-12-24T15:00:00Z', '2026-12-26T19:00:00Z')).toBe('2 d 4 h');
		expect(durationText('2026-12-24T15:00:00Z', 'roto')).toBeNull();
	});
	it('el texto para compartir lleva la dirección y limpia la etiqueta', () => {
		const txt = shareText({ address: 'k7f3q2ztab.amigos.juegos.ejemplo.com', label: 'Para\u202e Ana' }, { intro: 'Te invito', how: 'Dirección:', wait: 'Espera.' });
		expect(txt).toBe('Te invito (Para Ana)\n\nDirección: k7f3q2ztab.amigos.juegos.ejemplo.com\nEspera.');
	});
});

describe('aviso en vivo', () => {
	it('lo entiende, sin la dirección, y descarta lo que viene roto', () => {
		const m = parseServerMessage(JSON.stringify({ type: 'access', access: { request: 'p4v8n1c6zt', name: 'Ana', invited: true, pending: 2 } }));
		expect(m).toEqual({ type: 'access', access: { request: 'p4v8n1c6zt', name: 'Ana', invited: true, pending: 2 } });
		expect(parseServerMessage(JSON.stringify({ type: 'access' }))).toBeNull();
		expect(parseServerMessage(JSON.stringify({ type: 'access', access: { name: 'x' } }))).toBeNull();
		expect(parseServerMessage(JSON.stringify({ type: 'access', access: { request: 'r', pending: -4, name: 7 } }))).toMatchObject({ access: { name: '', pending: 0, invited: false } });
	});
});

describe('cliente de acceso y túnel', () => {
	it('cada método pega en la ruta y el cuerpo de docs/API.md', async () => {
		const h = harness(res(200, { requests: [], allowed: [], denied: [], sessions: [] }));
		await h.api.mcAccess('i 1');
		expect(h.calls()[0][0]).toBe('/api/instances/i%201/access');
		await h.api.mcAccessMode('i1', 'gate');
		expect(h.calls()[1]).toMatchObject(['/api/instances/i1/access', { method: 'PUT' }]);
		expect(JSON.parse(h.calls()[1][1].body as string)).toEqual({ mode: 'gate' });
		const real = harness(res(200, { mode: 'gate', real_ip: true, real_ip_supported: true }));
		expect(await real.api.mcAccessMode('i1', 'gate', true)).toMatchObject({ real_ip: true, real_ip_supported: true });
		expect(JSON.parse(real.calls()[0][1].body as string)).toEqual({ mode: 'gate', real_ip: true });
		expect(await h.api.mcAccessRequests('i1')).toEqual([]);
		await h.api.mcAccessDecide('i1', 'p/4', true);
		expect(h.calls()[3]).toMatchObject(['/api/instances/i1/access/requests/p%2F4/approve', { method: 'POST' }]);
		await h.api.mcAccessDecide('i1', 'p4', false);
		expect(h.calls()[4][0]).toBe('/api/instances/i1/access/requests/p4/reject');
		expect(await h.api.mcAccessAllowed('i1')).toEqual({ allowed: [], denied: [] });
		await h.api.mcAccessSessions('i1', 9999);
		expect(h.calls()[6][0]).toBe('/api/instances/i1/access/sessions?limit=500');
		await h.api.mcAccessSessions('i1');
		expect(h.calls()[7][0]).toBe('/api/instances/i1/access/sessions?limit=50');
	});
	it('quitar y olvidar codifican el nombre, también el que empieza por punto', async () => {
		const h = harness(res(204));
		await h.api.mcAccessRevoke('i1', '.Gamer 1/x');
		expect(h.calls()[0]).toMatchObject(['/api/instances/i1/access/allowed/.Gamer%201%2Fx', { method: 'DELETE' }]);
		await h.api.mcAccessForgive('i1', 'Ana');
		expect(h.calls()[1]).toMatchObject(['/api/instances/i1/access/denied/Ana', { method: 'DELETE' }]);
	});
	it('la invitación va en plural y trae su código una sola vez', async () => {
		const h = harness(res(201, { id: 'k', label: 'Para Ana', expires_at: 'x', code: 'k7f3q2ztab', address: 'k7f3q2ztab.amigos.juegos.ejemplo.com' }));
		const inv = await h.api.mcAccessInvite('i1', { label: 'Para Ana', hours: 24 });
		expect(h.calls()[0]).toMatchObject(['/api/instances/i1/access/invites', { method: 'POST' }]);
		expect(JSON.parse(h.calls()[0][1].body as string)).toEqual({ label: 'Para Ana', hours: 24 });
		expect(inv.code).toBe('k7f3q2ztab');
		expect((await harness(res(201, { id: 'k', code: 'c' })).api.mcAccessInvite('i1', {})).address).toBeNull();
	});
	it('el túnel: emparejar, pausar, desvincular y publicar', async () => {
		const h = harness(res(200, { phase: 'connected', relay: 'r:7443', domain: 'd.com' }));
		expect((await h.api.mcTunnel()).phase).toBe('connected');
		await h.api.mcTunnelPair('colmena-abc');
		expect(h.calls()[1]).toMatchObject(['/api/tunnel', { method: 'POST' }]);
		expect(JSON.parse(h.calls()[1][1].body as string)).toEqual({ code: 'colmena-abc' });
		await h.api.mcTunnelPause(true);
		expect(JSON.parse(h.calls()[2][1].body as string)).toEqual({ paused: true });
		await h.api.mcTunnelPublish('i1', { enabled: true, name: 'amigos' });
		expect(h.calls()[3]).toMatchObject(['/api/instances/i1/tunnel', { method: 'PUT' }]);
		await harness(res(204)).api.mcTunnelUnpair();
	});
	it('los errores llevan estado y campo para pintarlos junto al control', async () => {
		const h = harness(res(400, { error: { code: 'invalid_request', message: 'el código ya se usó', field: 'code' } }));
		await expect(h.api.mcTunnelPair('colmena-abc')).rejects.toMatchObject({ status: 400, field: 'code' });
		await expect(harness(res(503, { error: { code: 'unavailable', message: 'no contesta' } })).api.mcTunnelPair('colmena-abc')).rejects.toMatchObject({ status: 503 });
	});
});

describe('maqueta de acceso y túnel', () => {
	async function mock(role = 'admin') {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', role === 'viewer' ? 'leo' : 'admin');
		const { mockFetch } = await import('../src/lib/mock');
		const { resetAccessMock } = await import('../src/lib/minecraft/mockAccess');
		resetAccessMock();
		return createHttpBackend(mockFetch as unknown as typeof fetch);
	}
	const id = 'k3f9x2m7qa';

	it('trae la portería con solicitudes hostiles y muchas, cada una con la forma real', async () => {
		const api = await mock();
		const a = await api.mcAccess(id);
		expect(a).toMatchObject({ mode: 'gate', offline_mode: false });
		const list = await api.mcAccessRequests(id);
		expect(list.length).toBe(a.pending);
		expect(list.length).toBeGreaterThan(10);
		expect(list.some((r) => r.name_known)).toBe(true);
		expect(list.some((r) => r.invited && r.invite)).toBe(true);
		expect(list.some((r) => r.via === 'tunnel')).toBe(true);
		expect(list.some((r) => /\u202e/.test(r.name))).toBe(true);
	});
	it('aceptar quita la solicitud y aprueba; rechazar la deja en rechazados y se puede olvidar', async () => {
		const api = await mock();
		const [first, second] = await api.mcAccessRequests(id);
		const after = await api.mcAccessDecide(id, first.id, true);
		expect(after.some((r) => r.id === first.id)).toBe(false);
		expect((await api.mcAccessAllowed(id)).allowed.some((x) => x.name === first.name)).toBe(true);
		await api.mcAccessDecide(id, second.id, false);
		expect((await api.mcAccessAllowed(id)).denied.some((x) => x.name === second.name)).toBe(true);
		await api.mcAccessForgive(id, second.name);
		expect((await api.mcAccessAllowed(id)).denied.some((x) => x.name === second.name)).toBe(false);
		await api.mcAccessRevoke(id, first.name);
		await expect(api.mcAccessRevoke(id, first.name)).rejects.toMatchObject({ status: 404 });
	});
	it('una solicitud que ya no existe da 404', async () => {
		const api = await mock();
		await expect(api.mcAccessDecide(id, 'noexiste', true)).rejects.toMatchObject({ status: 404 });
		const ghost = (await api.mcAccessRequests(id)).find((r) => r.name === 'Fantasma')!;
		await expect(api.mcAccessDecide(id, ghost.id, true)).rejects.toMatchObject({ status: 404 });
	});
	it('un lector mira con la dirección recortada y no decide', async () => {
		const api = await mock('viewer');
		const list = await api.mcAccessRequests(id);
		expect(list.find((r) => r.name === 'Valentina_x')!.ip).toBe('181.54.20.x');
		await expect(api.mcAccessDecide(id, list[0].id, true)).rejects.toMatchObject({ status: 403 });
		await expect(api.mcAccessMode(id, 'open')).rejects.toMatchObject({ status: 403 });
		await expect(api.mcTunnel()).rejects.toMatchObject({ status: 403 });
	});
	it('cambiar el modo con el servidor en marcha pide reiniciar; mal modo da 400', async () => {
		const api = await mock();
		expect(await api.mcAccessMode(id, 'whitelist')).toMatchObject({ mode: 'whitelist', restart_required: true });
		await expect(api.mcAccessMode(id, 'raro' as never)).rejects.toMatchObject({ status: 400 });
		expect((await api.mcAccessMode(id, 'gate')).mode).toBe('gate');
	});
	it('la IP real solo va con la portería y pide reiniciar', async () => {
		const api = await mock();
		expect(await api.mcAccess(id)).toMatchObject({ mode: 'gate', real_ip: false, real_ip_supported: true });
		await expect(api.mcAccessMode(id, 'open', true)).rejects.toMatchObject({ status: 400, field: 'real_ip' });
		const on = await api.mcAccessMode(id, 'gate', true);
		expect(on).toMatchObject({ real_ip: true, restart_required: true });
		expect((await api.mcAccessMode(id, 'gate')).real_ip).toBe(true);
		expect((await api.mcAccessMode(id, 'open')).real_ip).toBe(false);
	});
	it('las invitaciones se acaban a las 20 y la dirección falta sin relay', async () => {
		const api = await mock();
		const inv = await api.mcAccessInvite(id, { label: 'Para Ana', hours: 24 });
		expect(inv.address).toBeNull();
		expect(inv.code).toHaveLength(10);
		await expect(api.mcAccessInvite(id, { hours: 9999 })).rejects.toMatchObject({ status: 400, field: 'hours' });
		for (let i = 0; i < 18; i++) await api.mcAccessInvite(id, {});
		await expect(api.mcAccessInvite(id, {})).rejects.toMatchObject({ status: 409 });
	});
	it('el relay: sin emparejar no se publica; los códigos malos dan su error; emparejado, la invitación trae dirección', async () => {
		const api = await mock();
		expect((await api.mcTunnel()).phase).toBe('off');
		await expect(api.mcTunnelPublish(id, { enabled: true, name: 'amigos' })).rejects.toMatchObject({ status: 409 });
		await expect(api.mcTunnelPair('hola')).rejects.toMatchObject({ status: 400, field: 'code' });
		await expect(api.mcTunnelPair('colmena-sinrelay-xyz')).rejects.toMatchObject({ status: 503 });
		const t = await api.mcTunnelPair('colmena-abcdef1234');
		expect(t).toMatchObject({ phase: 'connected', domain: 'juegos.ejemplo.com', max_tunnels: 3 });
		await expect(api.mcTunnelPair('colmena-abcdef1234')).rejects.toMatchObject({ status: 409 });
		await expect(api.mcTunnelPublish(id, { enabled: true, name: 'Mal Nombre' })).rejects.toMatchObject({ status: 400, field: 'name' });
		const p = await api.mcTunnelPublish(id, { enabled: true, name: 'amigos' });
		expect(p).toMatchObject({ enabled: true, address: 'amigos.juegos.ejemplo.com', open: true, phase: 'connected' });
		await expect(api.mcTunnelPublish('p8d2n5w1zt', { enabled: true, name: 'amigos' })).rejects.toMatchObject({ status: 409 });
		const inv = await api.mcAccessInvite(id, {});
		expect(inv.address).toBe(`${inv.code}.amigos.juegos.ejemplo.com`);
		expect((await api.mcTunnelPause(true)).phase).toBe('paused');
		await api.mcTunnelUnpair();
		expect((await api.mcAccess(id)).tunnel).toMatchObject({ enabled: false, address: null, phase: 'off' });
	});
});
