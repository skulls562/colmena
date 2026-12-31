import { ApiError, api } from './api';
import { actionsFor } from './filters';
import { t, tSavedError } from './i18n';
import { canOn, hasAccess, hasCap } from './perms';
import type { Access, Cap, Instance, InstanceAction, LoanStatus, SyncStatus, User } from './types';

/* ---------- Sesión ---------- */
export const session = $state<{ status: 'loading' | 'anon' | 'setup' | 'authed'; user: User | null; version: string }>({
	status: 'loading',
	user: null,
	version: ''
});

type Who = Pick<Instance, 'caps' | 'access'> | undefined;

/** Permisos de esta cuenta (docs/API.md): en un servidor manda quien lo creó; ser la dueña del equipo es otra cosa. */
export const can = {
	/** Nivel y área en ese servidor, con la razón del no. */
	on(inst: Who, area: Cap, min: Access = 'viewer') {
		return canOn(inst, area, min);
	},
	/** ¿Lo puede usar (o más) en esa área? */
	act(inst: Who, area: Cap) {
		return canOn(inst, area, 'operator').ok;
	},
	/** ¿Alcanza el área, sea cual sea el nivel? */
	sees: hasCap,
	/** Instalar y cambiar archivos en ese servidor; `more`: lo que además pide la acción. */
	modifyOn(inst: Who, ...more: Cap[]) {
		return canOn(inst, 'files', 'editor').ok && more.every((c) => hasCap(inst, c));
	},
	owns(inst: Who) {
		return hasAccess(inst?.access, 'owner');
	},
	/** Dueña del equipo: ajustes de la máquina, quitar cuentas y carpetas. */
	get machine() {
		return session.user?.role === 'owner';
	}
};

export async function loadSession() {
	try {
		const h = await api.health();
		session.version = h.version;
		if (h.setup_required) {
			session.user = null;
			session.status = 'setup';
			return;
		}
	} catch {
		// Sin /health seguimos: /me dirá si hay sesión.
	}
	try {
		session.user = await api.me();
		session.status = 'authed';
	} catch {
		session.user = null;
		session.status = 'anon';
	}
}

/* ---------- Avisos ---------- */
export interface Toast {
	id: number;
	text: string;
	kind: 'info' | 'error';
}
export const toasts = $state<{ list: Toast[] }>({ list: [] });
let toastId = 0;
export function toast(text: string, kind: Toast['kind'] = 'info') {
	const id = ++toastId;
	toasts.list = [...toasts.list, { id, text, kind }];
	timers.set(id, { left: kind === 'error' ? 7000 : 4000, since: 0 });
	resumeToast(id);
}
/** Lo que le queda a cada aviso; con el puntero o el foco encima, el reloj se para. */
const timers = new Map<number, { left: number; since: number; timer?: ReturnType<typeof setTimeout> }>();
export function pauseToast(id: number) {
	const x = timers.get(id);
	if (!x?.timer) return;
	clearTimeout(x.timer);
	x.timer = undefined;
	x.left -= Date.now() - x.since;
}
export function resumeToast(id: number) {
	const x = timers.get(id);
	if (!x || x.timer) return;
	x.since = Date.now();
	x.timer = setTimeout(() => dismissToast(id), x.left);
}
export function dismissToast(id: number) {
	clearTimeout(timers.get(id)?.timer);
	timers.delete(id);
	toasts.list = toasts.list.filter((x) => x.id !== id);
}

/* ---------- Instancias ---------- */
export const instances = $state<{ list: Instance[]; loading: boolean; error: string | null; loaded: boolean; updatedAt: number }>({
	list: [],
	loading: false,
	error: null,
	loaded: false,
	/** Cuándo salió bien la última consulta; 0 si todavía ninguna. */
	updatedAt: 0
});

export function errorMessage(e: unknown): string {
	if (e instanceof ApiError) return e.status === 0 ? t('error.network') : e.message;
	return e instanceof Error ? e.message : t('error.generic');
}

export async function refreshInstances() {
	instances.loading = true;
	try {
		instances.list = await api.listInstances();
		instances.error = null;
		instances.loaded = true;
		instances.updatedAt = Date.now();
	} catch (e) {
		instances.error = errorMessage(e);
	} finally {
		instances.loading = false;
	}
}

export function upsertInstance(i: Instance) {
	const idx = instances.list.findIndex((x) => x.id === i.id);
	instances.list = idx < 0 ? [...instances.list, i] : instances.list.map((x) => (x.id === i.id ? i : x));
}

export function patchLocal(id: string, patch: Partial<Instance>) {
	instances.list = instances.list.map((x) => (x.id === id ? { ...x, ...patch } : x));
}

/* ---------- Sincronización entre equipos ---------- */
/** Solo los servidores que se sincronizan; lo demás no aparece. */
export const syncs = $state<{ map: Record<string, SyncStatus> }>({ map: {} });
export async function refreshSyncs() {
	try {
		syncs.map = await api.listSync();
	} catch {
		// Se queda lo último que se supo; si no hay conexión con Colmena ya lo dice la lista.
	}
}
export function setSync(id: string, s: SyncStatus) {
	const { [id]: _, ...rest } = syncs.map;
	syncs.map = s.on ? { ...rest, [id]: s } : rest;
}

/* ---------- Préstamos a otras personas ---------- */
/** `on`: esta Colmena los permite. `map`: solo los servidores con algo que contar. */
export const loans = $state<{ on: boolean; map: Record<string, LoanStatus> }>({ on: false, map: {} });
export async function refreshLoans() {
	try {
		const l = await api.listLoans();
		loans.on = l.on;
		loans.map = l.servers;
	} catch {
		// Igual que la sincronización: se queda lo último que se supo.
	}
}

const waiting = new Set<string>();
const START_POLL = 2000;
/**
 * Encender un servidor sincronizado responde enseguida y sigue en una tarea, que puede tardar o no salir. Cuando acaba se
 * dice por qué; cerrar la página no la corta.
 */
export async function followSyncStart(id: string) {
	if (waiting.has(id)) return;
	waiting.add(id);
	try {
		for (;;) {
			await new Promise((r) => setTimeout(r, START_POLL));
			const task = (await api.listTasks(id)).find((x) => x.kind === 'backup_sync_start');
			await refreshSyncs();
			if (task && (task.status === 'queued' || task.status === 'running')) continue;
			if (task?.status === 'failed') toast(tSavedError(task), 'error');
			await refreshInstances();
			return;
		}
	} catch {
		// Sin red: el estado se verá al volver a preguntar.
	} finally {
		waiting.delete(id);
	}
}

export async function runAction(id: string, action: InstanceAction): Promise<boolean> {
	const current = instances.list.find((i) => i.id === id);
	if (current && !actionsFor(current)[action]) return false;
	try {
		upsertInstance(await api.instanceAction(id, action));
		if (action === 'sleep') toast(t('sleep.asked'));
		if ((action === 'start' || action === 'restart') && syncs.map[id]) void followSyncStart(id);
		return true;
	} catch (e) {
		toast(errorMessage(e), 'error');
		return false;
	}
}

let timer: ReturnType<typeof setInterval> | undefined;
/** Sondeo suave mientras la pestaña está visible. */
export function startPolling(ms = 5000) {
	stopPolling();
	timer = setInterval(() => {
		if (document.visibilityState !== 'visible') return;
		refreshInstances();
		refreshSyncs();
		refreshLoans();
	}, ms);
}
export function stopPolling() {
	clearInterval(timer);
	timer = undefined;
}

/* ---------- Plantillas ---------- */
import type { Template } from './types';
export const templates = $state<{ list: Template[]; loaded: boolean; error: string | null }>({ list: [], loaded: false, error: null });
export async function loadTemplates(force = false) {
	if (templates.loaded && !force) return;
	try {
		templates.list = await api.listTemplates();
		templates.loaded = true;
		templates.error = null;
	} catch (e) {
		templates.error = errorMessage(e);
	}
}
