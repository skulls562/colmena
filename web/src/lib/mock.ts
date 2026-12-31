/**
 * Servidor simulado (VITE_MOCK=1): un `fetch` y un `WebSocket` falsos que responden con las mismas
 * formas que docs/API.md. Datos inventados; sirve para desarrollar y hacer capturas sin backend.
 * Vive en memoria; solo guarda en localStorage si hay administrador creado y sesión iniciada.
 */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { suggestPort } from './minecraft/create';
import { audit, connectMockDrive, ensureUsers, findUser, handleExtra, meView, MOCK_COMMANDS, MOCK_EVENTS, MOCK_OTP_CODE, mockUploadInto, NEW_ACCOUNT, totpBlocked } from './mockExtra';
import { handleSync, mockSyncStart } from './mockSync';
import { handleLoans, mockLoanStop } from './mockLoans';
import { accessOn, actingOn, handleShares } from './mockShares';
import { validName } from './username';
import { ApiError } from './errors';
import { handleMinecraft, plantContent } from './minecraft/mock';
import { arriveRequest } from './minecraft/mockAccess';
import { getDraft, planItemIds } from './minecraft/mockPlanner';
import { MOCK_PACK_MODS } from './minecraft/mockData';
import { checkMockSeal, mockSeal } from './minecraft/mockSeal';
import type { UploadHandle, UploadProgress } from './types';
import { xhrUploadJson } from './api';

const ADMIN_KEY = 'colmena.mock.admin';
const SESSION_KEY = 'colmena.mock.session';
const rand = (a: number, b: number) => a + Math.random() * (b - a);
const pick = <T>(a: readonly T[]) => a[Math.floor(Math.random() * a.length)];
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

const TEMPLATES: any[] = [
	{
		id: 'minecraft-java', version: '1.21.4', name: 'Minecraft Java', cover: 'minecraft', category: 'sandbox', supported: true,
		description: 'Vanilla, con plugins, con mods o un modpack: Paper, Purpur, Fabric, NeoForge y más. Colmena descarga Java y el servidor por ti.',
		variables: [
			{ key: 'software', label: 'Software', description: '', type: 'string', default: 'paper', required: true },
			{ key: 'mc_version', label: 'Versión de Minecraft', description: '', type: 'string', default: '1.21.4', required: true },
			{ key: 'eula_accepted', label: 'EULA de Mojang aceptado', description: '', type: 'bool', default: false, required: true },
			{ key: 'motd', label: 'Mensaje de bienvenida', description: '', type: 'string', default: 'Un servidor de Colmena', required: false, min: 0, max: 80 },
			{ key: 'max_players', label: 'Jugadores máximos', description: '', type: 'int', default: 20, required: true, min: 1, max: 500 }
		],
		ports: [{ key: 'game', label: 'Puerto del juego', protocol: 'tcp', default: 25565 }],
		limits: { ram_mb: 4096, cpu_percent: 0 }, restart: { enabled: true, max_attempts: 3, delay_s: 10 }
	},
	{
		id: 'minecraft-bedrock', version: '1.21.50', name: 'Minecraft Bedrock', cover: 'bedrock', category: 'sandbox', supported: true,
		description: 'Para móviles, consolas y Windows. Menos memoria y un mundo propio.',
		variables: [{ key: 'max_players', label: 'Jugadores máximos', description: '', type: 'int', default: 10, required: true, min: 1, max: 50 }],
		ports: [{ key: 'game', label: 'Puerto del juego', protocol: 'udp', default: 19132 }],
		limits: { ram_mb: 1024, cpu_percent: 0 }, restart: { enabled: false, max_attempts: 3, delay_s: 5 }
	},
	{
		id: 'servidor-linux', version: '0.3.0', name: 'Servidor genérico (solo Linux)', cover: 'generico', category: 'demo', supported: false,
		description: 'Ejemplo de plantilla que no arranca en este sistema operativo.',
		variables: [], ports: [{ key: 'game', label: 'Puerto', protocol: 'tcp', default: 27015 }],
		limits: { ram_mb: 512, cpu_percent: 0 }, restart: { enabled: false, max_attempts: 3, delay_s: 5 }
	}
];

// Las plantillas de ejemplo admiten dos comandos y los sucesos habituales en las tareas programadas.
for (const tpl of TEMPLATES) Object.assign(tpl, { commands: MOCK_COMMANDS, events: MOCK_EVENTS, saves_before_backup: tpl.cover === 'minecraft' });

const iso = (t = Date.now()) => new Date(t).toISOString();
function seed(): any[] {
	const mk = (o: any) => ({
		template: { id: o.tpl, name: TEMPLATES.find((t) => t.id === o.tpl)!.name, version: '1.21.4' },
		cover: TEMPLATES.find((t) => t.id === o.tpl)!.cover, category: 'sandbox', state: 'stopped',
		install: { status: 'ready', step: '', error: '' },
		ports: [{ key: 'game', label: 'Puerto del juego', protocol: o.tpl === 'minecraft-bedrock' ? 'udp' : 'tcp', port: o.port }],
		limits: { ram_mb: o.ram ?? 4096, cpu_percent: 0 }, restart: { enabled: false, max_attempts: 3, delay_s: 5 }, autostart: false,
		tags: [], variables: { max_players: 20, ...(o.sw ? { software: o.sw, mc_version: o.v, eula_accepted: true } : {}) }, secrets_set: [], started_at: null, exit_code: null, last_error: '', metrics: null,
		players: [], warnings: [], timezone: 'America/Bogota', created_at: iso(Date.now() - 9e8), updated_at: iso(), ...o, tpl: undefined, sw: undefined, v: undefined, port: undefined, ram: undefined
	});
	return [
		mk({ id: 'k3f9x2m7qa', secrets_set: ['rcon_password'], name: 'Supervivencia familiar', tpl: 'minecraft-java', sw: 'paper', v: '1.21.4', port: 25565, state: 'running', tags: ['amigos', 'survival'], metrics: { cpu: 23, ram_mb: 2840, ram_max_mb: 4096, players: 4, players_max: 12 }, players: ['Marina_77', 'Tomas', 'Nerea', 'Rosa'], started_at: iso(Date.now() - 6e6) }),
		mk({ id: 'p8d2n5w1zt', name: 'Creativo de la tarde', tpl: 'minecraft-java', sw: 'vanilla', v: '1.21.4', port: 25566, ram: 3072, state: 'running', tags: ['creativo', 'amigos'], metrics: { cpu: 11, ram_mb: 1710, ram_max_mb: 3072, players: 2, players_max: 8 }, players: ['LuciaPixel', 'Carlitos'] }),
		mk({ id: 'h6v4c9b3ux', name: 'Skyblock de Marina', tpl: 'minecraft-java', sw: 'paper', v: '1.21.4', port: 25567, state: 'crashed', tags: ['minijuego'], exit_code: 137, last_error: 'El proceso terminó por falta de memoria (código 137).' }),
		mk({ id: 'm2s7e1q8lr', name: 'Mods de invierno', tpl: 'minecraft-java', sw: 'fabric', v: '1.21.1', port: 25568, ram: 6144, state: 'starting', tags: ['mods'], metrics: { cpu: 62, ram_mb: 900, ram_max_mb: 6144, players: 0, players_max: 6 } }),
		mk({ id: 'b9j3k6y4od', name: 'Bedrock en casa', tpl: 'minecraft-bedrock', port: 19132, ram: 1024, tags: ['familia', 'móvil'] }),
		mk({ id: 'r1a5t8g2nf', name: 'Pruebas 1.21', tpl: 'minecraft-java', sw: 'vanilla', v: '1.21.4', port: 25570, ram: 2048, tags: ['pruebas'] }),
		mk({ id: 'w4q7z3c6ve', name: 'Hardcore del sábado', tpl: 'minecraft-java', sw: 'paper', v: '1.21.4', port: 25571, tags: ['survival', 'amigos'] })
	];
}

const JOIN = ['Marina_77', 'Tomas', 'LuciaPixel', 'Carlitos', 'Nerea', 'Dani_Ender', 'Rosa'];
const CHAT = ['alguien tiene hierro?', 'voy a la mina', 'cuidado con el creeper', 'ya terminé la casa', 'quien trae antorchas', 'gg'];
function genLine(at = Date.now()): { level: string; text: string } {
	const r = Math.random();
	const c = new Date(at).toTimeString().slice(0, 8);
	const p = (l: string) => `[${c} ${l}]: `;
	if (r < 0.2) return { level: 'info', text: `${p('INFO')}${pick(JOIN)} joined the game` };
	if (r < 0.3) return { level: 'info', text: `${p('INFO')}${pick(JOIN)} left the game` };
	if (r < 0.5) return { level: 'chat', text: `<${pick(JOIN)}> ${pick(CHAT)}` };
	if (r < 0.6) return { level: 'info', text: `${p('INFO')}Saved the game` };
	if (r < 0.7) return { level: 'debug', text: `${p('DEBUG')}Chunk ${Math.round(rand(-40, 40))},${Math.round(rand(-40, 40))} cargado en ${Math.round(rand(2, 30))} ms` };
	if (r < 0.86) return { level: 'warn', text: `${p('WARN')}Can't keep up! Is the server overloaded? Running ${Math.round(rand(2000, 4200))}ms behind` };
	if (r < 0.94) return { level: 'warn', text: `${p('WARN')}${pick(JOIN)} se movió demasiado rápido` };
	return { level: 'error', text: `${p('ERROR')}No se pudo guardar el chunk ${Math.round(rand(-40, 40))},${Math.round(rand(-40, 40))}: acceso denegado` };
}

const STATE = { instances: seed() as any[], hooks: new Map<string, Set<(m: unknown) => void>>() };
const emit = (id: string, m: unknown) => STATE.hooks.get(id)?.forEach((f) => f(m));
const find = (id: string) => STATE.instances.find((i) => i.id === id);
function setInst(id: string, patch: any) {
	const i = find(id);
	if (!i) return;
	Object.assign(i, patch, { updated_at: iso() });
	if (patch.state) emit(id, { type: 'state', state: patch.state });
}
const later = (id: string, ms: number, patch: any) => setTimeout(() => find(id) && setInst(id, patch), ms);

// «Mods de invierno» termina de arrancar sola; las que están en marcha varían su uso.
later('m2s7e1q8lr', 6000, { state: 'running', metrics: { cpu: 34, ram_mb: 2100, ram_max_mb: 6144, players: 0, players_max: 6 } });
setInterval(() => {
	for (const i of STATE.instances) {
		if (i.state !== 'running' || !i.metrics) continue;
		const m = i.metrics;
		m.cpu = Math.round(Math.max(2, Math.min(97, m.cpu + rand(-6, 6))) * 10) / 10;
		m.ram_mb = Math.round(Math.max(600, Math.min(m.ram_max_mb - 100, m.ram_mb + rand(-60, 70))));
		if (Math.random() < 0.15) m.players = Math.max(0, Math.min(m.players_max, m.players + pick([-1, 1])));
		emit(i.id, { type: 'metrics', ...m });
	}
}, 2000);

function series(range: string) {
	const [n, step] = range === '1h' ? [60, 60_000] : range === '24h' ? [96, 15 * 60_000] : [168, 60 * 60_000];
	let cpu = 20;
	let ram = 2200;
	return Array.from({ length: n }, (_, k) => {
		cpu = Math.max(3, Math.min(95, cpu + rand(-6, 6)));
		ram = Math.max(1200, Math.min(3900, ram + rand(-120, 130)));
		return { ts: Date.now() - (n - k) * step, cpu: Math.round(cpu * 10) / 10, ram_mb: Math.round(ram), players: Math.max(0, Math.round(rand(0, 6))) };
	}).filter((_, k) => k < n * 0.4 || k > n * 0.55); // un rato apagado
}

const json = (status: number, body?: unknown) =>
	new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const fail = (status: number, code: string, message: string, field?: string) => json(status, { error: { code, message, ...(field ? { field } : {}) } });
const currentName = () => {
	const s = localStorage.getItem(SESSION_KEY);
	return (s === '1' ? localStorage.getItem(ADMIN_KEY) : s) ?? '';
};
const visible = (i: any) => ({ ...i, ...accessOn(currentName(), i), can_sleep: i.template?.id === 'minecraft-java' && i.install?.status === 'ready', dir: i.dir ?? `C:\\Colmena\\instances\\${i.id}` });

function installFlow(id: string) {
	const i = find(id);
	const mc = i?.template?.id === 'minecraft-java';
	const steps = mc
		? ['Descargando Java 21…', `Descargando servidor ${i.variables?.software ?? 'paper'} ${i.variables?.mc_version ?? ''}…`, 'Preparando el mundo y aceptando el EULA…']
		: ['Descargando archivos del juego', 'Instalando y preparando el mundo'];
	const gap = mc ? 1800 : 3300;
	setTimeout(() => setInst(id, { install: { status: 'installing', step: steps[0], error: '' } }), 900);
	steps.slice(1).forEach((st, k) => setTimeout(() => setInst(id, { install: { status: 'installing', step: st, error: '' } }), 900 + gap * (k + 1)));
	setTimeout(() => setInst(id, { install: { status: 'ready', step: '', error: '' } }), 900 + gap * steps.length);
}

/** Subida simulada: avanza por tramos para ver la barra de progreso. */
const playitLinks = new Set<string>();

/** Envío multipart simulado: el de plugins y mods pasa por la maqueta con los nombres; los demás van como siempre. */
export function mockRawUpload<T>(url: string, files: File | File[], onProgress: (p: UploadProgress) => void): { promise: Promise<T>; abort(): void } {
	if (!/\/(content\/upload|instances\/import)(\?|$)/.test(url)) return xhrUploadJson<T>(url, files, onProgress);
	const list = Array.isArray(files) ? files : [files];
	let aborted = false;
	const promise = (async () => {
		const total = list.reduce((n, f) => n + f.size, 0) || 1;
		onProgress({ loaded: total / 2, total });
		const res = await mockFetch(url, { method: 'POST', body: JSON.stringify({ files: list.map((f) => f.name) }) });
		if (aborted) throw new ApiError(0, 'abort', 'aborted');
		onProgress({ loaded: total, total });
		const data = await res.json();
		if (!res.ok) throw new ApiError(res.status, data.error.message, data.error.code, data.error.field ?? '', data);
		return data as T;
	})();
	return { promise, abort: () => void (aborted = true) };
}

export function mockUpload(url: string, files: File[], onProgress: (p: UploadProgress) => void): UploadHandle {
	const u = new URL(url, 'http://x');
	const id = /\/instances\/([a-z0-9]+)\//.exec(u.pathname)?.[1] ?? '';
	const total = files.reduce((n, f) => n + f.size, 0) || 1;
	let timer: ReturnType<typeof setInterval> | undefined;
	let rejectIt: (e: Error) => void = () => {};
	const promise = new Promise<any[]>((resolve, reject) => {
		rejectIt = reject;
		let sent = 0;
		timer = setInterval(() => {
			sent = Math.min(total, sent + Math.max(total / 12, 1));
			onProgress({ loaded: sent, total });
			if (sent < total) return;
			clearInterval(timer);
			const r = mockUploadInto(id, u.searchParams.get('path') ?? '.', files, u.searchParams.get('overwrite') === 'true');
			if (r.status === 201) resolve(r.body as any[]);
			else reject(new ApiError(r.status, (r.body as any).error.message, (r.body as any).error.code, (r.body as any).error.field ?? '', r.body));
		}, 220);
	});
	return {
		promise,
		abort() {
			clearInterval(timer);
			rejectIt(new ApiError(0, 'abort', 'aborted'));
		}
	};
}

/** Descarga simulada: un archivo de texto de ejemplo con el nombre pedido. */
export function mockDownload(href: string) {
	const u = new URL(href, 'http://x');
	const name = u.searchParams.get('path')?.split('/').pop() || (u.pathname.endsWith('/export') ? 'servidor.colmena.zip' : 'copia.tar.zst');
	const a = document.createElement('a');
	a.href = URL.createObjectURL(new Blob([`Archivo de ejemplo de la maqueta: ${name}\n`], { type: 'text/plain' }));
	a.download = name;
	document.body.append(a);
	a.click();
	a.remove();
}


/* Google simulado: el código se «aprueba» solo a la segunda pregunta. */
let googleAsked = 0;
const googleLinks = new Map<string, string>();
let googleClient = '';
const discord: { mode: string; token: boolean; hub: unknown } = { mode: 'off', token: false, hub: null };
let googleDrive = false;

const googleStart = () => {
	googleAsked = 0;
	return json(200, { user_code: 'ABCD-EFGH', verification_url: 'https://www.google.com/device', interval: 1, expires_at: new Date(Date.now() + 1800_000).toISOString() });
};

export async function mockFetch(input: RequestInfo | URL, init: RequestInit = {}): Promise<Response> {
	await wait(120 + Math.random() * 120);
	const url = new URL(String(input), 'http://x');
	const path = url.pathname;
	const method = (init.method ?? 'GET').toUpperCase();
	const body = init.body ? JSON.parse(String(init.body)) : {};
	const admin = localStorage.getItem(ADMIN_KEY);
	ensureUsers(admin ?? '');
	const sessionUser = localStorage.getItem(SESSION_KEY);
	const me = sessionUser && sessionUser !== '1' ? findUser(sessionUser) : admin && sessionUser === '1' ? findUser(admin) : undefined;
	const authed = !!me;
	const user = me ? meView(me) : { id: '', username: '', role: 'member', created_at: iso(), totp: { enabled: false, required: false, recovery_codes_left: 0 } };

	if (path === '/api/health') return json(200, { status: 'ok', version: '0.1.0-maqueta', setup_required: !admin, signup: true, google: true, google_picker: false, email: false });
	// Crear cuenta: puede crear sus servidores y no ve los de nadie.
	const signUp = (name: string, password: string) => {
		const u = ensureUsers(admin ?? '');
		u.push({ id: 'u' + u.length + Date.now().toString(36), username: name, created_at: iso(), password, ...NEW_ACCOUNT });
		localStorage.setItem(SESSION_KEY, name);
		audit(name, 'register');
		return meView(u[u.length - 1]);
	};
	if (path === '/api/register' && method === 'POST') {
		if (!admin) return fail(409, 'conflict', 'todavía no hay ninguna cuenta; crea la primera');
		const name = String(body.username ?? '').trim().toLowerCase();
		if (!validName(name)) return fail(400, 'invalid_request', 'el usuario debe tener de 3 a 32 letras sin tilde, números, puntos o guiones, o ser un correo', 'username');
		if (String(body.password ?? '').length < 10) return fail(400, 'invalid_request', 'la contraseña debe tener entre 10 y 128 caracteres', 'password');
		if (findUser(name)) return fail(409, 'conflict', 'ese nombre no está disponible; elige otro', 'username');
		return json(201, signUp(name, String(body.password)));
	}
	if (path === '/api/register/google') return googleStart();
	if (path === '/api/register/google/poll') return json(200, ++googleAsked < 2 ? { status: 'pending', interval: 1 } : { status: 'need', need: ['password'], email: 'nueva@ejemplo.com' });
	if (path === '/api/register/google/finish') {
		if (findUser('nueva@ejemplo.com')) return fail(409, 'conflict', 'este intento con Google ya no vale: empieza de nuevo');
		return json(200, { status: 'done', user: signUp('nueva@ejemplo.com', String(body.password ?? '')) });
	}
	if (path === '/api/login/google') return googleStart();
	if (path === '/api/login/google/poll') return json(200, ++googleAsked < 2 ? { status: 'pending', interval: 1 } : googleLinks.size ? { status: 'need', need: ['password'] } : { status: 'unlinked' });
	if (path === '/api/login/google/finish') {
		const u = findUser(googleLinks.keys().next().value ?? '');
		if (!u || !body.password) return fail(401, 'unauthorized', 'usuario o contraseña incorrectos');
		localStorage.setItem(SESSION_KEY, u.username);
		return json(200, { status: 'done', user: meView(u) });
	}
	if (path === '/api/setup' && method === 'POST') {
		if (admin) return fail(409, 'conflict', 'Colmena ya tiene una cuenta');
		if (!validName(body.username ?? '')) return fail(400, 'invalid_request', 'el usuario debe tener de 3 a 32 letras sin tilde, números, puntos o guiones, o ser un correo', 'username');
		if ((body.password ?? '').length < 10) return fail(400, 'invalid_request', 'la contraseña debe tener entre 10 y 128 caracteres', 'password');
		const name = String(body.username).toLowerCase();
		localStorage.setItem(ADMIN_KEY, name);
		localStorage.setItem(SESSION_KEY, name);
		const first = ensureUsers(name)[0];
		first.password = String(body.password);
		return json(201, meView(first));
	}
	if (path === '/api/login' && method === 'POST') {
		const u = admin ? findUser(String(body.username ?? '')) : undefined;
		if (!u || !body.password) return fail(401, 'unauthorized', 'usuario o contraseña incorrectos');
		if (u.totp) {
			if (!body.code) return fail(401, 'totp_required', 'escribe el código de tu aplicación de verificación', 'code');
			if (body.code !== MOCK_OTP_CODE && !/^[a-z0-9]{5}-?[a-z0-9]{5}$/i.test(body.code)) return fail(401, 'totp_invalid', 'el código no es válido o ya se usó', 'code');
		}
		localStorage.setItem(SESSION_KEY, u.username);
		audit(u.username, 'login');
		return json(200, meView(u));
	}
	if (path === '/api/logout') {
		localStorage.removeItem(SESSION_KEY);
		return json(204);
	}
	if (!authed) return fail(401, 'unauthorized', 'inicia sesión para continuar');
	// `?warn` en la dirección enseña el aviso de la carpeta de datos (solo la dueña del equipo), para probar cómo se ve.
	if (path === '/api/me') return json(200, user.role === 'owner' && /[?&]warn\b/.test(globalThis.location?.search ?? '') ? { ...user, warning: 'Colmena no pudo cerrar la carpeta de datos a las demás cuentas de este equipo: otras personas con sesión en él podrían leerla.' } : user);
	if (totpBlocked(user) && !path.startsWith('/api/me/')) return fail(403, 'totp_setup_required', 'tu rol exige la verificación en dos pasos: actívala en tu cuenta');
	if (path === '/api/me/discord') return method === 'DELETE' ? json(204) : json(200, { enabled: true, mode: 'own', bot_name: 'Colmena', linked: false, discord_name: '', linked_at: null });
	if (path === '/api/me/discord/code') {
		if (!body.password) return fail(400, 'invalid_request', 'la contraseña no es correcta', 'password');
		return json(200, { code: 'ABCD-2345', expires_at: iso(Date.now() + 6e5) });
	}
	if (path === '/api/me/google') {
		if (method === 'POST') googleDrive = !!body.drive;
		if (method === 'POST') return body.password ? googleStart() : fail(400, 'invalid_request', 'la contraseña no es correcta', 'password');
		if (method === 'DELETE') {
			googleLinks.delete(user.username);
			return json(204);
		}
		const email = googleLinks.get(user.username);
		return json(200, email ? { linked: true, email, drive: 'off' } : { linked: false });
	}
	if (path === '/api/me/google/poll') return json(200, ++googleAsked < 2 ? { status: 'pending', interval: 1 } : { status: 'confirm', email: `${user.username}@ejemplo.com` });
	if (path === '/api/me/google/confirm') {
		googleLinks.set(user.username, `${user.username}@ejemplo.com`);
		if (googleDrive) connectMockDrive(`${user.username}@ejemplo.com`);
		return json(200, { linked: true, email: googleLinks.get(user.username), drive: 'off' });
	}
	if (path === '/api/settings/discord' || path === '/api/settings/discord/hub') {
		if (user.role !== 'owner') return fail(403, 'forbidden', 'tu rol no permite hacer esto');
		if (method !== 'GET' && !body.admin_password) return fail(400, 'invalid_request', 'la contraseña no es correcta', 'admin_password');
		if (path.endsWith('/hub')) {
			discord.hub = method === 'PUT' ? { address: body.address, key: body.key, invite_url: body.invite_url, custom: true } : null;
			if (!discord.hub && discord.mode === 'shared') discord.mode = 'off';
		} else if (method === 'DELETE') Object.assign(discord, { token: false, mode: discord.mode === 'own' ? 'off' : discord.mode });
		else if (method === 'PUT') Object.assign(discord, { token: discord.token || !!body.token, mode: body.mode || 'own' });
		const on = discord.mode === 'own';
		return json(200, { mode: discord.mode, hub: discord.hub, token_set: discord.token, connected: on, idle: discord.mode === 'shared', name: on ? 'Colmena' : '', invite_url: '', problem: '' });
	}
	if (path === '/api/settings/google') {
		if (user.role !== 'owner') return fail(403, 'forbidden', 'tu rol no permite hacer esto');
		if (method !== 'GET' && !body.admin_password) return fail(400, 'invalid_request', 'la contraseña no es correcta', 'admin_password');
		if (method === 'PUT') googleClient = String(body.client_id);
		if (method === 'DELETE') googleClient = '';
		return json(200, googleClient ? { source: 'custom', client_id: googleClient, secret_set: true } : { source: 'builtin', client_id: '1-maqueta.apps.googleusercontent.com', secret_set: true });
	}
	const target = find(/^\/api\/instances\/([a-z0-9]+)/.exec(path)?.[1] ?? '');
	const mine = target && accessOn(user.username, target);
	if (target && !mine) return fail(404, 'not_found', 'esa instancia no existe');
	const acting = { ...user, ...(mine ? actingOn(mine.access) : {}) };
	const shares = handleShares({ path, method, body, hasBody: !!init.body, url, user: acting, inst: find, emit, json, fail });
	if (shares) return shares;
	const ctx = { path, method, body, hasBody: !!init.body, url, user: acting, inst: find, emit, json, fail };
	const lent = handleLoans(ctx);
	if (lent) return lent;
	const synced = handleSync(ctx, (id) => {
		setInst(id, { state: 'starting', last_error: '', exit_code: null });
		later(id, 2500, { state: 'running', metrics: { cpu: 30, ram_mb: 1500, ram_max_mb: 4096, players: 0, players_max: 20 } });
	});
	if (synced) return synced;
	const extra = handleExtra(ctx, TEMPLATES);
	if (extra) return extra;
	const mc = handleMinecraft({ path, method, body, hasBody: !!init.body, url, user: acting, inst: find, emit, json, fail });
	if (mc) return mc;
	if (path === '/api/templates') return json(200, TEMPLATES);
	let m0: RegExpExecArray | null;

	/** Crea una instancia de la maqueta a partir del cuerpo de `POST /api/instances`; devuelve el error o la instancia. */
	const create = (b: any): { error?: Response; inst?: any } => {
		const tpl = TEMPLATES.find((t) => t.id === b.template);
		if (!tpl) return { error: fail(400, 'invalid_request', 'la plantilla no existe', 'template') };
		if (!tpl.supported) return { error: fail(409, 'conflict', 'esa plantilla no arranca en este sistema operativo', 'template') };
		if (!String(b.name ?? '').trim()) return { error: fail(400, 'invalid_request', 'el nombre es obligatorio', 'name') };
		const ports = tpl.ports.map((p: any) => ({ key: p.key, label: p.label, protocol: p.protocol, port: b.ports?.[p.key] ?? p.default }));
		const clash = STATE.instances.find((i) => i.ports.some((p: any) => ports.some((q: any) => q.port === p.port)));
		if (clash) return { error: fail(409, 'conflict', `el puerto ya lo usa «${clash.name}»`, 'ports.game') };
		if (b.dir && !/^[A-Za-z]:[\\/]+[^\\/]/.test(b.dir)) return { error: fail(400, 'invalid_request', 'escribe una ruta completa de este equipo, como D:\\Servidores', 'dir') };
		const id = Array.from({ length: 10 }, () => 'abcdefghijklmnopqrstuvwxyz0123456789'[Math.floor(Math.random() * 36)]).join('');
		const inst = {
			id, owner: user.username, dir: b.dir || undefined, name: b.name.trim(), template: { id: tpl.id, name: tpl.name, version: tpl.version }, cover: tpl.cover, category: tpl.category,
			state: 'stopped', install: { status: 'pending', step: 'En cola', error: '' }, ports,
			limits: { ram_mb: b.limits?.ram_mb ?? tpl.limits.ram_mb, cpu_percent: b.limits?.cpu_percent ?? 0 },
			restart: b.restart ?? tpl.restart, autostart: !!b.autostart, tags: b.tags ?? [],
			variables: { ...Object.fromEntries(tpl.variables.map((v: any) => [v.key, v.default])), ...(b.variables ?? {}) },
			secrets_set: [], started_at: null, exit_code: null, last_error: '', metrics: null, players: [], warnings: [], timezone: 'America/Bogota', created_at: iso(), updated_at: iso()
		};
		STATE.instances.push(inst);
		installFlow(id);
		return { inst };
	};
	if (path === '/api/host/firewall') return method === 'GET' ? json(200, { supported: false, allowed: false, asked: false, local: true }) : json(202);
	if (path === '/api/host' || /^\/api\/instances\/[a-z0-9]+\/host$/.test(path))
		return json(200, { cpu: 37, ram_used_mb: 9800, ram_total_mb: 16384, disk_used: 420e9, disk_total: 500e9 });
	const link = /^\/api\/instances\/([a-z0-9]+)\/playit$/.exec(path);
	if (link) {
		if (method === 'POST') playitLinks.add(link[1]);
		if (method === 'DELETE') playitLinks.delete(link[1]);
		return json(200, { supported: true, ...(playitLinks.has(link[1]) ? { status: 'waiting', claim_url: 'https://playit.gg/claim/0123456789' } : { status: 'off' }) });
	}

	if (path === '/api/instances') {
		if (method === 'GET') return json(200, STATE.instances.filter((i) => accessOn(user.username, i)).map(visible));
		const r = create(body);
		return r.error ?? json(201, visible(r.inst));
	}
	if (path === '/api/minecraft/ports/suggest' && method === 'GET') {
		return json(200, { port: suggestPort(new Set(STATE.instances.flatMap((i) => i.ports.map((p: any) => p.port)))) });
	}
	if (path === '/api/minecraft/modpacks/preview' && method === 'POST') {
		return json(200, {
			confirm: mockSeal(`modpack:${body.id}`, [String(body.id), '1.0.0']),
			token: `mock-${body.id}`, format: body.source === 'curseforge' ? 'curseforge' : 'modrinth', name: String(body.id), version: '1.0.0', software: 'fabric', mc_version: '1.21.1', loader_version: '0.16.9', files: 5, size: 61_000_000, client_only: 3, mods: MOCK_PACK_MODS, server_pack: body.source === 'curseforge',
			recommended_ram_mb: 6144, ignored: ['ops.json'], warnings: [],
			manual: body.source === 'curseforge' ? [{ name: 'Mod de ejemplo', file: 'ejemplo-1.0.jar', url: 'https://www.curseforge.com/minecraft/mc-mods/ejemplo' }] : [],
			scripts: [{ path: 'start.sh', size: 64, text: '#!/bin/sh\njava -Xmx4G -jar server.jar nogui\n', truncated: false }]
		});
	}
	if (path === '/api/minecraft/modpacks/install' && method === 'POST') {
		const packId = String(body.token ?? '').replace(/^mock-/, '');
		const stale = checkMockSeal({ fail } as never, `modpack:${packId}`, body.confirm, [packId, '1.0.0']);
		if (stale) return stale;
		const r = create({ ...body, template: 'minecraft-java', variables: { ...(body.variables ?? {}), software: 'fabric', mc_version: '1.21.1' } });
		if (r.inst) r.inst.mockLeftOut = MOCK_PACK_MODS.filter((m) => m.group === 'client').map(({ name, file, why }) => ({ name, file, why }));
		return r.error ?? json(202, { instance: visible(r.inst), task: { id: 'mock-task', kind: 'modpack.install', state: 'running' } });
	}

	if ((m0 = /^\/api\/minecraft\/plans\/([a-z0-9]+)\/create$/.exec(path)) && method === 'POST') {
		const plan = getDraft(m0[1]);
		if (!plan) return fail(404, 'not_found', 'ese borrador ya no existe: vuelve a pedirlo');
		if (body.eula_accepted !== true) return fail(400, 'invalid_request', 'hay que aceptar el EULA de Minecraft', 'eula_accepted');
		const r = create({
			name: body.name, template: 'minecraft-java', ports: { game: body.port ?? 25565 }, limits: { ram_mb: 0 }, tags: [plan.kind],
			variables: { software: plan.software, mc_version: plan.mc_version, eula_accepted: true, ram_mb: body.ram_mb ?? plan.ram_mb, max_players: plan.max_players, difficulty: plan.difficulty, gamemode: plan.gamemode }
		});
		if (r.error) return r.error;
		const ids = planItemIds(plan, Array.isArray(body.items) ? body.items : undefined);
		if (ids.length) setTimeout(() => plantContent(r.inst, ids), 6000);
		return json(202, { instance: visible(r.inst), task: ids.length ? { id: 'mock-plan', kind: 'minecraft.plan', state: 'running' } : null });
	}

	const m = /^\/api\/instances\/([a-z0-9]+)(?:\/(\w+))?$/.exec(path);
	if (m) {
		const inst = find(m[1]);
		if (!inst) return fail(404, 'not_found', 'esa instancia no existe');
		const sub = m[2];
		if (!sub && method === 'GET') return json(200, visible(inst));
		if (!sub && method === 'PATCH') {
			if ((body.ports || body.limits || body.variables) && inst.state !== 'stopped') return fail(409, 'conflict', 'apaga la instancia antes de cambiar puertos, límites o variables');
			if (body.name !== undefined && !String(body.name).trim()) return fail(400, 'invalid_request', 'el nombre es obligatorio', 'name');
			if (body.ports) inst.ports = inst.ports.map((p: any) => ({ ...p, port: body.ports[p.key] ?? p.port }));
			if (body.limits) inst.limits = { ...body.limits };
			if (body.name) inst.name = body.name.trim();
			if (body.tags) inst.tags = body.tags;
			if (body.timezone !== undefined) inst.timezone = body.timezone;
			if (body.variables) inst.variables = { ...inst.variables, ...body.variables };
			setInst(inst.id, {});
			return json(200, visible(inst));
		}
		if (!sub && method === 'DELETE') {
			if (inst.state !== 'stopped') return fail(409, 'conflict', 'apaga la instancia antes de borrarla');
			STATE.instances = STATE.instances.filter((i) => i.id !== inst.id);
			return json(204);
		}
		if (sub === 'metrics') return json(200, { range: url.searchParams.get('range') ?? '24h', step_s: { '1h': 60, '7d': 3600 }[url.searchParams.get('range') ?? '24h'] ?? 900, points: series(url.searchParams.get('range') ?? '24h') });
		if (sub === 'install' && method === 'POST') {
			setInst(inst.id, { install: { status: 'pending', step: 'En cola', error: '' } });
			installFlow(inst.id);
			return json(202, visible(inst));
		}
		if (sub === 'sleep' && method === 'POST') {
			setInst(inst.id, { state: 'stopped', asleep: true, metrics: null, players: [] });
			return json(202, visible(inst));
		}
		if (['start', 'stop', 'restart', 'kill'].includes(sub ?? '') && method === 'POST') {
			const gone = { metrics: null, players: [] as string[] };
			const up = { metrics: { cpu: 30, ram_mb: 1500, ram_max_mb: inst.limits.ram_mb || 4096, players: 0, players_max: 20 } };
			if (sub === 'start') {
				if (inst.install.status !== 'ready') return fail(409, 'conflict', 'la instalación aún no terminó');
				if (inst.state !== 'stopped' && inst.state !== 'crashed') return fail(409, 'conflict', 'ya está en marcha');
				const held = mockLoanStop(ctx, inst.id);
				if (held) return held;
				const waits = mockSyncStart(ctx, inst.id);
				if (waits) return waits;
				later(inst.id, 2500, { state: 'running', ...up });
				setInst(inst.id, { state: 'starting', asleep: false, last_error: '', exit_code: null });
			} else if (sub === 'stop') {
				if (inst.state !== 'running' && inst.state !== 'starting') return fail(409, 'conflict', 'no está en marcha');
				later(inst.id, 1800, { state: 'stopped', ...gone });
				setInst(inst.id, { state: 'stopping' });
			} else if (sub === 'restart') {
				if (inst.state !== 'running') return fail(409, 'conflict', 'solo se puede reiniciar si está en marcha');
				setInst(inst.id, { state: 'stopping' });
				setTimeout(() => { setInst(inst.id, { state: 'starting', ...gone }); later(inst.id, 2500, { state: 'running', ...up }); }, 1800);
			} else {
				if (inst.state === 'stopped' || inst.state === 'crashed') return fail(409, 'conflict', 'no está en marcha');
				setInst(inst.id, { state: 'stopped', ...gone });
			}
			return json(202, visible(inst));
		}
	}
	return fail(404, 'not_found', 'ruta desconocida');
}

type Handler = ((ev: any) => void) | null;
/** WebSocket falso con el protocolo de docs/API.md. */
export class MockWebSocket {
	readyState = 0;
	onopen: Handler = null;
	onmessage: Handler = null;
	onclose: Handler = null;
	onerror: Handler = null;
	private timers: ReturnType<typeof setTimeout>[] = [];
	private loop?: ReturnType<typeof setInterval>;
	private id: string;
	private hook = (m: unknown) => this.push(m);

	constructor(url: string) {
		this.id = /\/instances\/([^/]+)\/console/.exec(url)?.[1] ?? '';
		this.timers.push(setTimeout(() => this.start(), 350));
	}
	private push(m: unknown) {
		if (this.readyState === 1) this.onmessage?.({ data: JSON.stringify(m) });
	}
	private start() {
		const inst = find(this.id);
		if (!inst) {
			this.readyState = 3;
			this.onclose?.({ code: 4404 });
			return;
		}
		this.readyState = 1;
		this.onopen?.({});
		this.push({ type: 'state', state: inst.state });
		if (inst.state === 'crashed') {
			// Cada línea lleva la hora de su propia marca de tiempo (antes todas decían la hora actual y las horas no cuadraban).
			const clock = (at: number) => new Date(at).toTimeString().slice(0, 8);
			const lines: [string, string][] = [['Starting minecraft server version 1.21.4', 'info'], ['java.lang.OutOfMemoryError: Java heap space', 'error'], ['El proceso terminó con código 137', 'error'], ['Colmena: la instancia cayó por falta de memoria', 'system']];
			lines.forEach(([text, level], k) => {
				const at = Date.now() - (4 - k) * 1000;
				const stamped = level === 'info' || text.startsWith('El proceso') ? `[${clock(at)} ${level === 'info' ? 'INFO' : 'ERROR'}]: ${text}` : text;
				this.push({ type: 'line', ts: at, level, text: stamped });
			});
		} else if (inst.state !== 'stopped') {
			for (let k = 60; k > 0; k--) {
				const at = Date.now() - k * 4000;
				this.push({ type: 'line', ts: at, ...genLine(at) });
			}
		}
		if (inst.metrics) this.push({ type: 'metrics', ...inst.metrics });
		const set = STATE.hooks.get(this.id) ?? new Set();
		STATE.hooks.set(this.id, set);
		set.add(this.hook);
		// Para ver el aviso en vivo: a los 12 s llega una solicitud nueva a la portería.
		this.timers.push(setTimeout(() => arriveRequest(inst, emit), 12_000));
		this.loop = setInterval(() => {
			if (find(this.id)?.state === 'running' && Math.random() < 0.8) this.push({ type: 'line', ts: Date.now(), ...genLine() });
		}, 1300);
	}
	send(raw: string) {
		const msg = JSON.parse(raw);
		if (msg.type !== 'command') return;
		const inst = find(this.id);
		if (inst?.state !== 'running') return this.push({ type: 'error', code: 'conflict', message: 'la instancia no está encendida' });
		this.push({ type: 'line', ts: Date.now(), level: 'command', text: msg.text });
		this.timers.push(setTimeout(() => this.push({ type: 'line', ts: Date.now(), level: 'info', text: `[${new Date().toTimeString().slice(0, 8)} INFO]: Comando «${msg.text}» ejecutado (maqueta)` }), 200));
	}
	close() {
		if (this.readyState === 3) return;
		this.readyState = 3;
		this.timers.forEach(clearTimeout);
		clearInterval(this.loop);
		STATE.hooks.get(this.id)?.delete(this.hook);
		this.onclose?.({ code: 1000 });
	}
}
