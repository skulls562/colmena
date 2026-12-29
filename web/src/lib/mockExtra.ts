/**
 * Parte de la maqueta (VITE_MOCK=1) con las rutas de cuenta, administración, archivos, copias y tareas programadas.
 * Mismas formas y reglas que docs/API.md, con datos inventados y en memoria. No entra en la compilación normal.
 */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { parseCron } from './cron';
import { normalize, parent, baseName, validPath } from './paths';
import { nextRuns } from './weekGrid';

export interface Ctx {
	path: string;
	method: string;
	body: any;
	/** La petición llevó cuerpo (la API exige JSON en `DELETE /api/users/{id}/totp`). */
	hasBody?: boolean;
	url: URL;
	user: { username: string; role: string; can_modify?: boolean };
	inst: (id: string) => any | undefined;
	emit: (id: string, m: unknown) => void;
	json: (status: number, body?: unknown) => Response;
	fail: (status: number, code: string, message: string, field?: string) => Response;
}

const iso = (t = Date.now()) => new Date(t).toISOString();
const RANK: Record<string, number> = { viewer: 0, operator: 1, admin: 2 };
const rid = (n = 10) => Array.from({ length: n }, () => 'abcdefghijklmnopqrstuvwxyz0123456789'[Math.floor(Math.random() * 36)]).join('');
const OTP_CODE = '123456';
/** El mismo mensaje que da el servidor cuando falta el permiso de archivos. */
export const NO_MODIFY = 'tu cuenta no tiene permiso para instalar contenido ni cambiar archivos; un administrador puede dártelo en «Usuarios»';
export const MOCK_SETUP_CODE = 'K7QM-2XPD-RT5A';
export const MOCK_OTP_CODE = OTP_CODE;
/** Contraseña de quien actúa en la maqueta cuando no se conoce (cuentas de ejemplo o tras recargar la página). */
export const MOCK_PASSWORD = 'colmena-ejemplo-2026';
/** Intentos fallidos de la prueba de identidad antes del 429, y espera de la maqueta (la real es de minutos). */
export const MOCK_PROOF_FAILS = 5;
export const MOCK_RETRY_S = 20;

/* ---------- Usuarios ---------- */
interface MUser { id: string; username: string; role: string; created_at: string; totp: boolean; recovery: number; password: string; modify?: boolean; inherited?: boolean; permissions?: { default: string[]; servers: Record<string, string[]> }; profile?: Record<string, unknown> }
let users: MUser[] = [];
let invites: any[] = [];
export function ensureUsers(admin: string): MUser[] {
	if (!admin) return users;
	if (!users.some((u) => u.username === admin)) {
		users = [
			{ id: 'u7k2m9x4qa', username: admin, role: 'admin', created_at: iso(Date.now() - 9e8), totp: false, recovery: 0, password: '' },
			{ id: 'u3d8f1h6nb', username: 'ana', role: 'operator', created_at: iso(Date.now() - 5e8), totp: true, recovery: 8, password: '', modify: true, inherited: true },
			{ id: 'u9c4v2j7rt', username: 'leo', role: 'viewer', created_at: iso(Date.now() - 2e8), totp: false, recovery: 0, password: '' }
		];
	}
	return users;
}
export function findUser(name: string) {
	return users.find((u) => u.username === name.toLowerCase());
}
let securityRoles: string[] = [];
let requireConfinement = false;
let updateCheck = true;
let serversDir = '';
const FOLDERS: Record<string, string[]> = { '': ['C:\\', 'D:\\'], 'C:': ['Juegos', 'Users', 'Windows'], 'D:': ['Fotos', 'Servidores'], 'D:\\Servidores': ['creativo'] };
function badFolder(dir: string): string {
	if (!dir) return '';
	if (/^(\\\\|\/\/)/.test(dir) || !/^[A-Za-z]:[\\/]/.test(dir)) return 'escribe una ruta completa de este equipo, como D:\\Servidores';
	if (/^[A-Za-z]:[\\/]*$/.test(dir)) return 'es la raíz del disco; elige una carpeta dentro';
	return /^[a-z]:[\\/]windows/i.test(dir) ? 'es una carpeta de Windows o de los programas; elige otra' : '';
}
const ALL_CAPS = ['view', 'power', 'console', 'files', 'backups', 'players'];
/** Áreas de esa cuenta en un servidor de la maqueta. */
export function capsOn(name: string, instanceId: string): string[] {
	const u = findUser(name);
	if (!u || u.role === 'admin' || !u.permissions) return [...ALL_CAPS];
	return u.permissions.servers[instanceId] ?? u.permissions.default;
}
export function userView(u: MUser) {
	return {
		id: u.id, username: u.username, role: u.role, created_at: u.created_at, profile: u.profile,
		can_modify: u.role === 'admin' || (u.role === 'operator' && !!u.modify), can_modify_inherited: !!u.inherited,
		...(u.role === 'admin' && users.some((x) => x.inherited) ? { modify_inherited_users: users.filter((x) => x.inherited).map((x) => x.username) } : {}),
		totp: { enabled: u.totp, required: securityRoles.includes(u.role), recovery_codes_left: u.recovery },
		permissions: (u.role !== 'admin' && u.permissions) || { default: [...ALL_CAPS], servers: {} }
	};
}
export const totpBlocked = (u: { username: string }) => {
	const m = findUser(u.username);
	return !!m && securityRoles.includes(m.role) && !m.totp;
};

const AUDIT: any[] = [];
let auditId = 40;
export function audit(user: string, action: string, target = '', detail = '', ok = true, ip = '127.0.0.1') {
	AUDIT.unshift({ id: ++auditId, ts: Date.now(), user, ip, action, target, detail, ok });
}
function seedAudit() {
	if (AUDIT.length) return;
	const rows: [string, string, string, string, boolean][] = [
		['login', '', '', '', true], ['instance.start', 'k3f9x2m7qa', '', '', true], ['instance.command', 'k3f9x2m7qa', 'say hola a todos', '', true],
		['files.write', 'k3f9x2m7qa', 'server.properties', '', true], ['backup.create', 'k3f9x2m7qa', 'Antes del parche', '', true],
		['login', '', '', '', false], ['user.create', 'u9c4v2j7rt', 'leo (viewer)', '', true], ['schedule.create', 'k3f9x2m7qa', 'Reinicio nocturno', '', true],
		['instance.stop', 'p8d2n5w1zt', '', '', true], ['files.delete', 'k3f9x2m7qa', 'mods/viejo.jar', '', true], ['backup.restore', 'k3f9x2m7qa', 'Antes del parche', '', false],
		['webhook.create', 'w5m1c7v3bn', 'Discord', '', true], ['backup.end', 'k3f9x2m7qa', 'no hay espacio en el disco de copias', '', false]
	];
	rows.forEach(([a, t, d, , ok], i) => {
		AUDIT.push({ id: 40 - i, ts: Date.now() - (i + 1) * 47 * 60_000, user: i === 12 ? '(colmena)' : ['admin', 'admin', 'ana', 'admin', 'ana', 'desconocido'][i % 6], ip: i === 12 ? '' : i % 3 ? '127.0.0.1' : '192.168.1.24', action: a, target: t, detail: d, ok });
	});
}

/* ---------- Webhooks y seguridad ---------- */
const WEBHOOKS: any[] = [{ id: 'w5m1c7v3bn', name: 'Discord del servidor', host: 'discord.com', allow_private: false, created_at: iso(Date.now() - 4e8) }];

/* ---------- Archivos ---------- */
interface Node { type: 'file' | 'dir'; size: number; modified: number; content?: string }
const FS = new Map<string, Map<string, Node>>();
const TRASH = new Map<string, any[]>();
const TRASH_NODES = new Map<string, Map<string, Node>>();
const logText = (kb: number) => {
	const lines: string[] = [];
	let n = 0;
	while (n < kb * 1024) {
		// La hora crece con cada línea (3 s entre una y otra, desde las 06:00). Antes volvía a 12:00 cada hora y el registro quedaba desordenado.
		const sec = 6 * 3600 + lines.length * 3;
		const hms = [Math.floor(sec / 3600) % 24, Math.floor(sec / 60) % 60, sec % 60].map((x) => String(x).padStart(2, '0')).join(':');
		const l = `[${hms} INFO]: Línea ${lines.length + 1} del registro de ejemplo del servidor\n`;
		lines.push(l);
		n += l.length;
	}
	return lines.join('');
};
const PROPS = `#Minecraft server properties
motd=Un servidor de Colmena
max-players=20
online-mode=true
server-port=25565
rcon.password=s3cr3t-rcon-2026
enable-rcon=true
difficulty=normal
gamemode=survival
view-distance=10
`;
function tree(id: string): Map<string, Node> {
	let t = FS.get(id);
	if (t) return t;
	t = new Map<string, Node>();
	const d = (p: string) => t!.set(p, { type: 'dir', size: 0, modified: Date.now() - 3e8 });
	const f = (p: string, size: number, content?: string, age = 1e8) => t!.set(p, { type: 'file', size: content !== undefined ? content.length : size, modified: Date.now() - age, content });
	['.', 'mods', 'logs', 'world', 'world/region', 'config', 'plugins', 'datos viejos'].forEach(d);
	f('server.properties', 0, PROPS, 3e6);
	f('eula.txt', 0, 'eula=true\n', 8e8);
	f('ops.json', 0, '[]\n', 7e8);
	f('config/paper.yml', 0, 'settings:\n  max-auto-save-chunks-per-tick: 24\n  velocity-support:\n    enabled: false\n', 4e7);
	f('logs/latest.log', 0, logText(610), 6e4);
	f('logs/2026-12-20-1.log.gz', 184_320, undefined, 3e8);
	f('mods/sodium-0.6.jar', 1_523_712, undefined, 5e8);
	f('mods/lithium-0.14.jar', 812_544, undefined, 5e8);
	f('world/level.dat', 4_812, undefined, 1e6);
	f('world/region/r.0.0.mca', 8_388_608, undefined, 2e6);
	f('world/region/r.0.1.mca', 4_194_304, undefined, 2e6);
	f('plugins/EssentialsX.jar', 2_740_224, undefined, 6e8);
	f('datos viejos/notas.txt', 0, 'Pendientes de la temporada pasada.\n', 9e8);
	FS.set(id, t);
	return t;
}
const kids = (t: Map<string, Node>, dir: string) => [...t.keys()].filter((k) => k !== '.' && parent(k) === dir);
const subtree = (t: Map<string, Node>, p: string) => [...t.keys()].filter((k) => k === p || k.startsWith(`${p}/`));
const entry = (p: string, n: Node) => ({ name: baseName(p), path: p, type: n.type, size: n.size, modified_at: iso(n.modified) });
const SECRET_RE = /^(rcon\.password)=.*$/gm;

/* ---------- Tareas ---------- */
const TASKS = new Map<string, any[]>();
export const tasksOf = (id: string) => TASKS.get(id) ?? (TASKS.set(id, []), TASKS.get(id)!);
const TIMERS = new Map<string, ReturnType<typeof setInterval>>();
export function startTask(c: Ctx, id: string, kind: string, o: { ref?: string; total: number; steps: string[]; onDone?: () => void; message?: string; failAt?: number; error?: string }) {
	const task = { id: rid(), kind, status: 'running', step: o.steps[0], done: 0, total: o.total, message: '', error: '', ref: o.ref ?? '', user: c.user.username, created_at: iso(), finished_at: null as string | null };
	tasksOf(id).unshift(task);
	if (tasksOf(id).length > 20) tasksOf(id).length = 20;
	const ticks = 14;
	let n = 0;
	const send = () => c.emit(id, { type: 'task', task: { ...task } });
	send();
	const timer = setInterval(() => {
		if (task.status !== 'running') return clearInterval(timer);
		n++;
		task.done = Math.min(o.total, Math.round((o.total * n) / ticks));
		task.step = o.steps[Math.min(o.steps.length - 1, Math.floor((n / ticks) * o.steps.length))];
		if (o.failAt && n >= o.failAt) {
			task.status = 'failed';
			task.error = o.error ?? 'falló';
			task.finished_at = iso();
		} else if (n >= ticks) {
			task.status = 'done';
			task.message = o.message ?? '';
			task.finished_at = iso();
			o.onDone?.();
		}
		send();
		if (task.status !== 'running') clearInterval(timer);
	}, 300);
	TIMERS.set(task.id, timer);
	return task;
}

/* ---------- Copias ---------- */
const CLOUD: { email: string; key: string; copies: any[] } = { email: '', key: '', copies: [] };
export const connectMockDrive = (email: string) => (CLOUD.email = email);
const BACKUPS = new Map<string, any[]>();
const BSET = new Map<string, any>();
function backupsOf(id: string) {
	let b = BACKUPS.get(id);
	if (!b) {
		const mk = (n: string, reason: string, hoursAgo: number, size: number, extra: any = {}) => ({
			id: rid(), name: n, status: 'ready', reason, format: 'tar.zst', hot: true, pinned: false, size, content_size: size * 3, files: 120 + size % 90, sha256: 'ab12' + rid(20),
			warnings: [], error: '', user: reason === 'scheduled' ? '' : 'admin', created_at: iso(Date.now() - hoursAgo * 3.6e6), finished_at: iso(Date.now() - hoursAgo * 3.6e6 + 9000), verified: null, ...extra
		});
		b = id === 'k3f9x2m7qa'
			? [
					mk('Antes del parche', 'manual', 30, 734_003_200, { pinned: true, verified: { at: iso(Date.now() - 2e7), ok: true, error: '' } }),
					mk('', 'scheduled', 6, 702_000_000),
					mk('', 'scheduled', 12, 698_000_000, { warnings: ['No se pudo copiar logs/latest.log: archivo bloqueado'], verified: { at: iso(Date.now() - 3e7), ok: false, error: 'la suma de comprobación no coincide' } }),
					mk('Copia previa a restaurar', 'pre_restore', 50, 721_000_000),
					mk('', 'scheduled', 18, 0, { status: 'failed', size: 0, error: 'no hay espacio en el disco de copias: hacen falta 900 MB y quedan 410 MB', files: 0, content_size: 0, sha256: '', finished_at: iso(Date.now() - 18 * 3.6e6 + 4000) })
				]
			: [mk('Primera copia', 'manual', 72, 210_000_000)];
		BACKUPS.set(id, b);
	}
	return b;
}
const bsettings = (id: string) => BSET.get(id) ?? (BSET.set(id, { dir: '', keep: 10, exclude: ['mapas/**', '*.log'], min_free_mb: 1024 }), BSET.get(id));

/* ---------- Tareas programadas ---------- */
const SCHEDULES = new Map<string, any[]>();
const RUNS = new Map<string, any[]>();
export function nextRun(s: any, tz: string): string | null {
	const now = Date.now();
	if (s.trigger.type === 'interval') return iso(now + s.trigger.every_s * 1000 * 0.6);
	if (s.trigger.type !== 'cron') return null;
	const [at] = nextRuns(s.trigger.cron, tz, now, 1);
	return at ? iso(at) : null;
}
function schedulesOf(id: string, tz: string) {
	let s = SCHEDULES.get(id);
	if (!s) {
		const mk = (name: string, trigger: any, steps: any[], extra: any = {}) => {
			const x: any = { id: rid(), name, enabled: true, trigger, steps, retry: { max_attempts: 2, delay_s: 30 }, missed: 'skip', next_run_at: null, running: false, created_at: iso(Date.now() - 6e8), updated_at: iso(Date.now() - 6e8), ...extra };
			x.next_run_at = x.enabled ? nextRun(x, tz) : null;
			return x;
		};
		s = id === 'k3f9x2m7qa'
			? [
					mk('Reinicio nocturno', { type: 'cron', cron: '0 4 * * *' }, [{ action: 'command', command: 'say', args: { text: 'Reinicio en 1 minuto' } }, { action: 'wait', seconds: 60 }, { action: 'backup' }, { action: 'restart' }, { action: 'notify', webhook: 'w5m1c7v3bn', message: '{instance} reiniciado' }]),
					mk('Copia cada 6 horas', { type: 'interval', every_s: 21600 }, [{ action: 'backup' }]),
					mk('Aviso de torneo', { type: 'cron', cron: '30 18 * * 5,6' }, [{ action: 'command', command: 'say', args: { text: 'El torneo empieza en 30 minutos' } }]),
					mk('Limpieza de los domingos', { type: 'cron', cron: '0 11 * * 0' }, [{ action: 'stop' }, { action: 'wait', seconds: 30 }, { action: 'start' }], { enabled: false }),
					mk('Avisar si se cae', { type: 'event', event: 'crashed', cooldown_s: 300 }, [{ action: 'notify', webhook: 'w5m1c7v3bn', message: '{instance} se cayó' }, { action: 'start' }])
				]
			: [];
		SCHEDULES.set(id, s);
		RUNS.set(s[0]?.id ?? '', [
			{ id: 12, cause: 'cron', status: 'failed', step: 2, attempts: 3, error: 'no hay espacio en el disco de copias: hacen falta 900 MB y quedan 410 MB', user: '', started_at: iso(Date.now() - 2e7), finished_at: iso(Date.now() - 2e7 + 130000) },
			{ id: 11, cause: 'cron', status: 'ok', step: 4, attempts: 1, error: '', user: '', started_at: iso(Date.now() - 1.06e8), finished_at: iso(Date.now() - 1.06e8 + 96000) },
			{ id: 10, cause: 'manual', status: 'ok', step: 4, attempts: 1, error: '', user: 'admin', started_at: iso(Date.now() - 2.1e8), finished_at: iso(Date.now() - 2.1e8 + 94000) },
			{ id: 9, cause: 'missed', status: 'skipped', step: 0, attempts: 0, error: '', user: '', started_at: iso(Date.now() - 3.2e8), finished_at: iso(Date.now() - 3.2e8) }
		]);
	}
	return s;
}
function validateSchedule(c: Ctx, b: any, tpl: any, partial: boolean): Response | null {
	if (!partial || b.name !== undefined) if (!String(b.name ?? '').trim()) return c.fail(400, 'invalid_request', 'el nombre es obligatorio', 'name');
	const tr = b.trigger;
	if (tr) {
		if (tr.type === 'cron' && !parseCron(String(tr.cron ?? ''))) return c.fail(400, 'invalid_request', 'no es una expresión cron válida: escribe 5 campos, por ejemplo «0 4 * * *»', 'trigger.cron');
		if (tr.type === 'interval' && !(tr.every_s >= 60 && tr.every_s <= 2592000)) return c.fail(400, 'invalid_request', 'el intervalo debe estar entre 60 s y 30 días', 'trigger.every_s');
		if (tr.type === 'event' && !tpl.events.includes(tr.event)) return c.fail(400, 'invalid_request', 'la plantilla no tiene ese suceso', 'trigger.event');
	} else if (!partial) return c.fail(400, 'invalid_request', 'falta el disparador', 'trigger');
	if (b.steps) {
		if (!b.steps.length || b.steps.length > 20) return c.fail(400, 'invalid_request', 'una tarea lleva de 1 a 20 pasos', 'steps');
		for (const s of b.steps) {
			if (s.action === 'command' && !tpl.commands.some((x: any) => x.key === s.command)) return c.fail(400, 'invalid_request', 'la plantilla no permite ese comando en tareas programadas', 'steps.command');
			if (s.action === 'notify' && !WEBHOOKS.some((w) => w.id === s.webhook)) return c.fail(400, 'invalid_request', 'ese aviso no existe', 'steps.webhook');
			if (s.action === 'wait' && !(s.seconds >= 1 && s.seconds <= 3600)) return c.fail(400, 'invalid_request', 'la espera va de 1 a 3600 segundos', 'steps.seconds');
		}
	} else if (!partial) return c.fail(400, 'invalid_request', 'faltan los pasos', 'steps');
	return null;
}

/* ---------- Enrutador ---------- */
const COMMANDS = [
	{ key: 'say', label: 'Hablar en el chat', description: '', params: [{ key: 'text', label: 'Mensaje', description: '', type: 'string', default: null, required: true, max: 200 }] },
	{ key: 'save', label: 'Guardar el mundo', description: '', params: [] }
];
export const MOCK_COMMANDS = COMMANDS;
export const MOCK_EVENTS = ['ready', 'stopped', 'crashed', 'console', 'player_join', 'player_leave'];

/* ---------- Prueba de identidad de quien actúa (docs/API.md) ---------- */
let proofFails = 0;
let blockedUntil = 0;
export function resetProofLimiter() {
	proofFails = 0;
	blockedUntil = 0;
}
const RECOVERY_RE = /^[a-z0-9]{5}-?[a-z0-9]{5}$/i;
/** Mismas reglas que el servidor: contraseña de quien actúa y, si su cuenta tiene verificación, un código; 5 fallos seguidos dan 429. */
function checkProof(c: Ctx, actor: MUser, target: string, action: string): Response | null {
	const now = Date.now();
	if (proofFails >= MOCK_PROOF_FAILS) {
		if (now < blockedUntil) {
			const wait = Math.ceil((blockedUntil - now) / 1000);
			return new Response(JSON.stringify({ error: { code: 'too_many_requests', message: `demasiados intentos; espera ${Math.ceil(wait / 60)} minutos` } }), {
				status: 429,
				headers: { 'Content-Type': 'application/json', 'Retry-After': String(wait) }
			});
		}
		resetProofLimiter();
	}
	const bad = (field: string, message: string) => {
		if (++proofFails >= MOCK_PROOF_FAILS) blockedUntil = now + MOCK_RETRY_S * 1000;
		audit(actor.username, action, target, 'falta la contraseña o el código de quien actúa, o son incorrectos', false);
		return c.fail(400, 'invalid_request', message, field);
	};
	const { admin_password: pw, admin_code: code } = c.body ?? {};
	if (typeof pw !== 'string' || pw !== (actor.password || MOCK_PASSWORD)) return bad('admin_password', 'la contraseña no es correcta');
	if (actor.totp) {
		if (typeof code !== 'string' || !code.trim()) return bad('admin_code', 'escribe el código de tu aplicación de verificación');
		if (code.replace(/\s+/g, '') !== OTP_CODE && !RECOVERY_RE.test(code.trim())) return bad('admin_code', 'el código no es válido o ya se usó');
	}
	proofFails = 0;
	return null;
}

export function handleExtra(c: Ctx, templates: any[]): Response | null {
	const { path, method, body, url, user } = c;
	const rank = RANK[user.role] ?? 0;
	const forbid = (min: string, what: string) => (rank < RANK[min] ? c.fail(403, 'forbidden', `tu rol no puede ${what}`) : null);
	const forbidModify = (what: string) => forbid('operator', what) ?? (user.can_modify ? null : c.fail(403, 'forbidden', NO_MODIFY));
	let m: RegExpExecArray | null;

	/* cuenta */
	if (path.startsWith('/api/me/')) {
		const me = findUser(user.username);
		if (!me) return c.fail(404, 'not_found', 'no existe');
		// Clave pública de ejemplo de la RFC 8291: el navegador se suscribe con ella, pero nadie le manda nada.
		if (path === '/api/me/push' && method === 'GET') return c.json(200, { public_key: 'BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8' });
		if (path.startsWith('/api/me/push')) return c.json(204);
		if (path === '/api/me/profile') {
			me.profile = { display_name: '', accent: '', lang: '', home: '', avatar: 0, ...me.profile, ...body };
			return c.json(200, userView(me));
		}
		const badPw = () => (!body.password || body.password === 'mal' ? c.fail(400, 'invalid_request', 'la contraseña no es correcta', 'password') : null);
		if (path === '/api/me/password') {
			if (body.password === 'mal') return c.fail(409, 'conflict', 'la contraseña actual no es correcta', 'password');
			if (!body.password) return c.fail(400, 'invalid_request', 'escribe tu contraseña actual', 'password');
			if (String(body.new_password ?? '').length < 10 || String(body.new_password).length > 128) return c.fail(400, 'invalid_request', 'la contraseña nueva debe tener entre 10 y 128 caracteres', 'new_password');
			if (me.totp && body.code !== OTP_CODE) return c.fail(400, 'invalid_request', 'el código no es válido', 'code');
			audit(user.username, 'account.password');
			return c.json(204);
		}
		if (path === '/api/me/totp') {
			const bad = badPw();
			if (bad) return bad;
			if (me.totp) return c.fail(409, 'conflict', 'la verificación en dos pasos ya está activa');
			return c.json(200, { secret: 'JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP', otpauth_url: `otpauth://totp/Colmena:${me.username}?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=Colmena&algorithm=SHA1&digits=6&period=30` });
		}
		const codes = () => Array.from({ length: 10 }, () => `${rid(5)}-${rid(5)}`);
		if (path === '/api/me/totp/confirm') {
			if (body.code !== OTP_CODE) return c.fail(400, 'invalid_request', 'el código no es válido o ya se usó', 'code');
			me.totp = true;
			me.recovery = 10;
			audit(user.username, 'account.totp.enable');
			return c.json(200, { recovery_codes: codes() });
		}
		if (path === '/api/me/totp/disable' || path === '/api/me/totp/recovery-codes') {
			const bad = badPw();
			if (bad) return bad;
			if (!me.totp) return c.fail(409, 'conflict', 'la verificación en dos pasos no está activa');
			if (body.code !== OTP_CODE) return c.fail(400, 'invalid_request', 'el código no es válido o ya se usó', 'code');
			if (path.endsWith('disable')) {
				if (securityRoles.includes(me.role)) return c.fail(409, 'conflict', 'tu rol exige la verificación en dos pasos');
				me.totp = false;
				me.recovery = 0;
				audit(user.username, 'account.totp.disable');
				return c.json(204);
			}
			me.recovery = 10;
			return c.json(200, { recovery_codes: codes() });
		}
	}

	/* invitaciones de cuenta (en la maqueta solo el lado del administrador) */
	if (path === '/api/invites' || path.startsWith('/api/invites/')) {
		const f = forbid('admin', 'gestionar usuarios');
		if (f) return f;
		if (method === 'DELETE') {
			invites = invites.filter((v) => v.id !== path.split('/').pop());
			return c.json(204);
		}
		if (method === 'GET') return c.json(200, invites.map(({ token: _, ...v }) => v));
		const denied = checkProof(c, findUser(user.username)!, '', 'invite.create');
		if (denied) return denied;
		const v = { id: rid(), token: rid(12) + rid(12), label: String(body.label ?? ''), role: body.role, can_modify: body.can_modify === true, permissions: body.permissions ?? { default: [...ALL_CAPS], servers: {} }, created_at: iso(), expires_at: iso(Date.now() + (body.hours || 72) * 3_600_000) };
		invites.push(v);
		return c.json(201, v);
	}

	/* administración */
	if (path === '/api/users') {
		const f = forbid('admin', 'gestionar usuarios');
		if (f) return f;
		if (method === 'GET') return c.json(200, users.map(userView));
		// Un administrador o un operador nuevo ejecuta programas en el equipo: piden la prueba de quien actúa.
		if (body.role === 'admin' || body.role === 'operator' || body.permissions) {
			const denied = checkProof(c, findUser(user.username)!, String(body.username ?? '').trim().toLowerCase(), 'user.create');
			if (denied) return denied;
		}
		if (!/^[a-z0-9._-]{3,32}$/i.test(body.username ?? '')) return c.fail(400, 'invalid_request', 'el usuario debe tener entre 3 y 32 caracteres (letras, números, punto, guion y guion bajo)', 'username');
		if (String(body.password ?? '').length < 10) return c.fail(400, 'invalid_request', 'la contraseña debe tener entre 10 y 128 caracteres', 'password');
		if (!(body.role in RANK)) return c.fail(400, 'invalid_request', 'el rol no existe', 'role');
		if (body.can_modify && body.role !== 'operator') return c.fail(400, 'invalid_request', 'el permiso de instalar y cambiar archivos solo se elige para un operador', 'can_modify');
		if (findUser(body.username)) return c.fail(409, 'conflict', 'ese usuario ya existe', 'username');
		const nu = { id: rid(), username: body.username.toLowerCase(), role: body.role, created_at: iso(), totp: false, recovery: 0, password: String(body.password), modify: body.can_modify === true, permissions: body.permissions };
		users.push(nu);
		audit(user.username, 'user.create', nu.id, `${nu.username} (${nu.role})`);
		return c.json(201, userView(nu));
	}
	if ((m = /^\/api\/users\/([a-z0-9]+)(\/totp)?$/.exec(path))) {
		const f = forbid('admin', 'gestionar usuarios');
		if (f) return f;
		const u = users.find((x) => x.id === m![1]);
		if (!u) return c.fail(404, 'not_found', 'ese usuario no existe');
		const admins = users.filter((x) => x.role === 'admin');
		if (m[2]) {
			if (!c.hasBody) return c.fail(415, 'unsupported_media_type', 'envía JSON con Content-Type: application/json');
			const denied = checkProof(c, findUser(user.username)!, u.username, 'user.totp.reset');
			if (denied) return denied;
			u.totp = false;
			u.recovery = 0;
			audit(user.username, 'user.totp.reset', u.id, u.username);
			return c.json(204);
		}
		if (method === 'PATCH') {
			if (body.password !== undefined && u.username === user.username) return c.fail(409, 'conflict', 'para tu propia cuenta usa las opciones de «mi cuenta», que piden tu contraseña');
			if (body.role !== undefined || body.password !== undefined || body.can_modify !== undefined || body.permissions !== undefined) {
				const denied = checkProof(c, findUser(user.username)!, u.username, 'user.update');
				if (denied) return denied;
			}
			if (body.role !== undefined) {
				if (!(body.role in RANK)) return c.fail(400, 'invalid_request', 'el rol no existe', 'role');
				if (u.role === 'admin' && body.role !== 'admin' && admins.length === 1) return c.fail(409, 'conflict', 'no se puede degradar al último administrador', 'role');
				if (u.role !== body.role) ((u.modify = false), (u.inherited = false));
				u.role = body.role;
			}
			if (body.can_modify !== undefined) {
				if (u.role !== 'operator') return c.fail(400, 'invalid_request', 'el permiso de instalar y cambiar archivos solo se elige para un operador', 'can_modify');
				u.modify = body.can_modify === true;
				u.inherited = false;
			}
			if (body.password !== undefined && String(body.password).length < 10) return c.fail(400, 'invalid_request', 'la contraseña debe tener entre 10 y 128 caracteres', 'password');
			if (body.password !== undefined) u.password = String(body.password);
			if (body.permissions !== undefined) u.permissions = body.permissions;
			audit(user.username, 'user.update', u.id, u.username);
			return c.json(200, userView(u));
		}
		if (method === 'DELETE') {
			const denied = checkProof(c, findUser(user.username)!, u.username, 'user.delete');
			if (denied) return denied;
			if (u.role === 'admin' && admins.length === 1) return c.fail(409, 'conflict', 'no se puede borrar al último administrador');
			if (u.username === user.username) return c.fail(409, 'conflict', 'no puedes borrar tu propia cuenta');
			users = users.filter((x) => x !== u);
			audit(user.username, 'user.delete', u.id, u.username);
			return c.json(204);
		}
	}
	if (path === '/api/audit') {
		const f = forbid('admin', 'ver la auditoría');
		if (f) return f;
		seedAudit();
		return c.json(200, AUDIT.slice(0, Math.max(1, Math.min(500, Number(url.searchParams.get('limit')) || 100))));
	}
	if (path === '/api/webhooks') {
		const f = forbid('admin', 'gestionar avisos');
		if (f) return f;
		if (method === 'GET') return c.json(200, WEBHOOKS);
		if (!String(body.name ?? '').trim()) return c.fail(400, 'invalid_request', 'el nombre es obligatorio', 'name');
		let host = '';
		try {
			const u = new URL(String(body.url));
			if (u.protocol !== 'https:') throw new Error();
			host = u.host;
		} catch {
			return c.fail(400, 'invalid_request', 'la dirección debe ser https', 'url');
		}
		const w = { id: rid(), name: body.name.trim(), host, allow_private: !!body.allow_private, created_at: iso() };
		WEBHOOKS.push(w);
		audit(user.username, 'webhook.create', w.id, w.name);
		return c.json(201, w);
	}
	if ((m = /^\/api\/webhooks\/([a-z0-9]+)$/.exec(path))) {
		const f = forbid('admin', 'gestionar avisos');
		if (f) return f;
		const i = WEBHOOKS.findIndex((w) => w.id === m![1]);
		if (i < 0) return c.fail(404, 'not_found', 'ese aviso no existe');
		const used = [...SCHEDULES.values()].flat().some((s) => s.steps.some((x: any) => x.webhook === m![1]));
		if (used) return c.fail(409, 'conflict', 'una tarea programada usa ese aviso');
		WEBHOOKS.splice(i, 1);
		return c.json(204);
	}
	if (path === '/api/settings/security') {
		const f = forbid('admin', 'cambiar la seguridad');
		if (f) return f;
		if (method === 'PUT') {
			const roles: string[] = body.totp_required_roles ?? [];
			const me = findUser(user.username);
			if (me && roles.includes(me.role) && !me.totp) return c.fail(409, 'conflict', 'activa primero tu verificación en dos pasos: el cambio también te afecta a ti');
			// Quitar roles de la lista pide la prueba de quien actúa.
			const strict: boolean = body.require_confinement ?? requireConfinement;
			if (securityRoles.some((r) => !roles.includes(r)) || (requireConfinement && !strict)) {
				const denied = checkProof(c, me!, 'settings.security', 'settings.security');
				if (denied) return denied;
			}
			securityRoles = roles;
			requireConfinement = strict;
			audit(user.username, 'settings.security', '', roles.join(','));
		}
		return c.json(200, { totp_required_roles: securityRoles, require_confinement: requireConfinement, confinement: { level: 'full' } });
	}
	if (path === '/api/settings/folders') {
		const f = forbid('admin', 'elegir carpetas');
		if (f) return f;
		if (method === 'PUT') {
			const dir = String(body.dir ?? '').trim();
			const bad = badFolder(dir);
			if (bad) return c.fail(400, 'invalid_request', bad, 'dir');
			serversDir = dir;
			audit(user.username, 'settings.folders', '', dir);
		}
		return c.json(200, { supported: true, can_open: true, dir: serversDir || 'C:\\Colmena\\instances', custom: !!serversDir });
	}
	if (path === '/api/folders') {
		const f = forbid('admin', 'ver las carpetas');
		if (f) return f;
		const at = (url.searchParams.get('path') ?? '').replace(/\\+$/, '');
		const names = FOLDERS[at];
		if (!names) return c.json(200, { path: at, parent: at.includes('\\') ? at.slice(0, at.lastIndexOf('\\')) : '', folders: [] });
		const join = (n: string) => (at ? `${at}\\${n}` : n);
		const full = at && !at.includes('\\') ? `${at}\\` : at;
		return c.json(200, { path: full, parent: at.includes('\\') ? `${at.slice(0, at.indexOf('\\'))}\\` : '', folders: names.map((name) => ({ name, path: join(name) })) });
	}
	if (path === '/api/textures' || path === '/api/settings/textures') return c.json(200, { state: 'off' });
	if (path === '/api/settings/updates/apply') {
		const f = forbid('admin', 'actualizar Colmena');
		if (f) return f;
		const denied = checkProof(c, findUser(user.username)!, '', 'update.apply');
		if (denied) return denied;
		audit(user.username, 'update.apply', '0.2.0', 'actualizar Colmena desde el panel');
		return c.json(200, { check: updateCheck, current: '0.1.0', latest: '', failed: false, installed: '0.2.0' });
	}
	if (path === '/api/settings/updates') {
		const f = forbid('admin', 'ver las versiones nuevas');
		if (f) return f;
		if (method === 'PUT') {
			updateCheck = !!body.check;
			audit(user.username, 'settings.updates', '', `avisar de versiones nuevas: ${updateCheck ? 'sí' : 'no'}`);
		}
		const news = { latest: '0.2.0', url: 'https://github.com/skulls562/colmena/releases/tag/v0.2.0', command: 'sudo /usr/local/bin/colmena update' };
		const ask = url.searchParams.get('ask');
		const tell = ask === 'now' || (ask !== 'no' && updateCheck);
		return c.json(200, { check: updateCheck, current: '0.1.0', latest: '', failed: false, ...(tell ? news : {}) });
	}

	/* copias en la nube */
	if (path.startsWith('/api/cloud')) {
		if (user.role !== 'admin') return c.fail(403, 'forbidden', 'tu rol no permite hacer esto');
		const view = () => c.json(200, { google: true, drive: CLOUD.email ? 'ok' : 'off', email: CLOUD.email, key: CLOUD.key ? 'ready' : 'none' });
		if (path === '/api/cloud') return view();
		if (path === '/api/cloud/drive') return (CLOUD.email = ''), view();
		if (path.startsWith('/api/cloud/key')) {
			if (!body.admin_password) return c.fail(400, 'invalid_request', 'la contraseña no es correcta', 'admin_password');
			if (method === 'PUT') return (CLOUD.key = String(body.key)), view();
			CLOUD.key ||= 'ABCDE-FGHIJ-KLMNO-PQRST-UVWXY-Z';
			return c.json(200, { key: CLOUD.key });
		}
		if (path === '/api/cloud/backups') return c.json(200, CLOUD.copies);
		const source = CLOUD.copies[0];
		const target = source ? c.inst(source.server) : undefined;
		if (!target) return c.fail(404, 'not_found', 'esa copia no está en la nube');
		return c.json(202, { instance: target.id, task: startTask(c, target.id, 'backup_recover', { total: source.size, steps: ['Bajando de Google Drive'] }) });
	}

	/* instancias */
	const im = /^\/api\/instances\/([a-z0-9]+)\/(.+)$/.exec(path);
	if (!im) return null;
	const id = im[1];
	const rest = im[2];
	const inst = c.inst(id);
	if (!inst) return c.fail(404, 'not_found', 'esa instancia no existe');
	const tpl = templates.find((t) => t.id === inst.template.id) ?? templates[0];
	const restoring = tasksOf(id).some((t) => t.kind === 'backup_restore' && t.status === 'running');
	const locked = () => (restoring ? c.fail(409, 'conflict', 'se está restaurando una copia de seguridad') : null);
	const secrets = (inst.secrets_set ?? []).length > 0 || tpl.variables?.some((v: any) => v.type === 'secret');
	const t = tree(id);
	const need = (p: string, isDir?: boolean) => {
		const bad = validPath(p);
		const n = normalize(p);
		if (bad && p !== '.') return c.fail(400, 'invalid_request', bad === 'internal' ? 'esa carpeta es interna de Colmena' : 'la ruta no es válida', 'path');
		if (isDir !== undefined && !t.has(n)) return c.fail(404, 'not_found', 'esa ruta no existe', 'path');
		return null;
	};
	const qp = normalize(url.searchParams.get('path') ?? '.');

	if (rest === 'files' && method === 'GET') {
		if (!t.has(qp) || t.get(qp)!.type !== 'dir') return c.fail(404, 'not_found', 'esa carpeta no existe', 'path');
		return c.json(200, { path: qp, truncated: false, entries: kids(t, qp).map((k) => entry(k, t.get(k)!)) });
	}
	if (rest === 'files' && method === 'DELETE') {
		const f = forbidModify('borrar archivos') ?? locked();
		if (f) return f;
		if (qp === '.' || !t.has(qp)) return c.fail(404, 'not_found', 'esa ruta no existe', 'path');
		const tn = TRASH_NODES.get(id) ?? new Map<string, Node>();
		TRASH_NODES.set(id, tn);
		const item = { id: rid(), path: qp, type: t.get(qp)!.type, size: t.get(qp)!.size, deleted_at: iso(), deleted_by: user.username };
		for (const k of subtree(t, qp)) {
			tn.set(`${item.id}:${k}`, t.get(k)!);
			t.delete(k);
		}
		TRASH.set(id, [item, ...(TRASH.get(id) ?? [])]);
		audit(user.username, 'files.delete', id, qp);
		return c.json(200, item);
	}
	if (rest === 'files/content') {
		if (method === 'GET') {
			const n = t.get(qp);
			if (!n || n.type !== 'file') return c.fail(404, 'not_found', 'ese archivo no existe', 'path');
			if (n.content === undefined) return c.fail(415, 'not_text', 'ese archivo no es texto: descárgalo');
			if (n.size > 2 * 1024 * 1024) return c.fail(413, 'too_large', 'el archivo pesa más de 2 MiB: descárgalo');
			const viewer = user.role === 'viewer';
			// Un lector no abre la configuración de plugins ni `config/`: puede tener claves.
			if (viewer && /^(plugins|config)\/.+\.(ya?ml|toml|json|properties|conf|cfg|ini)$/i.test(qp)) return c.fail(403, 'forbidden', 'los archivos de esta instancia pueden tener claves; solo un operador puede abrirlos así');
			const content = viewer ? n.content.replace(SECRET_RE, '$1=***') : n.content;
			return c.json(200, { path: qp, content, sha256: viewer ? '' : `sha-${n.modified}`, size: n.size, modified_at: iso(n.modified), redacted: viewer && content !== n.content });
		}
		const f = forbidModify('cambiar archivos') ?? locked();
		if (f) return f;
		const p = normalize(String(body.path ?? ''));
		const bad = need(p);
		if (bad) return bad;
		const n = t.get(p);
		if (n && body.sha256 && body.sha256 !== `sha-${n.modified}`) return c.fail(409, 'conflict', 'alguien cambió el archivo mientras lo editabas: recárgalo para no pisar sus cambios', 'sha256');
		const node: Node = { type: 'file', size: String(body.content).length, modified: Date.now(), content: String(body.content) };
		t.set(p, node);
		audit(user.username, 'files.write', id, p);
		return c.json(200, entry(p, node));
	}
	if (rest === 'files/download') {
		if (secrets && user.role === 'viewer') return c.fail(403, 'forbidden', 'esta instancia guarda claves: pídele la descarga a un operador');
		return c.json(200, {});
	}
	if (rest === 'files/mkdir' && method === 'POST') {
		const f = forbidModify('crear carpetas') ?? locked();
		if (f) return f;
		const p = normalize(String(body.path ?? ''));
		const bad = need(p);
		if (bad) return bad;
		if (t.has(p)) return c.fail(409, 'conflict', 'ya existe algo con ese nombre', 'path');
		for (let q = p; q !== '.'; q = parent(q)) if (!t.has(q)) t.set(q, { type: 'dir', size: 0, modified: Date.now() });
		return c.json(201, entry(p, t.get(p)!));
	}
	if (rest === 'files/move' && method === 'POST') {
		const f = forbidModify('mover archivos') ?? locked();
		if (f) return f;
		const from = normalize(body.from ?? '');
		const to = normalize(body.to ?? '');
		const bad = need(to) ?? need(from, true);
		if (bad) return bad;
		if (t.has(to) && !(body.overwrite && t.get(to)!.type === 'file')) return c.fail(409, 'conflict', 'ya existe algo con ese nombre', 'overwrite');
		if (!t.has(parent(to))) return c.fail(404, 'not_found', 'la carpeta de destino no existe', 'to');
		for (const k of subtree(t, from)) {
			const dest = to + k.slice(from.length);
			t.set(dest, t.get(k)!);
			t.delete(k);
		}
		audit(user.username, 'files.move', id, `${from} → ${to}`);
		return c.json(200, entry(to, t.get(to)!));
	}
	if (rest === 'files/copy' && method === 'POST') {
		const f = forbidModify('copiar archivos') ?? locked();
		if (f) return f;
		const from = normalize(body.from ?? '');
		const to = normalize(body.to ?? '');
		const bad = need(to) ?? need(from, true);
		if (bad) return bad;
		if (t.has(to)) return c.fail(409, 'conflict', 'el destino ya existe', 'to');
		if (tasksOf(id).some((x) => x.status === 'running')) return c.fail(409, 'conflict', 'ya hay otra tarea en marcha');
		const total = subtree(t, from).reduce((s, k) => s + t.get(k)!.size, 0) || 1024;
		return c.json(202, startTask(c, id, 'file.copy', { total, steps: ['Copiando'], onDone: () => subtree(t, from).forEach((k) => t.set(to + k.slice(from.length), { ...t.get(k)! })) }));
	}
	if (rest === 'files/compress' && method === 'POST') {
		const f = forbidModify('comprimir archivos') ?? locked();
		if (f) return f;
		const to = normalize(body.to ?? '');
		if (!/\.(zip|tar\.gz|tar\.zst)$/i.test(to)) return c.fail(400, 'invalid_request', 'el destino debe terminar en .zip, .tar.gz o .tar.zst', 'to');
		if (t.has(to)) return c.fail(409, 'conflict', 'el destino ya existe', 'to');
		if (tasksOf(id).some((x) => x.status === 'running')) return c.fail(409, 'conflict', 'ya hay otra tarea en marcha');
		const total = (body.paths as string[]).reduce((s, p) => s + subtree(t, normalize(p)).reduce((a, k) => a + t.get(k)!.size, 0), 0) || 4096;
		return c.json(202, startTask(c, id, 'file.compress', { total, steps: ['Comprimiendo'], onDone: () => t.set(to, { type: 'file', size: Math.round(total / 3), modified: Date.now() }) }));
	}
	if (rest === 'files/extract' && method === 'POST') {
		const f = forbidModify('extraer archivos') ?? locked();
		if (f) return f;
		const p = normalize(body.path ?? '');
		if (!t.has(p)) return c.fail(404, 'not_found', 'ese archivo no existe', 'path');
		const to = normalize(body.to ?? parent(p));
		if (tasksOf(id).some((x) => x.status === 'running')) return c.fail(409, 'conflict', 'ya hay otra tarea en marcha');
		return c.json(202, startTask(c, id, 'file.extract', { total: t.get(p)!.size * 3 || 9000, steps: ['Comprobando', 'Extrayendo'], onDone: () => t.set(`${to === '.' ? '' : `${to}/`}${baseName(p).replace(/\.[^.]+$/, '')}`.replace(/^\//, ''), { type: 'dir', size: 0, modified: Date.now() }) }));
	}
	if (rest === 'files/fetch' && method === 'POST') {
		const f = forbidModify('descargar desde una URL') ?? locked();
		if (f) return f;
		if (body.allow_private && user.role !== 'admin') return c.fail(403, 'forbidden', 'solo un administrador puede usar direcciones de la red local', 'allow_private');
		let u: URL;
		try {
			u = new URL(String(body.url));
			if (!/^https?:$/.test(u.protocol)) throw new Error();
		} catch {
			return c.fail(400, 'invalid_request', 'la dirección debe empezar por http:// o https://', 'url');
		}
		if (/^(localhost|127\.|10\.|192\.168\.)/.test(u.hostname) && !body.allow_private) return c.fail(400, 'invalid_request', 'esa dirección es de este equipo o de la red local', 'url');
		const to = normalize(body.to ?? '');
		const bad = need(to);
		if (bad) return bad;
		if (t.has(to) && !body.overwrite) return c.fail(409, 'conflict', 'ya existe un archivo con ese nombre', 'overwrite');
		if (tasksOf(id).some((x) => x.status === 'running')) return c.fail(409, 'conflict', 'ya hay otra tarea en marcha');
		return c.json(202, startTask(c, id, 'file.fetch', { total: 12_582_912, steps: ['Descargando'], onDone: () => t.set(to, { type: 'file', size: 12_582_912, modified: Date.now() }) }));
	}
	if (rest === 'trash' && method === 'GET') return c.json(200, TRASH.get(id) ?? []);
	if (rest === 'trash' && method === 'DELETE') {
		const f = forbid('admin', 'vaciar la papelera') ?? locked();
		if (f) return f;
		if (tasksOf(id).some((x) => x.status === 'running')) return c.fail(409, 'conflict', 'ya hay otra tarea en marcha');
		return c.json(202, startTask(c, id, 'file.empty_trash', { total: 2048, steps: ['Borrando'], onDone: () => TRASH.set(id, []) }));
	}
	if ((m = /^trash\/([a-z0-9]+)\/restore$/.exec(rest)) && method === 'POST') {
		const f = forbidModify('restaurar de la papelera') ?? locked();
		if (f) return f;
		const item = (TRASH.get(id) ?? []).find((x) => x.id === m![1]);
		if (!item) return c.fail(404, 'not_found', 'ese elemento ya no está en la papelera');
		if (t.has(item.path)) return c.fail(409, 'conflict', 'ya hay algo en el sitio original: muévelo o cámbiale el nombre primero');
		const tn = TRASH_NODES.get(id)!;
		for (const [k, n] of [...tn]) if (k.startsWith(`${item.id}:`)) (t.set(k.slice(item.id.length + 1), n), tn.delete(k));
		TRASH.set(id, (TRASH.get(id) ?? []).filter((x) => x !== item));
		return c.json(200, entry(item.path, t.get(item.path)!));
	}

	/* carpeta */
	if (rest === 'folder/open' && method === 'POST') return forbid('admin', 'abrir la carpeta') ?? c.json(204);
	if (rest === 'folder/move' && method === 'POST') {
		const f = forbid('admin', 'mover el servidor') ?? locked();
		if (f) return f;
		if (inst.state !== 'stopped') return c.fail(409, 'conflict', 'apaga el servidor antes de moverlo de carpeta');
		const dir = String(body.dir ?? '').trim();
		const bad = badFolder(dir);
		if (bad) return c.fail(400, 'invalid_request', bad, 'dir');
		return c.json(202, startTask(c, id, 'instance.move', { total: 734_003_200, steps: ['Copiando', 'Comprobando la copia'], onDone: () => (inst.dir = dir || `${serversDir || 'C:\\Colmena\\instances'}\\${id}`) }));
	}

	/* tareas */
	if (rest === 'tasks' && method === 'GET') return c.json(200, tasksOf(id));
	if ((m = /^tasks\/([a-z0-9]+)(\/cancel)?$/.exec(rest))) {
		const task = tasksOf(id).find((x) => x.id === m![1]);
		if (!task) return c.fail(404, 'not_found', 'esa tarea ya no está en la lista');
		if (!m[2]) return c.json(200, task);
		const f = forbid(task.kind === 'backup_restore' ? 'admin' : 'operator', task.kind === 'backup_restore' ? 'cancelar una restauración' : 'cancelar tareas');
		if (f) return f;
		if (task.status === 'running') {
			task.status = 'canceled';
			task.finished_at = iso();
			c.emit(id, { type: 'task', task: { ...task } });
		}
		return c.json(204);
	}

	/* copias */
	if (rest === 'cloud') return c.json(200, { ready: !!(CLOUD.email && CLOUD.key), backups: CLOUD.copies.filter((x) => x.server === id) });
	let up: RegExpExecArray | null;
	if ((up = /^backups\/([a-z0-9]+)\/upload$/.exec(rest))) {
		const b = backupsOf(id).find((x) => x.id === up![1]);
		if (!b) return c.fail(404, 'not_found', 'esa copia no existe');
		return c.json(202, startTask(c, id, 'backup_upload', {
			ref: b.id, total: b.size, steps: ['Subiendo a Google Drive'],
			onDone: () => CLOUD.copies.unshift({ id: b.id, server: id, label: String(inst.name).toLowerCase(), created_at: b.created_at, size: b.size })
		}));
	}
	if (/^cloud\/[a-z0-9]+\/fetch$/.test(rest)) return c.json(202, startTask(c, id, 'backup_fetch', { total: 1000, steps: ['Bajando de Google Drive'] }));
	if (rest === 'backups' && method === 'GET') return c.json(200, backupsOf(id));
	if (rest === 'backups' && method === 'POST') {
		const f = forbid('operator', 'crear copias') ?? locked();
		if (f) return f;
		if (tasksOf(id).some((x) => x.status === 'running')) return c.fail(409, 'conflict', 'ya hay otra tarea en marcha');
		const set = bsettings(id);
		if (set.min_free_mb > 20000) return c.fail(507, 'no_space', `no hay espacio en el disco de copias: hacen falta 900 MB y quedan 410 MB`);
		const b: any = { id: rid(), name: String(body.name ?? '').trim(), status: 'running', reason: 'manual', format: 'tar.zst', hot: inst.state === 'running', pinned: !!body.pinned, size: 0, content_size: 0, files: 0, sha256: '', warnings: [], error: '', user: user.username, created_at: iso(), finished_at: null, verified: null };
		backupsOf(id).unshift(b);
		audit(user.username, 'backup.create', id, b.name);
		return c.json(202, startTask(c, id, 'backup', {
			ref: b.id, total: 734_003_200, steps: ['Guardando el mundo', 'Copiando', 'Comprimiendo'], message: '',
			onDone: () => Object.assign(b, { status: 'ready', size: 731_000_000, content_size: 2_100_000_000, files: 188, sha256: `cd34${rid(20)}`, finished_at: iso() })
		}));
	}
	if (rest === 'backups/settings') {
		const f = forbid('admin', 'ver los ajustes de las copias');
		if (f) return f;
		if (method === 'PUT') {
			const s = bsettings(id);
			if (body.keep !== undefined && (body.keep < 0 || body.keep > 1000)) return c.fail(400, 'invalid_request', 'las copias que se conservan van de 0 a 1000', 'keep');
			if (body.dir && /^(\\\\|\/\/)/.test(body.dir)) return c.fail(400, 'invalid_request', 'no se admiten rutas de red', 'dir');
			Object.assign(s, body);
			audit(user.username, 'backup.settings', id);
		}
		return c.json(200, bsettings(id));
	}
	if ((m = /^backups\/([a-z0-9]+)(?:\/(verify|restore|download))?$/.exec(rest))) {
		const b = backupsOf(id).find((x) => x.id === m![1]);
		if (!b) return c.fail(404, 'not_found', 'esa copia no existe');
		const act = m[2];
		if (!act && method === 'GET') return c.json(200, b);
		if (!act && method === 'PATCH') {
			const f = forbid('operator', 'cambiar copias');
			if (f) return f;
			if (body.pinned === false && b.pinned && rank < 2) return c.fail(403, 'forbidden', 'solo un administrador puede quitar la marca de fijada');
			if (body.name !== undefined) b.name = String(body.name).trim();
			if (body.pinned !== undefined) b.pinned = !!body.pinned;
			return c.json(200, b);
		}
		if (!act && method === 'DELETE') {
			const f = forbid('admin', 'borrar copias');
			if (f) return f;
			BACKUPS.set(id, backupsOf(id).filter((x) => x !== b));
			audit(user.username, 'backup.delete', id, b.name);
			return c.json(204);
		}
		if (act === 'download') return c.json(200, {});
		if (act === 'verify' && method === 'POST') {
			const f = forbid('operator', 'verificar copias');
			if (f) return f;
			if (tasksOf(id).some((x) => x.status === 'running')) return c.fail(409, 'conflict', 'ya hay otra tarea en marcha');
			return c.json(202, startTask(c, id, 'backup_verify', { ref: b.id, total: b.size, steps: ['Comprobando'], onDone: () => (b.verified = { at: iso(), ok: true, error: '' }) }));
		}
		if (act === 'restore' && method === 'POST') {
			const f = forbid('admin', 'restaurar copias');
			if (f) return f;
			if (b.status !== 'ready') return c.fail(409, 'conflict', 'esa copia no está terminada');
			if (tasksOf(id).some((x) => x.status === 'running')) return c.fail(409, 'conflict', 'ya hay otra tarea en marcha');
			audit(user.username, 'backup.restore', id, b.name);
			if (inst.state === 'running') {
				inst.state = 'stopping';
				c.emit(id, { type: 'state', state: 'stopping' });
			}
			return c.json(202, startTask(c, id, 'backup_restore', {
				ref: b.id, total: b.content_size || 1e9, steps: ['Comprobando la copia', 'Extrayendo aparte', 'Apagando la instancia', 'Copia previa de lo que hay', 'Cambiando los archivos'], message: '',
				onDone: () => {
					backupsOf(id).unshift({ ...b, id: rid(), name: 'Antes de restaurar', reason: 'pre_restore', pinned: false, verified: null, created_at: iso() });
					Object.assign(inst, { state: body.start_after ? 'starting' : 'stopped', metrics: null, players: [] });
					c.emit(id, { type: 'state', state: inst.state });
					if (body.start_after) setTimeout(() => (Object.assign(inst, { state: 'running', metrics: { cpu: 20, ram_mb: 1400, ram_max_mb: 4096, players: 0, players_max: 20 } }), c.emit(id, { type: 'state', state: 'running' })), 2200);
				}
			}));
		}
	}

	/* programador */
	const tz = inst.timezone ?? 'America/Bogota';
	if (rest === 'schedules') {
		const list = schedulesOf(id, tz);
		if (method === 'GET') return c.json(200, list);
		const f = forbid('admin', 'crear tareas programadas');
		if (f) return f;
		if (list.length >= 50) return c.fail(409, 'conflict', 'una instancia admite hasta 50 tareas programadas');
		const bad = validateSchedule(c, body, tpl, false);
		if (bad) return bad;
		const s: any = { id: rid(), name: body.name.trim(), enabled: body.enabled !== false, trigger: body.trigger, steps: body.steps, retry: body.retry ?? { max_attempts: 1, delay_s: 30 }, missed: body.missed ?? 'skip', next_run_at: null, running: false, created_at: iso(), updated_at: iso() };
		s.next_run_at = s.enabled ? nextRun(s, tz) : null;
		list.push(s);
		audit(user.username, 'schedule.create', id, s.name);
		return c.json(201, s);
	}
	if ((m = /^schedules\/([a-z0-9]+)(?:\/(run|runs))?$/.exec(rest))) {
		const list = schedulesOf(id, tz);
		const s = list.find((x) => x.id === m![1]);
		if (!s) return c.fail(404, 'not_found', 'esa tarea no existe');
		const sub = m[2];
		if (!sub && method === 'GET') return c.json(200, s);
		if (sub === 'runs') return c.json(200, RUNS.get(s.id) ?? []);
		if (sub === 'run') {
			const f = forbid('operator', 'ejecutar tareas');
			if (f) return f;
			if (s.running) return c.fail(409, 'conflict', 'esa tarea ya se está ejecutando');
			const run: any = { id: (RUNS.get(s.id)?.[0]?.id ?? 0) + 1, cause: 'manual', status: 'running', step: 0, attempts: 1, error: '', user: user.username, started_at: iso(), finished_at: null };
			RUNS.set(s.id, [run, ...(RUNS.get(s.id) ?? [])].slice(0, 50));
			s.running = true;
			setTimeout(() => ((run.status = 'ok'), (run.step = s.steps.length - 1), (run.finished_at = iso()), (s.running = false)), 2500);
			audit(user.username, 'schedule.run', id, s.name);
			return c.json(202, run);
		}
		if (method === 'PATCH') {
			const f = forbid('admin', 'cambiar tareas programadas');
			if (f) return f;
			const bad = validateSchedule(c, body, tpl, true);
			if (bad) return bad;
			Object.assign(s, body, { updated_at: iso() });
			if (body.name) s.name = body.name.trim();
			s.next_run_at = s.enabled ? nextRun(s, tz) : null;
			audit(user.username, 'schedule.update', id, s.name);
			return c.json(200, s);
		}
		if (method === 'DELETE') {
			const f = forbid('admin', 'borrar tareas programadas');
			if (f) return f;
			SCHEDULES.set(id, list.filter((x) => x !== s));
			audit(user.username, 'schedule.delete', id, s.name);
			return c.json(204);
		}
	}
	return null;
}

/* ---------- Subida y descarga simuladas ---------- */
export function mockUploadInto(id: string, dir: string, files: { name: string; size: number }[], overwrite: boolean) {
	const t = tree(id);
	const clash = files.find((f) => t.has(normalize(`${dir}/${f.name}`)));
	if (clash && !overwrite) return { status: 409, body: { error: { code: 'conflict', message: `«${clash.name}» ya existe en esta carpeta`, field: 'overwrite' } } };
	const out = files.map((f) => {
		const p = normalize(`${dir}/${f.name}`);
		const node: Node = { type: 'file', size: f.size, modified: Date.now() };
		t.set(p, node);
		return entry(p, node);
	});
	return { status: 201, body: out };
}
