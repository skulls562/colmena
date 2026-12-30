/**
 * Maqueta de la sincronización entre equipos: un servidor en cada situación, para poder verlas todas sin dos equipos ni
 * Drive. Datos inventados.
 */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { type Ctx, startTask } from './mockExtra';
import type { SyncStatus } from './types';

const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
const base = (o: Partial<SyncStatus>): SyncStatus => ({ on: true, where: 'none', done: 0, total: 0, saved_at: ago(12), pending: false, checked_at: ago(0.5), ...o });
const OFF: SyncStatus = { on: false, where: 'none', done: 0, total: 0, saved_at: null, pending: false, checked_at: null };

const SYNC = new Map<string, SyncStatus>([
	['k3f9x2m7qa', base({ where: 'here', saved_at: ago(4), pending: true })],
	['b9j3k6y4od', base({ where: 'elsewhere', device: 'PC de la sala', saved_at: ago(190) })],
	['r1a5t8g2nf', base({ where: 'stale', device: 'Portátil', cloud_at: ago(7), saved_at: ago(1500) })],
	['p8d2n5w1zt', base({ where: 'here', pending: true, problem: { message: 'tu Google Drive está lleno: libera espacio y la sincronización sigue sola', code: 'cloud.full' } })],
	['w4q7z3c6ve', base({ where: 'unknown', offline_since: ago(9), copies: [{ instance: 'r1a5t8g2nf', name: 'Hardcore del sábado (copia de «Este equipo» del 29/12 14:05)', at: ago(600) }] })]
]);
let device = { name: 'Este equipo', limit_kb: 0 };
const EXTRA = { server: 'nubeabc123', name: 'Mundo del portátil', where: 'none', device: 'Portátil', saved_at: ago(2600), size: 412_000_000 };
let extra = true;

function refuse(c: Ctx, id: string, error: string, code: string) {
	const task: any = startTask(c, id, 'backup_sync_start', { total: 0, steps: ['Mirando si funciona en otro equipo'], failAt: 3, error });
	task.error_code = code;
	return task;
}

/** Encender un servidor sincronizado: `null` si se puede ya. */
export function mockSyncStart(c: Ctx, id: string): Response | null {
	const s = SYNC.get(id);
	if (!s) return null;
	if (s.where === 'elsewhere') refuse(c, id, 'ya está funcionando en otro equipo', 'sync.elsewhere');
	else if (s.where === 'stale') refuse(c, id, 'lo tenía otro equipo que no da señales; su dueña puede tomar el control', 'sync.stale');
	else if (s.offline_since) refuse(c, id, 'sin conexión con tu nube no se puede comprobar si funciona en otro equipo', 'sync.offline');
	else return null;
	return c.json(202, c.inst(id));
}

export function handleSync(c: Ctx, turnOn: (id: string) => void): Response | null {
	const { path, method, body } = c;
	if (path === '/api/sync') return c.json(200, Object.fromEntries(SYNC));
	if (path === '/api/cloud/device') {
		if (method === 'PUT') {
			if (!String(body.name ?? '').trim()) return c.fail(400, 'invalid_request', 'ponle un nombre a este equipo', 'name');
			device = { name: String(body.name).trim(), limit_kb: Number(body.limit_kb) || 0 };
		}
		return c.json(200, device);
	}
	if (path === '/api/cloud/servers') {
		const mine = [...SYNC].map(([id, s]) => ({ server: `nube${id}`, name: c.inst(id)?.name ?? id, instance: id, where: s.where, device: s.device ?? device.name, saved_at: s.saved_at, size: 830_000_000 }));
		return c.json(200, extra ? [...mine, EXTRA] : mine);
	}
	if (path === `/api/cloud/servers/${EXTRA.server}` && method === 'DELETE') return (extra = false), c.json(204);
	if (path === `/api/cloud/servers/${EXTRA.server}/use`) {
		const id = 'b9j3k6y4od';
		return c.json(202, { instance: id, task: startTask(c, id, 'backup_sync_use', { total: EXTRA.size, steps: ['Trayendo lo último de la nube', 'Colocando los archivos'] }) });
	}
	const m = /^\/api\/instances\/([a-z0-9]+)\/sync(\/start)?$/.exec(path);
	if (!m) return null;
	const id = m[1];
	if (!c.inst(id)) return c.fail(404, 'not_found', 'esa instancia no existe');
	if (m[2]) {
		const s = SYNC.get(id);
		if (!s) return c.fail(404, 'not_found', 'ese servidor no se sincroniza');
		return c.json(202, startTask(c, id, 'backup_sync_start', {
			total: 400_000_000, steps: ['Mirando si funciona en otro equipo', 'Trayendo lo último de la nube', 'Colocando los archivos'],
			onDone: () => {
				SYNC.set(id, base({ where: 'here', pending: true, loose: body.force === 'offline' || undefined, offline_since: s.offline_since }));
				turnOn(id);
			}
		}));
	}
	if (method === 'PUT') SYNC.set(id, base({ where: 'here', phase: 'uploading', done: 120_000_000, total: 830_000_000, saved_at: null, pending: true }));
	if (method === 'DELETE') SYNC.delete(id);
	return c.json(200, SYNC.get(id) ?? OFF);
}
