import { ApiError } from '../errors';
import { localizeActions, localizePhrase } from './actionsText.en';
import { t } from '../i18n';
import { fromApiInstance } from '../model';
import { normalizeAccess, normalizePublished, normalizeTunnel } from './access';
import { cleanText, normalizeDraft, normalizeExplanation, normalizeMessages, normalizeUsage } from './assistant';
import type { Instance } from '../types';
import type {
	AssistantApplied,
	AssistantConversation,
	ContentInstallResult,
	ContentUpdatePlan,
	ContentItem,
	ContentList,
	McActionPreview,
	McAutoRestart,
	McChangedWorlds,
	McDatapackAdded,
	McInvite,
	McInviteCard,
	McPerformanceView,
	McRecipe,
	McRecipePreview,
	McRestartOp,
	McStagingView,
	McUpdateEntry,
	McUpdatePreview,
	McUpdatesView,
	McWorld,
	McWorldUploadHandle,
	McWorldsView,
	ModpackPreview,
	MinecraftBackend,
	PlanGuide
} from './types';

type Request = <T>(method: string, path: string, body?: unknown, quiet401?: boolean, signal?: AbortSignal) => Promise<T>;
type RawUploadFn = <T>(url: string, file: File, onProgress: (p: { loaded: number; total: number }) => void) => McWorldUploadHandle<T>;

const enc = encodeURIComponent;
const inst = (id: string) => `/api/instances/${enc(id)}/minecraft`;
const acc = (id: string) => `/api/instances/${enc(id)}/access`;
/** `{items, undo}` (o el arreglo suelto); `rollback` responde con `items` y `undo` también. */
const asList = (v: unknown): ContentList => {
	const o = (v ?? {}) as { items?: unknown; undo?: ContentList['undo']; offline?: boolean; left_out?: ContentList['left_out'] };
	return { items: arr<ContentItem>(v, 'items'), undo: Array.isArray(v) ? null : (o.undo ?? null), offline: Array.isArray(v) ? undefined : o.offline, ...(Array.isArray(o.left_out) ? { left_out: o.left_out } : {}) };
};
const asChange = (v: unknown): ContentInstallResult => {
	const o = (v ?? {}) as Partial<ContentInstallResult>;
	return { installed: arr<ContentItem>(v, 'installed'), warnings: o.warnings, optional: o.optional, restart_required: o.restart_required };
};
const asPlan = (v: unknown): ContentUpdatePlan => {
	const o = (v ?? {}) as Partial<ContentUpdatePlan>;
	return { updates: arr(v, 'updates'), skipped: arr(v, 'skipped'), adds: Array.isArray(o.adds) ? o.adds : [], confirm: typeof o.confirm === 'string' ? o.confirm : '' };
};
const contentUpdatePath = (id: string, ids: string[]) => `/api/instances/${encodeURIComponent(id)}/content/${ids.length ? 'update' : 'update-all'}`;
const arr = <T>(v: unknown, key: string): T[] => (Array.isArray(v) ? (v as T[]) : Array.isArray((v as Record<string, unknown> | undefined)?.[key]) ? ((v as Record<string, T[]>)[key]) : []);
const asWorlds = (v: unknown): McWorldsView => {
	const o = (v ?? {}) as Partial<McWorldsView>;
	return { worlds: arr<McWorld>(v, 'worlds'), next_seed: typeof o.next_seed === 'string' ? o.next_seed : '' };
};
const asChangedWorlds = (v: unknown): McChangedWorlds => {
	const o = (v ?? {}) as Partial<McChangedWorlds>;
	return { ...asWorlds(v), backup: typeof o.backup === 'string' ? o.backup : '', notes: Array.isArray(o.notes) ? o.notes : [] };
};
const noUpload = (): never => {
	throw new ApiError(0, 'upload unavailable', 'unavailable');
};

/**
 * Cliente HTTP de Minecraft. Los endpoints de M1 son firmes (software, versiones, overview, properties, preflight);
 * el resto es la propuesta de docs/MINECRAFT-UI.md. Las formas de respuesta se leen con tolerancia (lista suelta o dentro de
 * un objeto) para que un ajuste menor del backend no rompa la pantalla.
 */
export function createMinecraftClient(request: Request, uploadRaw?: RawUploadFn, downloadUrl?: (url: string) => void): MinecraftBackend {
	return {
		mcSoftware: async () => arr(await request('GET', '/api/minecraft/software'), 'software'),
		mcVersions: async (software) => {
			const r = await request<{ versions?: unknown[]; cached_at?: string; offline?: boolean }>('GET', `/api/minecraft/versions?software=${enc(software)}`);
			return { versions: (r?.versions ?? []) as never, cached_at: r?.cached_at ?? '', offline: !!r?.offline };
		},
		mcOverview: (id) => request('GET', `${inst(id)}/overview`),
		mcPreflight: async (id) => arr(await request('POST', `${inst(id)}/preflight`), 'preflight'),
		mcGetProperties: async (id) => {
			const r = await request<Record<string, unknown>>('GET', `${inst(id)}/properties`);
			const map = (r?.properties && typeof r.properties === 'object' ? r.properties : r) as Record<string, unknown>;
			const properties = Object.fromEntries(Object.entries(map ?? {}).filter(([k]) => k !== 'settings' && k !== 'restart_required').map(([k, v]) => [k, String(v)]));
			return { properties, settings: Array.isArray(r?.settings) ? (r.settings as never) : undefined };
		},
		mcPutProperties: async (id, properties) => {
			const r = await request<{ properties?: Record<string, string>; restart_required?: string[] }>('PUT', `${inst(id)}/properties`, { properties });
			return { properties: r?.properties ?? properties, restart_required: r?.restart_required ?? [] };
		},
		mcCurseforge: async () => ({ key_set: !!(await request<{ key_set?: boolean }>('GET', '/api/settings/minecraft/curseforge'))?.key_set }),
		mcCurseforgeSave: async (key) => {
			const r = await request<{ key_set?: boolean; verified?: boolean }>('PUT', '/api/settings/minecraft/curseforge', { key });
			return { key_set: !!r?.key_set, ...(typeof r?.verified === 'boolean' ? { verified: r.verified } : {}) };
		},
		mcContentSources: async () => arr(await request('GET', '/api/minecraft/content/sources'), 'sources'),
		mcContentSearch: async (p) => {
			const q = new URLSearchParams({ source: p.source, q: p.q, kind: p.kind, page: String(p.page ?? 1) });
			if (p.mc_version) q.set('mc_version', p.mc_version);
			if (p.loader) q.set('loader', p.loader);
			const r = await request<{ hits?: never[]; total?: number; offline?: boolean }>('GET', `/api/minecraft/content/search?${q}`);
			return { hits: r?.hits ?? [], total: r?.total ?? r?.hits?.length ?? 0, offline: r?.offline };
		},
		mcModpacks: async (q, source = 'modrinth') => arr(await request('GET', `/api/minecraft/modpacks/search?source=${enc(source)}&q=${enc(q)}`), 'hits'),
		mcSuggestPort: async () => (await request<{ port?: number }>('GET', '/api/minecraft/ports/suggest'))?.port ?? 0,
		mcModpackPreview: (b) => request('POST', '/api/minecraft/modpacks/preview', b),
		mcModpackUpload: (file, onProgress) => {
			if (!uploadRaw) return { promise: Promise.reject(noUpload()), abort: () => {} };
			return uploadRaw<ModpackPreview>('/api/minecraft/modpacks/upload', file, onProgress);
		},
		mcModpackInstall: (b) => request('POST', '/api/minecraft/modpacks/install', b),
		mcContentList: async (id) => asList(await request('GET', `/api/instances/${enc(id)}/content`)),
		mcContentAudit: async (id) => arr(await request('GET', `/api/instances/${enc(id)}/content/audit`), 'findings'),
		mcContentRollback: async (id) => asList(await request('POST', `/api/instances/${enc(id)}/content/rollback`)),
		mcContentInstall: async (id, b) => asChange(await request('POST', `/api/instances/${enc(id)}/content`, b)),
		mcContentRemove: (id, contentId, source, force) => request<void>('DELETE', `/api/instances/${enc(id)}/content/${enc(contentId)}?source=${enc(source)}${force ? '&force=true' : ''}`),
		// Sin ids, el servidor actualiza todo lo que tenga una versión nueva (ruta `update-all`).
		mcContentUpdatePreview: async (id, ids) => asPlan(await request('POST', contentUpdatePath(id, ids), { ...(ids.length ? { ids } : {}), dry_run: true })),
		mcContentUpdate: async (id, ids, confirm) => asChange(await request('POST', contentUpdatePath(id, ids), { ...(ids.length ? { ids } : {}), ...(confirm ? { confirm } : {}) })),
		mcPlayers: (id) => request('GET', `${inst(id)}/players`),
		mcItems: (id) => request('GET', `${inst(id)}/items`),
		mcActions: async (id) => {
			const r = await request<{ actions?: never[]; prefs?: { order?: string[]; pinned?: string[]; hidden?: string[] } }>('GET', `${inst(id)}/actions`);
			return { actions: localizeActions(arr(r, 'actions')), prefs: { order: r?.prefs?.order ?? [], pinned: r?.prefs?.pinned ?? [], hidden: r?.prefs?.hidden ?? [] } };
		},
		mcActionPreview: async (id, b) => {
			const pv = await request<McActionPreview>('POST', `${inst(id)}/actions/preview`, b);
			return pv?.why_not ? { ...pv, why_not: localizePhrase(pv.why_not) } : pv;
		},
		mcRunAction: async (id, b) => {
			const r = await request<{ command?: string; output?: unknown }>('POST', `${inst(id)}/actions/run`, b);
			return { command: r?.command ?? b.command, output: Array.isArray(r?.output) ? (r.output as string[]) : [] };
		},
		mcActionPrefs: (id, prefs) => request('PUT', `${inst(id)}/actions/preferences`, prefs),
		mcIncidents: async (id) => {
			const r = await request<{ incidents?: never[]; autorestart?: Partial<McAutoRestart> }>('GET', `${inst(id)}/incidents`);
			return { incidents: arr(r, 'incidents'), autorestart: { enabled: false, max: 3, window_s: 1800, attempts: 0, gave_up: false, last_attempt_at: null, ...r?.autorestart } };
		},
		mcIncidentDismiss: (id, incident) => request<void>('POST', `${inst(id)}/incidents/${enc(incident)}/dismiss`),
		mcAutoRestart: (id, enabled) => request('PUT', `${inst(id)}/autorestart`, { enabled }),
		mcAssistantSettings: () => request('GET', '/api/settings/assistant'),
		mcAssistantSave: (b) => request('PUT', '/api/settings/assistant', b),
		mcAssistantTest: async () => ({ models: arr<string>(await request('POST', '/api/settings/assistant/test'), 'models') }),
		mcAssistant: async (id) => {
			const r = await request<Partial<AssistantConversation>>('GET', `${inst(id)}/assistant/conversation`);
			return {
				messages: normalizeMessages(r?.messages),
				usage: normalizeUsage(r?.usage),
				busy: !!r?.busy,
				ready: !!r?.ready,
				missing: typeof r?.missing === 'string' ? cleanText(r.missing).slice(0, 300) : undefined,
				...(typeof r?.missing_code === 'string' && r.missing_code ? { missing_code: r.missing_code.slice(0, 80) } : {})
			};
		},
		// Sin plazo propio: en un equipo sin GPU una respuesta tarda minutos. Se corta con la señal (o con `…/cancel` tras recargar).
		mcAssistantAsk: async (id, text, incident, signal) => {
			const r = await request<{ messages?: unknown }>('POST', `${inst(id)}/assistant/messages`, { text, ...(incident ? { incident } : {}) }, false, signal);
			// Un cuerpo roto o con otra forma (una respuesta cortada a medias) no se pinta a medias: se dice y ya.
			const messages = normalizeMessages(r?.messages);
			if (!messages.some((m) => m.role === 'assistant')) throw new ApiError(502, t('mc.as.badReply'), 'bad_response');
			return messages;
		},
		mcAssistantCancel: async (id) => !!(await request<{ canceled?: boolean }>('POST', `${inst(id)}/assistant/cancel`))?.canceled,
		mcAssistantForget: (id) => request<void>('DELETE', `${inst(id)}/assistant/conversation`),
		mcAssistantApply: async (id, proposal, command) => {
			const r = await request<Partial<AssistantApplied>>('POST', `${inst(id)}/assistant/proposals/${enc(proposal)}/apply`, { command });
			return { message: r?.message ?? '', output: Array.isArray(r?.output) ? r.output : [], change: r?.change };
		},
		mcAssistantDismiss: (id, proposal) => request<void>('POST', `${inst(id)}/assistant/proposals/${enc(proposal)}/dismiss`),
		mcIncidentExplain: async (id, incident, refresh, signal) => {
			const r = await request<unknown>('POST', `${inst(id)}/incidents/${enc(incident)}/explain${refresh ? '?refresh=true' : ''}`, undefined, false, signal);
			const x = normalizeExplanation(r);
			if (!x) throw new ApiError(502, t('mc.as.badReply'), 'bad_response');
			return x;
		},
		mcPlanGuide: async () => {
			const r = await request<Partial<PlanGuide>>('GET', '/api/minecraft/assistant/guide');
			return { questions: arr(r, 'questions'), ai_ready: !!r?.ai_ready };
		},
		mcPlanDraft: async (a) => {
			const d = normalizeDraft(await request<unknown>('POST', '/api/minecraft/assistant/plans', a));
			if (!d) throw new ApiError(502, t('mc.as.badReply'), 'bad_response');
			return d;
		},
		mcPlanCreate: async (plan, b) => {
			const r = await request<{ instance: Instance; task?: { id: string } | null }>('POST', `/api/minecraft/assistant/plans/${enc(plan)}/create`, b);
			return { instance: fromApiInstance(r.instance as never), task: r.task ?? null };
		},
		mcAccess: async (id) => normalizeAccess(await request('GET', acc(id))),
		mcAccessMode: async (id, mode, realIp) => normalizeAccess(await request('PUT', acc(id), realIp === undefined ? { mode } : { mode, real_ip: realIp })),
		mcPlayit: async (id, address) => normalizeAccess(await request('PUT', acc(id).replace(/access$/, 'minecraft/playit'), { address })),
		mcWake: async (id, on, idle) => normalizeAccess(await request('PUT', `${acc(id)}/wake`, idle === undefined ? { on } : { on, idle_minutes: idle })),
		mcAccessRequests: async (id) => arr(await request('GET', `${acc(id)}/requests`), 'requests'),
		mcAccessDecide: async (id, rq, allow) => arr(await request('POST', `${acc(id)}/requests/${enc(rq)}/${allow ? 'approve' : 'reject'}`), 'requests'),
		mcAccessAllowed: async (id) => {
			const r = await request<unknown>('GET', `${acc(id)}/allowed`);
			return { allowed: arr(r, 'allowed'), denied: arr(r, 'denied') };
		},
		mcAccessRevoke: (id, name) => request<void>('DELETE', `${acc(id)}/allowed/${enc(name)}`),
		mcAccessForgive: (id, name) => request<void>('DELETE', `${acc(id)}/denied/${enc(name)}`),
		mcAccessSessions: async (id, limit = 50) => arr(await request('GET', `${acc(id)}/sessions?limit=${Math.min(500, Math.max(1, Math.floor(limit)))}`), 'sessions'),
		mcAccessInvite: async (id, b) => {
			const r = await request<Partial<McInvite>>('POST', `${acc(id)}/invites`, b);
			return { id: r?.id ?? '', label: r?.label ?? '', expires_at: r?.expires_at ?? '', code: r?.code ?? '', address: r?.address ?? null };
		},
		mcTunnelPublish: async (id, b) => normalizePublished(await request('PUT', `/api/instances/${enc(id)}/tunnel`, b)),
		mcTunnel: async () => normalizeTunnel(await request('GET', '/api/tunnel')),
		mcTunnelPair: async (code) => normalizeTunnel(await request('POST', '/api/tunnel', { code })),
		mcTunnelPause: async (paused) => normalizeTunnel(await request('PUT', '/api/tunnel', { paused })),
		mcTunnelUnpair: () => request<void>('DELETE', '/api/tunnel'),
		mcWorlds: async (id) => asWorlds(await request('GET', `${inst(id)}/worlds`)),
		mcWorldReset: async (id, b) => asChangedWorlds(await request('POST', `${inst(id)}/worlds/reset`, b)),
		mcWorldSeed: async (id, seed) => {
			const r = await request<{ next_seed?: string }>('PUT', `${inst(id)}/worlds/seed`, { seed });
			return { next_seed: typeof r?.next_seed === 'string' ? r.next_seed : seed };
		},
		mcWorldUpload: (id, file, opts, onProgress) => {
			const q = new URLSearchParams();
			if (opts.name) q.set('name', opts.name);
			if (opts.replace) q.set('replace', 'true');
			if (opts.activate !== undefined) q.set('activate', String(opts.activate));
			const qs = q.toString();
			const url = `${inst(id)}/worlds/upload${qs ? `?${qs}` : ''}`;
			if (!uploadRaw) return { promise: Promise.reject(noUpload()), abort: () => {} };
			const h = uploadRaw<unknown>(url, file, onProgress);
			return { promise: h.promise.then(asChangedWorlds), abort: () => h.abort() };
		},
		mcWorldDownload: (id, world) => {
			downloadUrl?.(`${inst(id)}/worlds/${enc(world)}/download`);
		},
		mcDatapackAdd: (id, world, file, replace, onProgress) => {
			const url = `${inst(id)}/worlds/${enc(world)}/datapacks${replace ? '?replace=true' : ''}`;
			if (!uploadRaw) return { promise: Promise.reject(noUpload()), abort: () => {} };
			return uploadRaw<McDatapackAdded>(url, file, onProgress);
		},
		mcDatapackRemove: (id, world, pack) => request<void>('DELETE', `${inst(id)}/worlds/${enc(world)}/datapacks/${enc(pack)}`),
		mcRestartGet: async (id) => {
			const r = await request<{ operation?: McRestartOp | null }>('GET', `${inst(id)}/restart`);
			return { operation: r?.operation ?? null };
		},
		mcRestartStart: (id, opts) => request<{ operation: McRestartOp }>('POST', `${inst(id)}/restart`, opts),
		mcRestartCancel: (id) => request<{ operation: McRestartOp }>('DELETE', `${inst(id)}/restart`),
		mcInviteGet: (id) => request<McInviteCard>('GET', `${inst(id)}/invite`),
		mcInviteCreate: (id, b) => request<McInviteCard>('POST', `${inst(id)}/invite`, b),
		mcUpdates: async (id) => {
			const r = await request<Partial<McUpdatesView>>('GET', `${inst(id)}/updates`);
			return { current: r?.current ?? null, updates: arr(r, 'updates') };
		},
		mcUpdatePreview: (id, b) => request<McUpdatePreview>('POST', `${inst(id)}/updates`, { ...b, dry_run: true }),
		mcUpdateStart: (id, b) => request('POST', `${inst(id)}/updates`, { ...b, dry_run: false }),
		mcUpdateGet: (id, update) => request<McUpdateEntry>('GET', `${inst(id)}/updates/${enc(update)}`),
		mcUpdateRevert: (id, update) => request<{ id: string }>('POST', `${inst(id)}/updates/${enc(update)}/revert`),
		mcStagingList: async (id) => {
			const r = await request<Partial<McStagingView>>('GET', `${inst(id)}/staging`);
			return { copies: arr(r, 'copies'), copy_of: r?.copy_of ?? null, max: typeof r?.max === 'number' ? r.max : 2 };
		},
		mcStagingCreate: (id, b) => request('POST', `${inst(id)}/staging`, b),
		mcStagingPromotePreview: (id, copy, b) => request<McUpdatePreview>('POST', `${inst(id)}/staging/${enc(copy)}/promote`, { ...b, dry_run: true }),
		mcStagingPromote: (id, copy, b) => request('POST', `${inst(id)}/staging/${enc(copy)}/promote`, { ...b, dry_run: false }),
		mcStagingDiscard: (id, copy) => request<void>('DELETE', `${inst(id)}/staging/${enc(copy)}`),
		mcRecipes: async (software) => arr<McRecipe>(await request('GET', `/api/minecraft/recipes${software ? `?software=${enc(software)}` : ''}`), 'recipes'),
		mcRecipePreview: (id, recipe, items) => request<McRecipePreview>('POST', `${inst(id)}/recipes/${enc(recipe)}/preview`, items ? { items } : {}),
		mcRecipeApply: (id, recipe, b) => request('POST', `${inst(id)}/recipes/${enc(recipe)}/apply`, b),
		mcPerformance: (id) => request<McPerformanceView>('GET', `${inst(id)}/performance`),
		mcPerformanceInstallPreview: (id) => request<McUpdatePreview>('POST', `${inst(id)}/performance/install`, { dry_run: true }),
		mcPerformanceInstall: (id, b = {}) => request('POST', `${inst(id)}/performance/install`, { ...b, dry_run: false }),
		mcPerformanceProfile: (id, b) => request<{ id: string }>('POST', `${inst(id)}/performance/profile`, b)
	};
}
