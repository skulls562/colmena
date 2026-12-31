/**
 * Maqueta de Minecraft (VITE_MOCK=1): mismas rutas y formas que docs/MINECRAFT-UI.md, datos inventados y en memoria.
 * Está aparte de mock.ts para no engordarlo; solo se carga con la maqueta.
 */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { NO_MODIFY, type Ctx } from '../mockExtra';
import { auditContent } from './compat';
import { ActionError, availability, catalogEntry, CATALOG as ACTIONS, describe, prepare } from './catalog';
import { handleAccess } from './mockAccess';
import { handleUpdates } from './mockUpdates';
import { checkMockSeal, mockSearchLimit, mockSeal } from './mockSeal';
import { layoutDefaults } from './mockPrefs';
import { CATALOG, restartKeys } from './properties';
import { CURSEFORGE_MODPACKS, HITS, MODPACKS, SOFTWARE, SOURCES, versionsFor } from './mockData';
import { handlePlans } from './mockPlanner';
import type { ContentItem, McActionPrefs, McAutoRestart, McFix, McIncident, McPlayers, McPreflightItem } from './types';
/** La clave de CurseForge de la maqueta: solo si hay o no; nunca el texto. */
let curseKey = false;
/** Una muestra de la lista de objetos que en el servidor sale de los archivos de idioma de la versión. */
const MOCK_ITEMS = {
	state: 'ready',
	version: '1.21.4',
	items: (
		[
			['bread', 'Pan', 'Bread'],
			['cooked_beef', 'Filete cocinado', 'Steak'],
			['torch', 'Antorcha', 'Torch'],
			['oak_log', 'Tronco de roble', 'Oak Log'],
			['cobblestone', 'Roca', 'Cobblestone'],
			['iron_ingot', 'Lingote de hierro', 'Iron Ingot'],
			['iron_pickaxe', 'Pico de hierro', 'Iron Pickaxe'],
			['diamond', 'Diamante', 'Diamond'],
			['diamond_sword', 'Espada de diamante', 'Diamond Sword'],
			['shield', 'Escudo', 'Shield'],
			['white_bed', 'Cama blanca', 'White Bed'],
			['elytra', 'Élitros', 'Elytra']
		] as const
	).map(([id, es, en]) => ({ id: `minecraft:${id}`, es, en }))
};

export function resetCurseforgeMock() {
	curseKey = false;
}

const iso = (t = Date.now()) => new Date(t).toISOString();
const rid = (n = 8) => Array.from({ length: n }, () => 'abcdefghijklmnopqrstuvwxyz0123456789'[Math.floor(Math.random() * 36)]).join('');
const NAMES = ['Marina_77', 'Tomas', 'LuciaPixel', 'Carlitos', 'Nerea', 'Dani_Ender', 'Rosa'];

interface Store {
	props: Record<string, string>;
	content: ContentItem[];
	players: McPlayers;
	prefs: McActionPrefs;
	dismissed: Set<string>;
	autorestart: McAutoRestart;
	worldSeed: string;
	resets: number;
}
const stores = new Map<string, Store>();

const sw = (inst: any): string => String(inst.variables?.software ?? 'paper');
const mcv = (inst: any): string => String(inst.variables?.mc_version ?? '1.21.4');
const isMod = (s: string) => ['fabric', 'quilt', 'forge', 'neoforge'].includes(s);

function toItem(h: (typeof HITS)[number], installedAt = iso(Date.now() - 5e8)): ContentItem {
	return { id: h.id, source: h.source, name: h.name, kind: h.kind, version: h.latest.version, file: `${h.id}-${h.latest.version}.jar`, loaders: h.loaders, mc_versions: h.mc_versions, side: h.side, dependencies: h.latest.dependencies, installed_at: installedAt };
}
const hit = (id: string) => HITS.find((h) => h.id === id)!;

function seedContent(inst: any): ContentItem[] {
	const s = sw(inst);
	if (inst.id === 'k3f9x2m7qa') {
		const a = toItem(hit('essentialsx'));
		const b = toItem(hit('luckperms'));
		const c = toItem(hit('worldedit'));
		const d = { ...toItem(hit('coreprotect')), version: '22.4', file: 'coreprotect-22.4.jar', update_to: '23.0' };
		const e = { ...toItem(hit('worldguard')) };
		const f = { ...toItem(hit('worldedit')), version: '7.3.0', file: 'worldedit-7.3.0-OLD.jar', id: 'worldedit-old' };
		return [a, b, c, d, e, f];
	}
	if (isMod(s)) {
		const items = [toItem(hit('fabric-api')), toItem(hit('lithium')), toItem(hit('ferritecore'))];
		if (inst.id === 'm2s7e1q8lr') items.push(toItem(hit('sodium')), { ...toItem(hit('iris')), dependencies: [dep('sodium', 'Sodium')] });
		return items;
	}
	return s === 'vanilla' ? [] : [toItem(hit('luckperms'))];
}
const dep = (id: string, name: string) => ({ id, name, kind: 'required' as const });

function seedProps(inst: any): Record<string, string> {
	const p = Object.fromEntries(CATALOG.map((c) => [c.key, c.default]));
	return {
		...p,
		motd: String(inst.variables?.motd ?? 'Un servidor de Colmena'),
		'max-players': String(inst.variables?.max_players ?? 20),
		difficulty: String(inst.variables?.difficulty ?? 'normal'),
		gamemode: String(inst.variables?.gamemode ?? 'survival'),
		'online-mode': String(inst.variables?.online_mode ?? true),
		'server-port': String(inst.ports?.[0]?.port ?? 25565),
		'level-seed': '-4172144997902289642',
		'enable-rcon': 'true',
		'rcon.password': '********',
		'rcon.port': '25575',
		'prefer-jni-in-linux': 'true'
	};
}

function store(inst: any): Store {
	let s = stores.get(inst.id);
	if (!s) {
		const online: string[] = Array.isArray(inst.players) ? inst.players : [];
		s = {
			props: seedProps(inst),
			content: seedContent(inst),
			players: {
				online: online.map((name, i) => ({ name, since: iso(Date.now() - (i + 1) * 9 * 60_000) })),
				count: { online: online.length, max: Number(inst.metrics?.players_max ?? 20), source: 'ping', latency_ms: 14 },
				ops: ['Marina_77'],
				op_levels: [{ name: 'Marina_77', level: 4 }],
				whitelist: NAMES.slice(0, 5),
				whitelist_enabled: false,
				banned: [{ name: 'Griefer99', reason: 'Destrozos', at: iso(Date.now() - 9e8) }],
				known: [...NAMES, 'Griefer99', '.Gamer_1'],
				history: history(online),
				offline_mode: inst.id === 'p8d2n5w1zt',
				problems: []
			},
			prefs: layoutDefaults(),
			dismissed: new Set<string>(),
			autorestart: { enabled: false, max: 3, window_s: 1800, attempts: 0, gave_up: false, last_attempt_at: null },
			worldSeed: '-4172144997902289642',
			resets: 0
		};
		stores.set(inst.id, s);
	}
	return s;
}

/** Visitas de ejemplo: los conectados entraron hace poco y el resto, otro día. */
function history(online: string[]): McPlayers['history'] {
	const now = Date.now();
	return NAMES.map((name, i) => {
		const here = online.includes(name);
		const all = [{ joined: iso(now - (i + 1) * 9 * 60_000) }, { joined: iso(now - (30 + i) * 3_600_000), left: iso(now - (28 + i) * 3_600_000), ...(i === 1 ? { ended_by: 'server_stopped' } : {}) }];
		return { name, sessions: here ? all : all.slice(1) };
	});
}

/** Un arreglo propuesto, comprobado con el mismo catálogo que ejecuta las acciones. */
function fix(inst: any, action: string, title: string, detail: string, params: Record<string, string> = {}, code?: string): McFix {
	const e = catalogEntry(action)!;
	const av = availability(e, inst.state);
	const base = { action, ...(code ? { code } : {}), title, detail, params, admin_only: !!e.admin, available: av.ok, ...(av.ok ? {} : { why_not: av.why }) };
	try {
		const p = prepare(action, params);
		return { ...base, command: p.command, danger: p.danger, ...(p.warning ? { warning: p.warning } : {}) };
	} catch {
		return { ...base, danger: !!e.alwaysDanger, needs: e.params.filter((q) => !(q.key in params) && !q.optional).map((q) => q.key) };
	}
}

function incidents(inst: any, s: Store): McIncident[] {
	const ago = (min: number) => iso(Date.now() - min * 60_000);
	const out: McIncident[] = [];
	if (inst.state === 'crashed') {
		out.push(
			{ id: 'a1c3e5f70b21', rule: 'oom', severity: 'bad', title: 'El servidor se quedó sin memoria', detail: 'Java avisó «OutOfMemoryError: Java heap space» y el proceso terminó.', hint: 'Sube la memoria del juego o quita plugins pesados.', params: { what: 'Java heap space' }, count: 1, first_at: ago(12), last_at: ago(12), source: 'log', examples: ['java.lang.OutOfMemoryError: Java heap space'], fixes: [fix(inst, 'set_ram', 'Subir la memoria a 6144 MB', 'Con 4096 MB se agotó. 6144 MB caben en este equipo.', { mb: '6144' }, 'ram_raise'), fix(inst, 'start', 'Encender de nuevo', 'Hazlo después de subir la memoria.', {}, 'start_again')] },
			{ id: '77d0b3a9c4e8', rule: 'plugin_load', severity: 'warn', title: 'Un plugin falló al cargar', detail: 'CoreProtect no pudo abrir su base de datos antes de la caída.', hint: 'Quítalo o actualízalo en Plugins y mods.', params: { file: 'CoreProtect.jar' }, count: 3, first_at: ago(16), last_at: ago(14), source: 'console', examples: ["[12:03:11 ERROR]: Could not load 'plugins/CoreProtect.jar' in folder 'plugins'"], fixes: [] },
			{ id: 'f4120c8d9e33', rule: 'crashed', severity: 'bad', title: 'El servidor se cayó', detail: 'Colmena vio que el proceso terminó sin que nadie lo apagara.', count: 1, first_at: ago(12), last_at: ago(12), source: 'state', examples: [], fixes: [fix(inst, 'start', 'Encender de nuevo', 'Arranca el servidor con los mismos ajustes.', {}, 'start_again')] }
		);
	} else if (inst.state === 'running') {
		out.push({ id: '3b9e6d21a0f5', rule: 'lag', severity: 'warn', title: 'El servidor va con retraso', detail: 'Aparece «Can’t keep up!» con frecuencia: los ticks tardan más de lo normal.', hint: 'Baja la distancia de vista o pre-genera el mundo con Chunky.', count: 12, first_at: ago(40), last_at: ago(2), source: 'console', examples: ["[12:21:40 WARN]: Can't keep up! Is the server overloaded? Running 3120ms or 62 ticks behind"], fixes: [fix(inst, 'view_distance', 'Bajar la distancia de vista a 8', 'Menos chunks por jugador. Se aplica al reiniciar.', { n: '8' }, 'lower_view')] });
		if (s.players.whitelist_enabled && s.players.whitelist.length === 0) out.push({ id: 'c0d1e2f3a4b5', rule: 'whitelist_empty', severity: 'warn', title: 'Nadie puede entrar', detail: 'La lista blanca está encendida y vacía.', hint: 'Añade a alguien o apaga la lista.', count: 1, first_at: ago(3), last_at: ago(3), source: 'state', examples: [], fixes: [fix(inst, 'whitelist_add', 'Añadir a alguien a la lista', '', {}, 'whitelist_add'), fix(inst, 'whitelist_toggle', 'Apagar la lista blanca', 'Entrará cualquiera con la dirección.', { state: 'off' }, 'whitelist_off')] });
	}
	return out.filter((i) => !s.dismissed.has(i.id));
}

function preflight(inst: any, s: Store): McPreflightItem[] {
	const ram = Number(inst.limits?.ram_mb ?? 4096);
	const javaMajor = mcv(inst) >= '1.20.5' ? 21 : 17;
	const port = inst.ports?.[0]?.port ?? 25565;
	const items: McPreflightItem[] = [
		{ id: 'java', state: 'ok', code: 'java.ready_managed', params: { major: String(javaMajor) }, title: `Java ${javaMajor} listo`, detail: 'Colmena lo descargó para este servidor; no toca el Java de tu equipo.' },
		{ id: 'eula', state: 'ok', code: 'eula.ok', title: 'EULA de Mojang aceptado', detail: 'Lo aceptaste al crear el servidor.' },
		{ id: 'port', state: 'ok', code: 'port.free', params: { port: String(port) }, title: `Puerto ${port} libre`, detail: 'Ningún otro programa lo usa.' }
	];
	items.push(ram < 3072 && sw(inst) !== 'vanilla' ? { id: 'ram', state: 'warn', title: 'Memoria justa', detail: `Tienes ${ram} MB para ${s.content.length} extensiones.`, fix: 'Sube la memoria a 3 GB o más en Ajustes.' } : { id: 'ram', state: 'ok', code: 'ram.ok', params: { heap: String(ram), need: String(ram + 512) }, title: 'Memoria suficiente', detail: `${ram} MB asignados.` });
	if (s.content.some((c) => c.side.server === 'unsupported')) items.push({ id: 'client-mods', state: 'bad', title: 'Hay mods solo para cliente', detail: 'Pueden impedir que el servidor arranque.', fix: 'Quítalos en Plugins y mods → Revisión.' });
	items.push(inst.id === 'k3f9x2m7qa' ? { id: 'reach', state: 'warn', title: 'No se comprobó desde fuera', detail: 'Tus amigos de fuera de casa necesitan que el puerto esté abierto o un túnel.', fix: 'Mira Red y túnel.' } : { id: 'reach', state: 'ok', title: 'Dirección alcanzable en tu red', detail: 'Los de casa pueden entrar.' });
	return items;
}

const sizeOf = (inst: any) => (inst.id === 'k3f9x2m7qa' ? 1_840_000_000 : 412_000_000);

export function handleMinecraft(c: Ctx): Response | null {
	const { path, method, body, url } = c;
	let m: RegExpExecArray | null;

	const acc = handleAccess(c, (i) => i.id === 'p8d2n5w1zt');
	if (acc) return acc;
	const plans = handlePlans(c);
	if (plans) return plans;
	if (path === '/api/minecraft/software') return c.json(200, SOFTWARE);
	if (path === '/api/minecraft/versions') {
		const software = url.searchParams.get('software') ?? '';
		if (!SOFTWARE.some((x) => x.id === software)) return c.fail(400, 'invalid_request', 'ese software no existe', 'software');
		return c.json(200, { versions: versionsFor(software), cached_at: iso(Date.now() - 3_600_000), offline: false });
	}
	if (path === '/api/settings/minecraft/curseforge') {
		if (c.user.role !== 'owner') return c.fail(403, 'forbidden', 'solo la dueña del equipo puede guardar la clave de CurseForge');
		if (c.method === 'GET') return c.json(200, { key_set: curseKey });
		if (c.method === 'PUT') {
			const key = String(c.body.key ?? '').trim();
			if (key === '') curseKey = false;
			else {
				if (!/^[\x21-\x7e]{8,400}$/.test(key)) return c.fail(400, 'invalid_request', 'la clave no tiene un formato válido', 'key');
				// Para probar los dos caminos: «rechazada» la rechaza CurseForge; «sinred» no se puede comprobar.
				if (key.includes('rechazada')) return c.fail(400, 'invalid_request', 'CurseForge no aceptó esa clave', 'key');
				curseKey = true;
				return c.json(200, { key_set: true, verified: !key.includes('sinred') });
			}
			return c.json(200, { key_set: curseKey, verified: true });
		}
	}
	if (path === '/api/minecraft/content/sources') return c.json(200, SOURCES.map((s) => (s.id === 'curseforge' ? { ...s, available: true, key_set: curseKey } : s)));
	if (path === '/api/minecraft/content/search') {
		const limited = mockSearchLimit(url.searchParams.get('q') ?? '');
		if (limited) return limited;
		const source = url.searchParams.get('source') ?? 'modrinth';
		if (source === 'curseforge' && !curseKey) return c.fail(409, 'key_missing', 'CurseForge necesita tu propia clave de API; añádela en Administración');
		if (source !== 'modrinth' && source !== 'curseforge') return c.fail(503, 'unavailable', 'esa fuente todavía no está disponible');
		const q = (url.searchParams.get('q') ?? '').toLowerCase();
		const kind = url.searchParams.get('kind') ?? 'plugin';
		const v = url.searchParams.get('mc_version');
		const loader = url.searchParams.get('loader');
		const hits = HITS.filter((h) => h.kind === kind && (!q || `${h.name} ${h.summary}`.toLowerCase().includes(q)) && (!v || h.mc_versions.includes(v)) && (!loader || h.loaders.includes(loader) || (loader === 'paper' && h.loaders.includes('spigot')) || (loader === 'quilt' && h.loaders.includes('fabric')))).sort((a, b) => b.downloads - a.downloads);
		return c.json(200, { hits, total: hits.length });
	}
	if (path === '/api/minecraft/modpacks/search') {
		const limited = mockSearchLimit(url.searchParams.get('q') ?? '');
		if (limited) return limited;
		const source = url.searchParams.get('source') ?? 'modrinth';
		if (source === 'curseforge' && !curseKey) return c.fail(409, 'key_missing', 'CurseForge necesita tu propia clave de API; añádela en Administración');
		const q = (url.searchParams.get('q') ?? '').toLowerCase();
		return c.json(200, { hits: (source === 'curseforge' ? CURSEFORGE_MODPACKS : MODPACKS).filter((p) => !q || `${p.name} ${p.summary}`.toLowerCase().includes(q)) });
	}

	m = /^\/api\/instances\/([a-z0-9]+)\/(minecraft|content)(?:\/(.+))?$/.exec(path);
	if (!m) return null;
	const inst = c.inst(m[1]);
	if (!inst) return c.fail(404, 'not_found', 'esa instancia no existe');
	const s = store(inst);
	const area = m[2];
	const rest = m[3] ?? '';
	const operate = ['operator', 'admin'].includes(c.user.role);
	const denied = () => c.fail(403, 'forbidden', 'tu rol solo puede mirar');

	if (area === 'content') {
		if (rest === '' && method === 'GET') return c.json(200, { items: s.content, undo: null, offline: false, left_out: inst.mockLeftOut ?? [] });
		if (rest === 'audit' && method === 'GET') return c.json(200, { findings: mockAudit(inst) });
		if (!operate) return denied();
		if (!c.user.can_modify) return c.fail(403, 'forbidden', NO_MODIFY);
		if (rest === 'upload' && method === 'POST') {
			const names: string[] = Array.isArray(body.files) ? body.files : [];
			if (!names.length || names.some((n) => !/\.(jar|zip)$/i.test(n))) return c.fail(400, 'invalid_request', 'sube un archivo .jar, o un .zip con varios dentro', 'file');
			const installed: ContentItem[] = [];
			for (const file of names) {
				const name = file.replace(/\.(jar|zip)$/i, '');
				if (/client/i.test(name) && url.searchParams.get('force') !== 'true') return c.fail(409, 'client_only', `«${name}» es solo para el cliente, según su propio archivo: en el servidor no hace nada. Tus jugadores lo instalan en su juego`);
				if (s.content.some((x) => x.file === file) && url.searchParams.get('replace') !== 'true') return c.fail(409, 'conflict', `«${name}» ya está instalado (${file}); confirma que quieres cambiarlo`, 'replace');
				installed.push({ id: name.toLowerCase(), source: 'local' as ContentItem['source'], name, kind: isMod(sw(inst)) ? 'mod' : 'plugin', version: '1.0', file, loaders: [sw(inst)], mc_versions: [mcv(inst)], side: { client: 'optional', server: 'required' }, dependencies: [], installed_at: iso() });
			}
			s.content = [...s.content.filter((x) => !names.includes(x.file)), ...installed];
			return c.json(201, { installed });
		}
		if (rest === 'rollback' && method === 'POST') return c.fail(409, 'conflict', 'no hay nada que deshacer');
		if (rest === '' && method === 'POST') {
			const h = HITS.find((x) => x.id === body.content_id);
			if (!h) return c.fail(404, 'not_found', 'esa extensión no existe en la tienda');
			if (s.content.some((x) => x.id === h.id)) return c.fail(409, 'conflict', `«${h.name}» ya está instalado`);
			const installed: ContentItem[] = [toItem(h, iso())];
			for (const d of h.latest.dependencies.filter((x) => x.kind === 'required')) {
				const dh = HITS.find((x) => x.id === d.id);
				if (dh && !s.content.some((x) => x.id === dh.id)) installed.push(toItem(dh, iso()));
			}
			s.content = [...s.content, ...installed];
			return c.json(201, { installed });
		}
		if ((rest === 'update' || rest === 'update-all') && method === 'POST') {
			const ids: string[] = rest === 'update' && Array.isArray(body.ids) && body.ids.length ? body.ids : s.content.filter((x) => x.update_to).map((x) => x.id);
			const targets = s.content.filter((x) => ids.includes(x.id) && x.update_to);
			const key = `content:${inst.id}`;
			const lines = targets.map((x) => `${x.source}/${x.id}/${x.version}>${x.update_to}`);
			if (body.dry_run) {
				const updates = targets.map((x) => ({ id: x.id, source: x.source, name: x.name, from: x.version, to: x.update_to, channel: 'release' }));
				return c.json(200, { installed: [], dry_run: true, updates, skipped: [], adds: [], confirm: mockSeal(key, lines) });
			}
			const stale = checkMockSeal(c, key, body.confirm, lines);
			if (stale) return stale;
			const done: ContentItem[] = [];
			s.content = s.content.map((x) => {
				if (!ids.includes(x.id) || !x.update_to) return x;
				const n = { ...x, version: x.update_to, file: `${x.id}-${x.update_to}.jar`, update_to: undefined, installed_at: iso() };
				done.push(n);
				return n;
			});
			return c.json(200, { installed: done });
		}
		if (method === 'DELETE' && rest) {
			const id = decodeURIComponent(rest);
			if (!s.content.some((x) => x.id === id)) return c.fail(404, 'not_found', 'no está instalado');
			s.content = s.content.filter((x) => x.id !== id);
			return c.json(204);
		}
	}

	if (area === 'minecraft') {
		const m7 = handleUpdates(c, inst, rest);
		if (m7) return m7;
		if (rest === 'overview') {
			const now = Date.now();
			return c.json(200, {
				world: { name: s.props['level-name'] ?? 'world', size_bytes: sizeOf(inst), seed: s.worldSeed, difficulty: s.props.difficulty, gamemode: s.props.gamemode },
				address: { java: `192.168.1.24:${inst.ports?.[0]?.port ?? 25565}` },
				health: { ram_mb: inst.metrics?.ram_mb ?? 0, ram_max_mb: inst.metrics?.ram_max_mb ?? inst.limits?.ram_mb ?? 4096, ...(inst.state === 'running' ? { tps: Math.round((17.2 + Math.random() * 2.7) * 10) / 10, mspt: Math.round((22 + Math.random() * 20) * 10) / 10 } : {}) },
				last_backup_at: inst.id === 'k3f9x2m7qa' ? iso(now - 3 * 3_600_000) : null,
				preflight: preflight(inst, s),
				software: { id: sw(inst), mc_version: mcv(inst), build: sw(inst) === 'vanilla' ? 'oficial' : sw(inst) === 'paper' ? '#232' : 'estable' }
			});
		}
		if (rest === 'preflight' && method === 'POST') return c.json(200, { preflight: preflight(inst, s) });
		if (rest === 'properties') {
			if (method === 'GET') return c.json(200, { properties: s.props });
			if (!operate) return denied();
			if (method === 'PUT') {
				const next: Record<string, string> = body.properties ?? {};
				for (const [k, v] of Object.entries(next)) if (/[\r\n]/.test(String(v))) return c.fail(400, 'invalid_request', `el valor de ${k} no puede tener saltos de línea`, 'properties');
				const changed = Object.keys(next).filter((k) => s.props[k] !== String(next[k]) && !['server-port', 'server-ip', 'enable-rcon'].includes(k) && !k.startsWith('rcon.'));
				for (const k of changed) s.props[k] = String(next[k]);
				return c.json(200, { properties: s.props, restart_required: inst.state === 'running' ? restartKeys(changed) : [] });
			}
		}
		if (rest === 'players' && method === 'GET') {
			const on = inst.state === 'running' ? s.players.online : [];
			return c.json(200, { ...s.players, online: on, count: { ...s.players.count, online: on.length } });
		}
		if (rest === 'items' && method === 'GET') return c.json(200, MOCK_ITEMS);
		if (rest === 'icon' && method === 'GET') return c.json(404, { error: { code: 'not_found', message: 'sin icono' } });
		if (rest === 'actions' && method === 'GET') return c.json(200, { actions: s.prefs.order.map((id) => describe(catalogEntry(id)!, inst.state)), prefs: s.prefs });
		if (rest === 'actions/preview' && method === 'POST') {
			const r = prep(c, s, body);
			if (r instanceof Response) return r;
			const e = catalogEntry(r.id)!;
			const av = availability(e, inst.state);
			return c.json(200, { action: r.id, command: r.p.command, danger: r.p.danger, ...(r.p.warning ? { warning: r.p.warning } : {}), available: av.ok, ...(av.ok ? {} : { why_not: av.why }), admin_only: !!e.admin });
		}
		if (rest === 'actions/preferences' && method === 'PUT') {
			if (!operate) return denied();
			const ids = new Set(ACTIONS.map((x) => x.id));
			for (const k of ['order', 'pinned', 'hidden'] as const) {
				const list = body[k];
				if (!Array.isArray(list) || list.some((x: unknown) => !ids.has(String(x))) || new Set(list).size !== list.length) return c.fail(400, 'invalid_request', 'solo se admiten acciones del catálogo, sin repetir', k);
			}
			s.prefs = { order: [...body.order, ...ACTIONS.map((x) => x.id).filter((x) => !body.order.includes(x))], pinned: body.pinned, hidden: body.hidden };
			return c.json(200, s.prefs);
		}
		if (rest === 'incidents' && method === 'GET') return c.json(200, { incidents: incidents(inst, s), autorestart: s.autorestart });
		if ((m = /^incidents\/([^/]+)\/dismiss$/.exec(rest)) && method === 'POST') {
			if (!operate) return denied();
			if (!incidents(inst, s).some((i) => i.id === m![1])) return c.fail(404, 'not_found', 'esa alerta ya no está');
			s.dismissed.add(m[1]);
			return c.json(204);
		}
		if (rest === 'autorestart' && method === 'PUT') {
			if (c.user.role !== 'admin') return c.fail(403, 'forbidden', 'solo un administrador cambia el autoencendido');
			if (typeof body.enabled !== 'boolean') return c.fail(400, 'invalid_request', 'indica si se enciende o se apaga', 'enabled');
			s.autorestart = { ...s.autorestart, enabled: body.enabled, attempts: 0, gave_up: false, last_attempt_at: null };
			return c.json(200, s.autorestart);
		}
		if (rest === 'worlds' && method === 'GET') return c.json(200, { worlds: [{ name: s.props['level-name'] ?? 'world', size_bytes: sizeOf(inst), seed: s.worldSeed, active: true, datapacks: s.resets ? [] : ['vanilla', 'file/bundle-extra'] }] });
		if (rest === 'worlds/reset' && method === 'POST') {
			if (!operate) return denied();
			if (inst.state !== 'stopped') return c.fail(409, 'conflict', 'apaga el servidor antes de reiniciar el mundo');
			if (body.name !== (s.props['level-name'] ?? 'world')) return c.fail(400, 'invalid_request', 'escribe el nombre del mundo para confirmar', 'name');
			s.resets++;
			s.worldSeed = String(Math.floor(Math.random() * 1e15));
			return c.json(204);
		}
		if (rest === 'actions/run' && method === 'POST') {
			if (!operate) return denied();
			const r = prep(c, s, body);
			if (r instanceof Response) return r;
			const e = catalogEntry(r.id)!;
			if (e.admin && c.user.role !== 'admin') return denied();
			const av = availability(e, inst.state);
			if (!av.ok) return c.fail(409, 'conflict', av.why ?? 'ahora no se puede');
			if ((r.p.danger || body.command) && body.command !== r.p.command) return c.fail(409, 'command_mismatch', `el comando confirmado no coincide con el que se ejecutaría: «${r.p.command}»`, 'command');
			applyEffect(c, inst, s, r.id, r.p.values);
			if (e.kind === 'command') {
				c.emit(inst.id, { type: 'line', ts: Date.now(), level: 'command', text: r.p.command });
				c.emit(inst.id, { type: 'line', ts: Date.now() + 1, level: 'info', text: `[${new Date().toTimeString().slice(0, 8)} INFO]: ${outputFor(r.id, r.p.values)}` });
			}
			return c.json(200, { command: r.p.command, output: e.kind === 'command' ? [outputFor(r.id, r.p.values)] : [] });
		}
	}
	return null;
}

/** Valida una petición de acción como el servidor: acción conocida, datos buenos. Devuelve el comando preparado o la respuesta de error. */
function prep(c: Ctx, s: Store, body: any): { id: string; p: ReturnType<typeof prepare> } | Response {
	const id = String(body?.action ?? '');
	try {
		return { id, p: prepare(id, body?.params ?? {}, { offlineMode: s.players.offline_mode }) };
	} catch (e) {
		if (e instanceof ActionError) return c.fail(400, 'invalid_request', e.message, e.field);
		throw e;
	}
}

function applyEffect(c: Ctx, inst: any, s: Store, action: string, p: Record<string, string>) {
	const pl = s.players;
	const leave = (name: string, by?: string) => {
		pl.online = pl.online.filter((x) => x.name !== name);
		pl.count = { ...pl.count, online: pl.online.length };
		const h = pl.history.find((x) => x.name === name);
		if (h?.sessions[0] && !h.sessions[0].left) h.sessions[0] = { ...h.sessions[0], left: iso(), ...(by ? { ended_by: by } : {}) };
	};
	if (action === 'op' && !pl.ops.includes(p.player)) {
		pl.ops = [...pl.ops, p.player];
		pl.op_levels = [...pl.op_levels, { name: p.player, level: 4 }];
	}
	if (action === 'deop') {
		pl.ops = pl.ops.filter((x) => x !== p.player);
		pl.op_levels = pl.op_levels.filter((x) => x.name !== p.player);
	}
	if (action === 'whitelist_add' && !pl.whitelist.includes(p.player)) pl.whitelist = [...pl.whitelist, p.player];
	if (action === 'whitelist_remove') pl.whitelist = pl.whitelist.filter((x) => x !== p.player);
	if (action === 'whitelist_toggle') pl.whitelist_enabled = p.state === 'on';
	if (action === 'ban') {
		pl.banned = [...pl.banned.filter((x) => x.name !== p.player), { name: p.player, reason: p.reason || 'Sin motivo', at: iso() }];
		leave(p.player);
	}
	if (action === 'pardon') pl.banned = pl.banned.filter((x) => x.name !== p.player);
	if (action === 'kick') leave(p.player);
	if (action === 'difficulty') s.props.difficulty = p.level;
	if (action === 'view_distance') s.props['view-distance'] = p.n;
	if (action === 'set_ram') {
		inst.limits = { ...inst.limits, ram_mb: Number(p.mb) };
		inst.variables = { ...inst.variables, ram_mb: Number(p.mb) };
	}
	if (action === 'stop') {
		inst.state = 'stopped';
		[...pl.online].forEach((o) => leave(o.name, 'server_stopped'));
		c.emit(inst.id, { type: 'state', state: 'stopped' });
	}
	if (action === 'start' || action === 'restart') {
		inst.state = 'starting';
		c.emit(inst.id, { type: 'state', state: 'starting' });
		setTimeout(() => {
			inst.state = 'running';
			c.emit(inst.id, { type: 'state', state: 'running' });
		}, 2500);
	}
}
function outputFor(action: string, p: Record<string, string>): string {
	const who = p.player ?? '';
	const map: Record<string, string> = {
		op: `Made ${who} a server operator`, deop: `Made ${who} no longer a server operator`, kick: `Kicked ${who}`, ban: `Banned ${who}`, pardon: `Unbanned ${who}`,
		whitelist_add: `Added ${who} to the whitelist`, whitelist_remove: `Removed ${who} from the whitelist`, gamemode: `Set ${who}'s game mode to ${p.mode}`,
		tp: `Teleported ${who} to ${p.target}`, give: `Gave ${p.count} [${p.item}] to ${who}`,
		time: `Set the time to ${p.when}`, weather: `Set the weather to ${p.kind}`, difficulty: `The difficulty has been set to ${p.level}`, save: 'Saved the game',
		say: `[Server] ${p.message ?? ''}`, whitelist_toggle: `Whitelist is now turned ${p.state}`
	};
	return map[action] ?? 'Hecho';
}

/** Hallazgos de auditoría de una instancia de la maqueta (solo para las pruebas manuales y capturas). */
export function mockAudit(inst: any) {
	const s = store(inst);
	return auditContent(s.content, { software: sw(inst), mc_version: mcv(inst) });
}

/** La maqueta instala al instante lo que el plan dejó marcado (el servidor real lo hace en la tarea `minecraft.plan`). */
export function plantContent(inst: any, ids: string[]): void {
	const s = store(inst);
	const have = new Set(s.content.map((x) => x.id));
	s.content = [...s.content, ...ids.filter((id) => !have.has(id)).map((id) => HITS.find((h) => h.id === id)).filter((h): h is NonNullable<typeof h> => !!h).map((h) => toItem(h, iso()))];
}
