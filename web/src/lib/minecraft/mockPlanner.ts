/**
 * Maqueta de «Ayúdame a armarlo» (VITE_MOCK=1): mismas rutas y formas que docs/API.md («Guía para armar un servidor»), con datos
 * inventados. En memoria; no entra en la compilación normal.
 */
import type { Ctx } from '../mockExtra';
import { HITS } from './mockData';
import type { PlanAnswers, PlanContent, PlanDraft, PlanItem } from './types';

const iso = (t = Date.now()) => new Date(t).toISOString();
const rid = (n = 8) => Array.from({ length: n }, () => 'abcdefghijklmnopqrstuvwxyz0123456789'[Math.floor(Math.random() * 36)]).join('');

function contentRef(id: string): PlanContent {
	const h = HITS.find((x) => x.id === id)!;
	return { source: 'modrinth', id: h.id, version_id: `v-${h.id}`, name: h.name, version: h.latest.version, summary: h.summary, author: h.author, url: `https://modrinth.com/plugin/${h.id}`, downloads: h.downloads, needs: h.latest.dependencies.filter((d) => d.kind === 'required').map((d) => d.name) };
}
const drafts = new Map<string, PlanDraft>();
export const getDraft = (id: string): PlanDraft | undefined => drafts.get(id);

const STEPS = [
	{ key: 'kind', label: '¿Cómo quieres jugar?', type: 'choice', options: [{ value: 'plugins', label: 'Con plugins', detail: 'Tus amigos entran con el Minecraft normal. Lo más fácil.' }, { value: 'mods', label: 'Con mods', detail: 'Cosas nuevas en el juego. Con muchos mods, tus amigos también tienen que instalarlos.' }, { value: 'vanilla', label: 'Tal como es', detail: 'El Minecraft de siempre, sin añadir nada.' }, { value: '', label: 'No lo sé', detail: 'Colmena te propone lo más sencillo.' }] },
	{ key: 'style', label: '¿Qué vais a hacer?', type: 'choice', options: [{ value: 'survival', label: 'Supervivencia', detail: 'Explorar, construir y sobrevivir juntos.' }, { value: 'creative', label: 'Construir', detail: 'Modo creativo, a lo grande.' }, { value: 'minigames', label: 'Minijuegos', detail: 'Varios mundos y zonas protegidas.' }, { value: 'technical', label: 'Granjas y redstone', detail: 'Máquinas y automatización.' }, { value: 'adventure', label: 'Aventura', detail: 'Pueblos, mazmorras y paisajes.' }] },
	{ key: 'players', label: '¿Cuántos jugaréis a la vez?', type: 'number', min: 1, max: 500 },
	{ key: 'mc_version', label: '¿Qué versión de Minecraft? (vacía: Colmena elige)', type: 'text' }
];

function buildDraft(a: PlanAnswers): PlanDraft {
	const kind = a.kind === 'mods' ? 'mods' : a.kind === 'vanilla' ? 'vanilla' : 'plugins';
	const software = kind === 'mods' ? 'fabric' : kind === 'vanilla' ? 'vanilla' : 'paper';
	const players = a.players ?? 6;
	const wanted = kind === 'plugins' ? ['essentialsx', 'luckperms', 'worldguard', 'coreprotect', 'chunky'] : kind === 'mods' ? ['lithium', 'ferritecore', 'carpet', 'voicechat'] : [];
	const items: PlanItem[] = [];
	for (const id of wanted) {
		const ref = contentRef(id);
		items.push({ ...ref, requested: true, why: 'Receta de Colmena para ese estilo de juego.' });
		for (const d of HITS.find((h) => h.id === id)!.latest.dependencies.filter((x) => x.kind === 'required')) if (!items.some((i) => i.id === d.id)) items.push({ ...contentRef(d.id), requested: false, why: `Lo necesita ${ref.name}.` });
	}
	if (kind === 'mods') items.push({ ...contentRef('fabric-api'), requested: false, why: 'La base de casi todos los mods de Fabric.' });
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
		dropped: [],
		notes: [`Es para ${players} personas: ${Math.round(ram / 1024)} GB de memoria alcanzan.`, ...(kind === 'mods' ? ['Con mods, tus amigos también tendrán que instalarlos en su juego.'] : [])],
		summary: `${software === 'paper' ? 'Paper' : software === 'fabric' ? 'Fabric' : 'Vanilla'} ${a.mc_version || '1.21.4'} con ${items.filter((i) => i.requested).length} ${kind === 'mods' ? 'mods' : 'plugins'} para ${players} jugadores.`,
		expires_at: iso(Date.now() + 2 * 3_600_000)
	};
	drafts.set(d.id, d);
	return d;
}

export function handlePlans(c: Ctx): Response | null {
	const { path, method, body } = c;
	let m: RegExpExecArray | null;
	if (path === '/api/minecraft/guide' && method === 'GET') return c.json(200, { questions: STEPS });
	if (path === '/api/minecraft/plans' && method === 'POST') {
		if (!c.user.creates) return c.fail(403, 'forbidden', 'tu cuenta no puede crear servidores; pídeselo a quien administra este equipo');
		if (body.players !== undefined && (!Number.isInteger(body.players) || body.players < 0 || body.players > 500)) return c.fail(400, 'invalid_request', 'entre 1 y 500 jugadores', 'players');
		return c.json(201, buildDraft(body));
	}
	if ((m = /^\/api\/minecraft\/plans\/([a-z0-9]+)$/.exec(path)) && method === 'GET') {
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
