/**
 * Maqueta (VITE_MOCK=1) de actualizaciones seguras, copias de prueba, rendimiento y reinicios de Minecraft (docs/API.md, M7b):
 * mismas rutas y formas que el servidor, datos inventados y en memoria. Casos para probar a mano:
 * - actualizar a la versión «1.20.4»: no arranca limpio y la maqueta vuelve atrás sola (`reverted_by: "(colmena)"`).
 * - promover una copia con el mundo: pide aceptar un riesgo; sin aceptarlo, `409 risks_not_accepted`.
 * - medir con 30 s o más sube un informe «compartido»; hay además un informe con un enlace que no es de spark (no debe pintarse).
 * - reiniciar con 7 s de aviso falla (`failed`): sirve para ver el aviso que no desaparece.
 */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { NO_MODIFY, startTask, tasksOf, type Ctx } from '../mockExtra';
import { checkMockSeal, mockSeal } from './mockSeal';

const iso = (t = Date.now()) => new Date(t).toISOString();
const rid = (n = 8) => Array.from({ length: n }, () => 'abcdefghijklmnopqrstuvwxyz0123456789'[Math.floor(Math.random() * 36)]).join('');
const SYSTEM = '(colmena)';

interface Mem {
	updates: any[];
	copies: any[];
	sparkInstalled: boolean;
	reports: any[];
	restart: any | null;
}
const mems = new Map<string, Mem>();

function mem(inst: any): Mem {
	let m = mems.get(inst.id);
	if (!m) {
		const before = { variables: null, software: 'paper', mc_version: '1.21.3', build: '#190', online: true };
		m = {
			updates: [
				{
					id: 'up-seed-2', kind: 'content', title: 'Actualizar 2 plugins', status: 'done', phase: 'done', auto_revert: true,
					changes: [{ action: 'update', name: 'CoreProtect', from: '22.4', to: '23.0' }], accepted: [], backup_id: 'bk-seed-2',
					check: { ok: true, ready: true, seconds: 41, incidents: [], findings: [], error: '' }, error: '', user: 'admin',
					created_at: iso(Date.now() - 36e5 * 5), finished_at: iso(Date.now() - 36e5 * 5 + 9e4), reverted_at: null, reverted_by: '', revert_check: null, before,
					changed: true, task: '', revertible: true, revert_note: ''
				},
				{
					id: 'up-seed-1', kind: 'server', title: 'Paper 1.21.1 → 1.21.3', status: 'done', phase: 'done', auto_revert: true,
					changes: [{ action: 'update', name: 'Paper', from: '1.21.1', to: '1.21.3' }], accepted: [], backup_id: 'bk-seed-1',
					check: { ok: true, ready: true, seconds: 58, incidents: [], findings: [], error: '' }, error: '', user: 'admin',
					created_at: iso(Date.now() - 36e5 * 50), finished_at: iso(Date.now() - 36e5 * 50 + 12e4), reverted_at: null, reverted_by: '', revert_check: null, before,
					changed: true, task: '', revertible: false, revert_note: 'Hay cambios posteriores: deshaz antes esos, o restaura la copia desde Copias.'
				}
			],
			copies: [],
			sparkInstalled: false,
			reports: [
				{ id: 'rp-seed-1', source: 'spark', at: iso(Date.now() - 36e5 * 3), seconds: 30, user: 'admin', tps: { last_5s: 19.9, last_10s: 19.9, last_1m: 19.8, last_5m: 19.8, last_15m: 19.7 }, ticks: { min: 3, median: 8, p95: 21, max: 64 }, cpu: null, memory: { used_mb: 1800, max_mb: 4096, percent: 44 }, players: 2, state: 'ok', title: 'Va bien', advice: [], incidents: [], file: 'spark/profile-1.sparkprofile', link: 'https://spark.lucko.me/AbCdEf1234' },
				{ id: 'rp-seed-0', source: 'spark', at: iso(Date.now() - 36e5 * 30), seconds: 30, user: 'admin', tps: null, ticks: null, cpu: null, memory: null, players: 0, state: 'warn', title: 'Enlace dudoso', advice: [], incidents: [], file: '', link: 'http://evil.example/spark.lucko.me/x' }
			],
			restart: null
		};
		mems.set(inst.id, m);
	}
	return m;
}

/** Marca revertible solo al cambio más nuevo que cambió algo, como `List` del servidor. */
function view(m: Mem, instId: string) {
	let newest = true;
	for (const u of m.updates) {
		u.task = tasksOf(instId).find((t) => t.ref === u.id && t.status === 'running')?.id ?? '';
		const live = u.status === 'running' || u.status === 'reverting';
		u.revertible = !live && u.status !== 'reverted' && u.changed && newest;
		u.revert_note = live ? 'Todavía está en marcha.' : u.status === 'reverted' ? 'Ya se volvió atrás.' : !u.changed ? 'No llegó a cambiar nada.' : !newest ? 'Hay cambios posteriores: deshaz antes esos, o restaura la copia desde Copias.' : `El servidor vuelve a como estaba el ${u.created_at.slice(0, 16).replace('T', ' ')} UTC, también el mundo: se pierde lo que se haya jugado desde entonces. Antes se guarda una copia de lo que hay ahora.`;
		if (u.changed && u.status !== 'reverted') newest = false;
	}
	return m.updates;
}

const risk = (id: string, level: string, title: string, detail: string, items: string[] = []) => ({ id, level, title, detail, items });
const preview = (kind: string, title: string, changes: any[], risks: any[], notes: string[] = []) => ({ kind, title, changes, risks, notes, blocked: risks.some((r) => r.level === 'blocked') });

function checkRisks(c: Ctx, body: any, risks: any[]): Response | null {
	const need = risks.filter((r) => r.level === 'confirm').map((r) => r.id);
	const accepted: string[] = Array.isArray(body.accept) ? body.accept : [];
	if (risks.some((r) => r.level === 'blocked')) return c.fail(409, 'blocked', 'hay un riesgo que impide aplicar este cambio');
	if (need.some((id) => !accepted.includes(id))) return c.fail(409, 'risks_not_accepted', 'faltan riesgos por aceptar', 'accept');
	return null;
}

export function handleUpdates(c: Ctx, inst: any, rest: string): Response | null {
	const m = mem(inst);
	const { method, body } = c;
	const admin = c.user.role === 'admin';
	const operate = ['operator', 'admin'].includes(c.user.role);
	let g: RegExpExecArray | null;

	/* ---------- Actualizaciones ---------- */
	if (rest === 'updates' && method === 'GET') return c.json(200, { current: { software: 'paper', mc_version: String(inst.variables?.mc_version ?? '1.21.3'), build: '#190' }, updates: view(m, inst.id) });
	if (rest === 'updates' && method === 'POST') {
		if (!operate || (body.kind !== 'content' && !admin)) return c.fail(403, 'forbidden', 'tu rol no puede hacer este cambio');
		if (!c.user.can_modify) return c.fail(403, 'forbidden', NO_MODIFY);
		const risks = body.kind === 'content'
			? [risk('plugins-stale', 'confirm', 'Un plugin cambia de versión mayor', 'CoreProtect pasa de 22.4 a 23.0: la base de datos se migra y no se puede volver sin la copia previa.', ['CoreProtect'])]
			: [risk('world-newer', 'confirm', 'El mundo se abrirá con una versión más nueva', 'Después de abrirlo no se puede volver a una versión anterior sin restaurar la copia.'), ...(body.mc_version === '1.8' ? [risk('too-old', 'blocked', 'Esa versión ya no tiene soporte', 'Colmena no puede arrancar la 1.8.')] : [])];
		const title = body.kind === 'content' ? 'Actualizar plugins y mods' : `Cambiar a Minecraft ${body.mc_version}`;
		// Contenido y modpacks llevan el sello del plan: la vista previa lo da y «aplicar» lo comprueba (los demás tipos, no).
		const sealed = body.kind === 'content' || body.kind === 'modpack';
		const sealKey = `upd:${inst.id}:${body.kind}`;
		const sealLines = ['CoreProtect/22.4>23.0'];
		if (body.dry_run) {
			const pv = preview(body.kind, title, [{ action: 'update', name: body.kind === 'content' ? 'CoreProtect' : 'Paper', from: body.kind === 'content' ? '22.4' : '1.21.3', to: body.kind === 'content' ? '23.0' : body.mc_version }], risks, ['El servidor se apaga, se hace una copia completa y se comprueba que vuelve a arrancar.']);
			return c.json(200, sealed ? { ...pv, confirm: mockSeal(sealKey, sealLines) } : pv);
		}
		if (sealed) {
			const stale = checkMockSeal(c, sealKey, body.confirm, sealLines);
			if (stale) return stale;
		}
		const bad = checkRisks(c, body, risks);
		if (bad) return bad;
		return startUpdate(c, inst, m, body, title, body.mc_version === '1.20.4');
	}
	if ((g = /^updates\/([^/]+)$/.exec(rest)) && method === 'GET') {
		const u = view(m, inst.id).find((x) => x.id === g![1]);
		return u ? c.json(200, u) : c.fail(404, 'not_found', 'esa actualización no existe');
	}
	if ((g = /^updates\/([^/]+)\/revert$/.exec(rest)) && method === 'POST') {
		if (!admin) return c.fail(403, 'forbidden', 'solo un administrador deshace actualizaciones');
		const u = view(m, inst.id).find((x) => x.id === g![1]);
		if (!u) return c.fail(404, 'not_found', 'esa actualización no existe');
		if (!u.revertible) return c.fail(409, 'conflict', `no se puede deshacer. ${u.revert_note}`);
		u.status = 'reverting';
		const t = startTask(c, inst.id, 'minecraft.update.revert', { ref: u.id, total: 100, steps: ['Apagando', 'Restaurando la copia', 'Arrancando'], onDone: () => { u.status = 'reverted'; u.reverted_at = iso(); u.reverted_by = c.user.username; } });
		return c.json(202, { id: t.id });
	}

	/* ---------- Copias de prueba ---------- */
	if (rest === 'staging' && method === 'GET') return c.json(200, { copies: m.copies, copy_of: null, max: 2 });
	if (rest === 'staging' && method === 'POST') {
		if (!admin) return c.fail(403, 'forbidden', 'solo un administrador crea copias de prueba');
		if (m.copies.length >= 2) return c.fail(409, 'conflict', 'ya hay el máximo de copias de prueba');
		const copy = { id: rid(10), name: String(body.name ?? 'Pruebas'), state: 'creating', error: '', online: false, port: body.port ?? 25590 + m.copies.length, network: !!body.network, software: 'paper', mc_version: String(inst.variables?.mc_version ?? '1.21.3'), build: '#190', warnings: body.network ? ['La copia de pruebas es visible desde otros equipos de la red.'] : [], user: c.user.username, created_at: iso(), promoted_at: null };
		m.copies = [copy, ...m.copies];
		const t = startTask(c, inst.id, 'minecraft.staging', { ref: copy.id, total: 100, steps: ['Copiando archivos', 'Preparando el puerto'], onDone: () => (copy.state = 'ready') });
		return c.json(202, { copy, task: { id: t.id } });
	}
	if ((g = /^staging\/([^/]+)\/promote$/.exec(rest)) && method === 'POST') {
		if (!admin) return c.fail(403, 'forbidden', 'solo un administrador promueve copias de prueba');
		const copy = m.copies.find((x) => x.id === g![1]);
		if (!copy) return c.fail(404, 'not_found', 'esa copia de prueba no existe');
		const risks = body.world ? [risk('world-overwrite', 'confirm', `Se sobrescribe el mundo de «${inst.name}»`, 'El mundo original se sustituye por el de la copia. Se guarda una copia completa antes, pero lo jugado desde entonces se pierde.')] : [];
		if (body.dry_run) return c.json(200, preview('promote', `Aplicar «${copy.name}» en el original`, [{ action: 'update', name: 'Plugins y ajustes', detail: 'de la copia al original' }], risks));
		const bad = checkRisks(c, body, risks);
		if (bad) return bad;
		return startUpdate(c, inst, m, { ...body, kind: 'promote' }, `Aplicar «${copy.name}» en el original`, false);
	}
	if ((g = /^staging\/([^/]+)$/.exec(rest)) && method === 'DELETE') {
		if (!admin) return c.fail(403, 'forbidden', 'solo un administrador descarta copias de prueba');
		m.copies = m.copies.filter((x) => x.id !== g![1]);
		return c.json(204);
	}

	/* ---------- Rendimiento ---------- */
	if (rest === 'performance' && method === 'GET') {
		const online = inst.state === 'running';
		return c.json(200, { spark: m.sparkInstalled ? 'installed' : 'missing', note: m.sparkInstalled ? 'Spark está instalado como plugin.' : 'Spark no está instalado; Colmena mide con lo que tiene.', online, tps: online ? 19.6 : null, mspt: online ? 31.4 : null, reports: [...m.reports].sort((a, b) => b.at.localeCompare(a.at)), upload_notice: 'El informe se sube a spark.lucko.me y lo puede ver cualquiera que tenga el enlace. Incluye nombres de plugins, ajustes y jugadores conectados.' });
	}
	if (rest === 'performance/install' && method === 'POST') {
		if (!operate) return c.fail(403, 'forbidden', 'tu rol solo puede mirar');
		if (!c.user.can_modify) return c.fail(403, 'forbidden', NO_MODIFY);
		const risks = [risk('spark-plugin', 'confirm', 'Se instala un plugin nuevo', 'Spark se descarga de Modrinth y queda en la carpeta de plugins. Es de código abierto, pero es código que se ejecuta dentro de tu servidor.', ['spark 1.10'])];
		if (body.dry_run) return c.json(200, preview('content', 'Instalar Spark', [{ action: 'add', name: 'spark', to: '1.10' }], risks, ['El servidor se apaga y se hace una copia completa antes.']));
		const bad = checkRisks(c, body, risks);
		if (bad) return bad;
		return startUpdate(c, inst, m, { ...body, kind: 'content' }, 'Instalar Spark', false, () => (m.sparkInstalled = true));
	}
	if (rest === 'performance/profile' && method === 'POST') {
		if (!operate) return c.fail(403, 'forbidden', 'tu rol solo puede mirar');
		if (inst.state !== 'running') return c.fail(409, 'conflict', 'enciende el servidor antes: solo se puede medir en marcha');
		if (body.share && !body.accept_upload) return c.fail(409, 'upload_notice', 'hay que aceptar el aviso antes de subir el perfil');
		const id = rid(8);
		const t = startTask(c, inst.id, 'minecraft.profile', {
			ref: id, total: 100, steps: ['Midiendo', 'Guardando el informe'],
			onDone: () => m.reports.push({ id, source: m.sparkInstalled ? 'spark' : 'colmena', at: iso(), seconds: body.seconds ?? 30, user: c.user.username, tps: { last_5s: 18.2, last_10s: 18.4, last_1m: 18.9, last_5m: 19.1, last_15m: 19.2 }, ticks: { min: 4, median: 12, p95: 34, max: 120 }, cpu: null, memory: { used_mb: 2100, max_mb: 4096, percent: 51 }, players: 3, state: 'warn', title: 'Algunos picos de retraso', advice: ['Baja la distancia de simulación a 8 si los picos molestan.'], incidents: [], file: `spark/profile-${id}.sparkprofile`, link: body.share ? `https://spark.lucko.me/${id}` : '' })
		});
		return c.json(202, { id: t.id });
	}

	/* ---------- Reinicios programados ---------- */
	if (rest === 'restart') {
		if (method === 'GET') return c.json(200, { operation: m.restart });
		if (!operate) return c.fail(403, 'forbidden', 'tu rol solo puede mirar');
		if (method === 'DELETE') {
			if (m.restart) m.restart = { ...m.restart, phase: 'canceled', finished_at: iso() };
			c.emit(inst.id, { type: 'restart', restart: m.restart });
			return c.json(200, { operation: m.restart });
		}
		if (method === 'POST') {
			const fail = body.seconds === 7;
			const op = (phase: string, error = '') => ({ action: body.action ?? 'restart', mode: body.mode ?? 'countdown', phase, until: null, players: inst.players ?? 0, error, user: c.user.username, started_at: iso(), finished_at: ['done', 'failed', 'canceled'].includes(phase) ? iso() : null });
			m.restart = op('countdown');
			setTimeout(() => {
				m.restart = fail ? op('failed', 'El servidor no volvió a arrancar en 90 s: mira la consola.') : op('done');
				c.emit(inst.id, { type: 'restart', restart: m.restart });
			}, 1500);
			return c.json(202, { operation: m.restart });
		}
	}
	return null;
}

function startUpdate(c: Ctx, inst: any, m: Mem, body: any, title: string, autoRevert: boolean, after?: () => void): Response {
	const u: any = {
		id: `up-${rid(6)}`, kind: body.kind, title, status: 'running', phase: 'applying', auto_revert: body.auto_revert !== false, changes: [], accepted: body.accept ?? [], backup_id: `bk-${rid(5)}`,
		check: null, error: '', user: c.user.username, created_at: iso(), finished_at: null, reverted_at: null, reverted_by: '', revert_check: null,
		before: { variables: null, software: 'paper', mc_version: String(inst.variables?.mc_version ?? '1.21.3'), build: '#190', online: inst.state === 'running' }, changed: true, task: '', revertible: false, revert_note: ''
	};
	m.updates = [u, ...m.updates];
	const t = startTask(c, inst.id, 'minecraft.update', {
		ref: u.id, total: 100, steps: ['Apagando', 'Copia de seguridad', 'Aplicando el cambio', 'Comprobando que arranca'],
		onDone: () => {
			u.finished_at = iso();
			if (autoRevert) {
				u.status = 'reverted';
				u.reverted_at = iso();
				u.reverted_by = SYSTEM;
				u.error = 'No arrancó limpio tras el cambio: Colmena volvió atrás sola.';
				u.check = { ok: false, ready: false, seconds: 90, incidents: [], findings: [], error: 'se agotó el tiempo' };
			} else {
				u.status = 'done';
				u.check = { ok: true, ready: true, seconds: 37, incidents: [], findings: [], error: '' };
				after?.();
			}
		}
	});
	return c.json(202, { update: { ...u }, task: { id: t.id } });
}
