import { ApiError, api } from './api';
import { actionsFor } from './filters';
import { t } from './i18n';
import { canOn, hasCap } from './perms';
import type { Cap, Instance, InstanceAction, Role, User } from './types';

/* ---------- Sesión ---------- */
export const session = $state<{ status: 'loading' | 'anon' | 'setup' | 'authed'; user: User | null; version: string }>({
	status: 'loading',
	user: null,
	version: ''
});

/** Permisos según el rol (docs/API.md): viewer mira, operator enciende y usa la consola, admin gestiona. */
export const can = {
	/** Rol y área en ese servidor, con la razón del no. */
	on(inst: Pick<Instance, 'caps'> | undefined, area: Cap, min: Role = 'viewer') {
		return canOn(inst, area, min, session.user?.role);
	},
	/** ¿Operador (o más) con esa área? */
	act(inst: Pick<Instance, 'caps'> | undefined, area: Cap) {
		return this.on(inst, area, 'operator').ok;
	},
	/** ¿Alcanza el área, sea cual sea el rol? */
	sees: hasCap,
	/** Instalar y cambiar archivos en ese servidor; `more`: lo que además pide la acción. */
	modifyOn(inst: Pick<Instance, 'caps'> | undefined, ...more: Cap[]) {
		return this.modify && hasCap(inst, 'files') && more.every((c) => hasCap(inst, c));
	},
	/** Instalar contenido y cambiar archivos: un permiso aparte del rol de operador. */
	get modify() {
		return !!session.user?.can_modify;
	},
	get admin() {
		return session.user?.role === 'admin';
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
	setTimeout(() => dismissToast(id), kind === 'error' ? 7000 : 4000);
}
export function dismissToast(id: number) {
	toasts.list = toasts.list.filter((x) => x.id !== id);
}

/* ---------- Instancias ---------- */
export const instances = $state<{ list: Instance[]; loading: boolean; error: string | null; loaded: boolean }>({
	list: [],
	loading: false,
	error: null,
	loaded: false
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

export async function runAction(id: string, action: InstanceAction): Promise<boolean> {
	const current = instances.list.find((i) => i.id === id);
	if (current && !actionsFor(current)[action]) return false;
	try {
		upsertInstance(await api.instanceAction(id, action));
		if (action === 'sleep') toast(t('sleep.asked'));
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
		if (document.visibilityState === 'visible') refreshInstances();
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
