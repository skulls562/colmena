/**
 * Maqueta de «Red y túnel» (VITE_MOCK=1): las rutas y formas de docs/API.md (M6), con datos inventados y casos hostiles
 * (nombres con marcas de dirección o con HTML, IPv6 larga, muchas solicitudes, 403/404/409/503).
 */
/* eslint-disable @typescript-eslint/no-explicit-any */
import type { Ctx } from '../mockExtra';
import { TUNNEL_NAME_RE } from './access';
import type { AccessAllowed, AccessDenied, AccessRequest, AccessSession, McAccess, McAccessMode, McTunnel } from './types';

const iso = (t = Date.now()) => new Date(t).toISOString();
const rid = (n = 10) => Array.from({ length: n }, () => 'abcdefghijklmnopqrstuvwxyz0123456789'[Math.floor(Math.random() * 36)]).join('');
const MIN = 60_000;
const DOMAIN = 'juegos.ejemplo.com';

interface AccessState {
	mode: McAccessMode;
	restartRequired: boolean;
	realIp: boolean;
	requests: AccessRequest[];
	allowed: AccessAllowed[];
	denied: AccessDenied[];
	sessions: AccessSession[];
	invites: { id: string; label: string; expires_at: string }[];
	tunnelOn: boolean;
	tunnelName: string;
	wake?: { on: boolean; idle_minutes: number };
}
const states = new Map<string, AccessState>();
const tunnel: { paired: boolean; paused: boolean; since: string | null } = { paired: false, paused: false, since: null };
export function resetAccessMock() {
	states.clear();
	tunnel.paired = false;
	tunnel.paused = false;
	tunnel.since = null;
}

const req = (name: string, ip: string, o: Partial<AccessRequest> = {}): AccessRequest => ({
	id: rid(),
	name,
	ip,
	via: 'direct',
	at: iso(Date.now() - 5 * MIN),
	last_at: iso(Date.now() - 3 * MIN),
	attempts: 1,
	name_known: false,
	invited: false,
	invite: '',
	...o
});

/** Nombres que un desconocido puede mandar en el saludo: el juego los limita a 16, la portería no se fía. */
function hostile(): AccessRequest[] {
	const long = 'A'.repeat(64);
	return [
		req('Valentina_x', '181.54.20.17', { attempts: 2, at: iso(Date.now() - 6 * MIN), last_at: iso(Date.now() - MIN) }),
		req('Marina_77', '2800:484:1c7a:2f00::/64', { via: 'tunnel', name_known: true, attempts: 3, last_at: iso(Date.now() - 2 * MIN) }),
		req('Ana', '203.0.113.7', { via: 'tunnel', invited: true, invite: 'Para Ana', last_at: iso(Date.now() - 20_000) }),
		req('ñandú\u202egpj.exe', '190.25.114.8', { last_at: iso(Date.now() - 9 * MIN) }),
		req('<img src=x onerror=alert(1)>', '2001:0db8:85a3:08d3:1319:8a2e:0370:7348/64', { last_at: iso(Date.now() - 11 * MIN) }),
		req(long, '2001:db8:1234:5678:9abc:def0:1234:5678:9abc:def0:1234:5678', { last_at: iso(Date.now() - 15 * MIN) }),
		req('\u200b\u200b', '10.0.0.1', { last_at: iso(Date.now() - 16 * MIN) }),
		req('Fantasma', '45.7.7.7', { last_at: iso(Date.now() - 17 * MIN) }),
		...Array.from({ length: 9 }, (_, i) => req(`Visitante${i + 1}`, `190.14.${77 + i}.31`, { last_at: iso(Date.now() - (20 + i * 4) * MIN) }))
	];
}

function seed(inst: any): AccessState {
	const base: AccessState = { mode: 'open', restartRequired: false, realIp: false, requests: [], allowed: [], denied: [], sessions: [], invites: [], tunnelOn: false, tunnelName: '' };
	if (inst.id === 'k3f9x2m7qa') {
		return {
			...base,
			mode: 'gate',
			requests: hostile(),
			allowed: [
				{ name: 'Marina_77', addresses: ['186.80.12.4', '2800:484:1c7a:2f00::/64'], approved_by: 'admin', since: iso(Date.now() - 6e8), online: true },
				{ name: 'Tomas', addresses: ['186.80.12.4'], approved_by: 'admin', since: iso(Date.now() - 5e8), online: true },
				{ name: 'Nerea', addresses: ['190.14.77.31'], approved_by: 'ana', since: iso(Date.now() - 3e8), online: false }
			],
			denied: [{ name: 'Griefer99', ip: '45.9.20.1', at: iso(Date.now() - 2e8) }],
			sessions: [
				{ name: 'Marina_77', ip: '186.80.12.4', via: 'direct', started_at: iso(Date.now() - 50 * MIN), ended_at: null, online: true },
				{ name: 'Tomas', ip: '186.80.12.4', via: 'tunnel', started_at: iso(Date.now() - 35 * MIN), ended_at: null, online: true },
				{ name: 'Nerea', ip: '190.14.77.31', via: 'direct', started_at: iso(Date.now() - 5 * 3600_000), ended_at: iso(Date.now() - 3 * 3600_000), online: false },
				{ name: 'Rosa', ip: '2800:484:1c7a:2f00::/64', via: 'tunnel', started_at: iso(Date.now() - 30 * 3600_000), ended_at: null, online: false }
			],
			invites: [{ id: 'k3m9x2ab7q', label: 'Para Lucía', expires_at: iso(Date.now() + 5 * 86400_000) }]
		};
	}
	if (inst.id === 'h6v4c9b3ux') return { ...base, mode: 'whitelist' };
	return base;
}
function state(inst: any): AccessState {
	let s = states.get(inst.id);
	if (!s) {
		s = seed(inst);
		states.set(inst.id, s);
	}
	return s;
}

const trim = (ip: string, role: string): string => {
	if (role !== 'viewer') return ip;
	if (ip.includes(':')) return ip.replace(/(?::[0-9a-f]*){3,}(\/\d+)?$/i, ':x$1');
	return ip.replace(/\.\d+$/, '.x');
};
const publishedAddress = (s: AccessState) => (tunnel.paired && s.tunnelOn && s.tunnelName ? `${s.tunnelName}.${DOMAIN}` : null);

const takesRealIp = (inst: any): boolean => ['paper', 'purpur', 'folia'].includes(String(inst.variables?.software));

function accessView(inst: any, s: AccessState, offline: boolean): McAccess {
	const warnings: string[] = [];
	if (s.mode === 'gate' && (!s.realIp || s.restartRequired)) warnings.push('Para el juego, quien pasa por Colmena viene de 127.0.0.1: no uses «ban-ip» y mira las solicitudes aquí, no en el registro del juego.');
	if (offline && s.mode !== 'open') warnings.push('El modo en línea del servidor está apagado: el juego no comprueba la cuenta de nadie y un nombre se puede falsificar. Lo que de verdad decide es la dirección.');
	const addr = publishedAddress(s);
	return {
		mode: s.mode,
		restart_required: s.restartRequired,
		offline_mode: offline,
		real_ip: s.realIp,
		real_ip_supported: takesRealIp(inst),
		wake: s.wake ?? { on: false, idle_minutes: 15 },
		port: Number(inst.ports?.[0]?.port ?? 25565),
		pending: s.requests.length,
		allowed: s.allowed.length,
		inside: s.sessions.filter((x) => x.online).length,
		invites: s.invites,
		tunnel: {
			enabled: s.tunnelOn,
			name: s.tunnelName,
			address: tunnel.paired ? addr : null,
			open: !!addr && !tunnel.paused,
			phase: !tunnel.paired ? 'off' : tunnel.paused ? 'paused' : 'connected',
			error: s.tunnelName === 'ocupado' ? 'ese nombre ya es de otra cuenta del relay' : ''
		},
		playit: inst.playit ?? '',
		warnings
	};
}

const tunnelView = (): McTunnel => {
	if (!tunnel.paired) return { phase: 'off', relay: '', domain: '', account: '', max_tunnels: 0, since: null, latency_ms: null, players: 0, bytes_in: 0, bytes_out: 0, error: '' };
	const up = tunnel.since ? Date.now() - Date.parse(tunnel.since) : 0;
	return {
		phase: tunnel.paused ? 'paused' : 'connected',
		relay: `relay.${DOMAIN}:7443`,
		domain: DOMAIN,
		account: 'k7m2p9qa',
		max_tunnels: 3,
		since: tunnel.since,
		latency_ms: tunnel.paused ? null : 30 + Math.round(Math.random() * 18),
		players: tunnel.paused ? 0 : 2,
		bytes_in: 120_400 + Math.round(up / 5),
		bytes_out: 9_120_000 + Math.round(up * 40),
		error: ''
	};
};

/** Entra una solicitud nueva y avisa por el WebSocket de la instancia (lo usa el socket falso). */
export function arriveRequest(inst: any, emit: (id: string, m: unknown) => void) {
	const s = state(inst);
	if (s.mode !== 'gate') return;
	const r = req(`Recien${rid(3)}`, `190.${Math.floor(Math.random() * 200)}.4.${Math.floor(Math.random() * 200)}`, { at: iso(), last_at: iso() });
	s.requests = [r, ...s.requests].slice(0, 30);
	emit(inst.id, { type: 'access', access: { request: r.id, name: r.name, invited: false, pending: s.requests.length } });
}

/** Rutas `/api/instances/{id}/access…`, `/api/instances/{id}/tunnel` y `/api/tunnel`. */
export function handleAccess(c: Ctx, offlineOf: (inst: any) => boolean): Response | null {
	const { path, method, body } = c;
	const role = c.user.role;
	const operate = role === 'operator' || role === 'admin';
	const admin = role === 'admin';
	const forbid = (who: string) => c.fail(403, 'forbidden', `solo ${who} puede hacerlo`);

	if (path === '/api/tunnel') {
		if (role !== 'owner') return forbid('la dueña del equipo');
		if (method === 'GET') return c.json(200, tunnelView());
		if (method === 'POST') {
			const code = String(body?.code ?? '').trim();
			if (tunnel.paired) return c.fail(409, 'conflict', 'ya hay un relay emparejado: desvincúlalo antes');
			if (!/^colmena-[A-Za-z0-9_-]{8,}$/.test(code)) return c.fail(400, 'invalid_request', 'ese código no es de un relay de Colmena', 'code');
			if (code.includes('fallo')) return c.fail(400, 'invalid_request', 'el código ya se usó o venció', 'code');
			if (code.includes('sinrelay')) return c.fail(503, 'unavailable', 'el relay no contesta: mira que esté encendido y que el puerto 7443 esté abierto');
			tunnel.paired = true;
			tunnel.paused = false;
			tunnel.since = iso();
			return c.json(200, tunnelView());
		}
		if (!tunnel.paired) return c.fail(409, 'conflict', 'no hay relay emparejado');
		if (method === 'PUT') {
			tunnel.paused = body?.paused === true;
			return c.json(200, tunnelView());
		}
		if (method === 'DELETE') {
			tunnel.paired = false;
			for (const s of states.values()) s.tunnelOn = false;
			return c.json(204);
		}
		return null;
	}

	const m = /^\/api\/instances\/([a-z0-9]+)\/(access|tunnel|minecraft\/playit)(?:\/(.+))?$/.exec(path);
	if (!m) return null;
	const inst = c.inst(m[1]);
	if (!inst) return c.fail(404, 'not_found', 'esa instancia no existe');
	const s = state(inst);
	const rest = m[3] ?? '';
	const view = () => accessView(inst, s, offlineOf(inst));

	if (m[2] === 'minecraft/playit') {
		if (method !== 'PUT' || rest) return null;
		if (!admin) return forbid('un administrador');
		inst.playit = String(body?.address ?? '').trim();
		return c.json(200, view());
	}

	if (m[2] === 'tunnel') {
		if (method !== 'PUT' || rest) return null;
		if (!admin) return forbid('un administrador');
		if (!tunnel.paired) return c.fail(409, 'conflict', 'primero hay que emparejar un relay');
		const name = String(body?.name ?? s.tunnelName).trim();
		if (body?.enabled === true) {
			if (!TUNNEL_NAME_RE.test(name)) return c.fail(400, 'invalid_request', 'el nombre son de 3 a 32 letras minúsculas, números o guiones', 'name');
			for (const [id, o] of states) if (id !== inst.id && o.tunnelOn && o.tunnelName === name) return c.fail(409, 'conflict', 'ese nombre ya lo usa otro servidor');
			s.tunnelName = name;
		}
		s.tunnelOn = body?.enabled === true;
		return c.json(200, view().tunnel);
	}

	if (rest === '' && method === 'GET') return c.json(200, view());
	if (rest === 'wake' && method === 'PUT') {
		if (!admin) return forbid('un administrador');
		s.wake = { on: body?.on === true, idle_minutes: body?.idle_minutes ?? s.wake?.idle_minutes ?? 15 };
		return c.json(200, view());
	}
	if (rest === '' && method === 'PUT') {
		if (!admin) return forbid('un administrador');
		if (inst.install?.status && inst.install.status !== 'ready') return c.fail(409, 'conflict', 'el servidor se está instalando: espera a que termine');
		const mode = body?.mode;
		if (mode !== 'open' && mode !== 'whitelist' && mode !== 'gate') return c.fail(400, 'invalid_request', 'el modo es open, whitelist o gate', 'mode');
		const realIp = mode === 'gate' && (body?.real_ip ?? s.realIp);
		if (body?.real_ip === true && mode !== 'gate') return c.fail(400, 'invalid_request', 'la IP real solo se puede pasar con la portería', 'real_ip');
		if (realIp && !takesRealIp(inst)) return c.fail(409, 'conflict', 'el servidor instalado no sabe recibir la IP real: solo Paper, Purpur y Folia desde Minecraft 1.19');
		s.restartRequired = (mode !== s.mode || realIp !== s.realIp) && inst.state === 'running';
		s.mode = mode;
		s.realIp = realIp;
		return c.json(200, view());
	}
	if (rest === 'requests' && method === 'GET') return c.json(200, { requests: s.requests.map((r) => ({ ...r, ip: trim(r.ip, role) })) });
	if (rest === 'allowed' && method === 'GET') return c.json(200, { allowed: s.allowed.map((a) => ({ ...a, addresses: a.addresses.map((x) => trim(x, role)) })), denied: s.denied.map((d) => ({ ...d, ip: trim(d.ip, role) })) });
	if (rest === 'sessions' && method === 'GET') {
		const limit = Math.min(500, Math.max(1, Number(c.url.searchParams.get('limit')) || 50));
		return c.json(200, { sessions: s.sessions.slice(0, limit).map((x) => ({ ...x, ip: trim(x.ip, role) })) });
	}
	if (!operate) return forbid('un operador o un administrador');

	let q: RegExpExecArray | null;
	if ((q = /^requests\/([^/]+)\/(approve|reject)$/.exec(rest)) && method === 'POST') {
		const r = s.requests.find((x) => x.id === q![1]);
		if (!r || r.name === 'Fantasma') {
			s.requests = s.requests.filter((x) => x.id !== q![1]);
			return c.fail(404, 'not_found', 'esa solicitud ya no existe: otra persona la atendió o caducó');
		}
		s.requests = s.requests.filter((x) => x.id !== r.id);
		if (q[2] === 'approve') {
			const known = s.allowed.find((a) => a.name === r.name);
			if (known) known.addresses = [r.ip, ...known.addresses].slice(0, 5);
			else s.allowed = [...s.allowed, { name: r.name, addresses: [r.ip], approved_by: c.user.username, since: iso(), online: false }];
		} else if (!s.denied.some((d) => d.name === r.name)) s.denied = [{ name: r.name, ip: r.ip, at: iso() }, ...s.denied];
		return c.json(200, { requests: s.requests.map((x) => ({ ...x, ip: trim(x.ip, role) })) });
	}
	if ((q = /^(allowed|denied)\/(.+)$/.exec(rest)) && method === 'DELETE') {
		const name = decodeURIComponent(q[2]);
		if (q[1] === 'allowed') {
			if (!s.allowed.some((a) => a.name === name)) return c.fail(404, 'not_found', 'ese nombre no está aprobado');
			s.allowed = s.allowed.filter((a) => a.name !== name);
		} else {
			if (!s.denied.some((a) => a.name === name)) return c.fail(404, 'not_found', 'ese nombre no está rechazado');
			s.denied = s.denied.filter((a) => a.name !== name);
		}
		return c.json(204);
	}
	if (rest === 'invites' && method === 'POST') {
		const now = Date.now();
		s.invites = s.invites.filter((i) => Date.parse(i.expires_at) > now);
		if (s.invites.length >= 20) return c.fail(409, 'conflict', 'ya hay 20 invitaciones sin usar: espera a que se usen o venzan');
		const hours = body?.hours === undefined ? 168 : Number(body.hours);
		if (!Number.isFinite(hours) || hours < 1 || hours > 720) return c.fail(400, 'invalid_request', 'la invitación dura de 1 hora a 30 días', 'hours');
		const label = String(body?.label ?? '').trim().slice(0, 40);
		const code = rid(10);
		const inv = { id: rid(10), label, expires_at: iso(now + hours * 3600_000) };
		s.invites = [...s.invites, inv];
		const addr = publishedAddress(s);
		return c.json(201, { ...inv, code, address: addr ? `${code}.${addr}` : null });
	}
	return null;
}
