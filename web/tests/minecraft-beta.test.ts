import { readFileSync } from 'node:fs';
import { describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import es from '../src/lib/i18n/es';
import { clearInvite, parseStagingPort, revertConfirmation, safeSparkLink } from '../src/lib/minecraft/guards';
import { dismissRestartOp, isRestartProblem, restartState, setRestartOp } from '../src/lib/minecraft/restartState.svelte';
import { createFollower, finalOutcome, hasUpdateInFlight, updateOutcome } from '../src/lib/minecraft/taskFollow';
import type { McRestartOp } from '../src/lib/minecraft/types';
import type { Task } from '../src/lib/types';

const task = (o: Partial<Task>): Task => ({ id: 't1', kind: 'minecraft.update', status: 'running', step: '', done: 0, total: 0, message: '', error: '', ref: 'u1', user: 'admin', created_at: '2026-12-24T10:00:00Z', finished_at: null, ...o });
const src = (p: string) => readFileSync(new URL(`../src/lib/components/mc/${p}`, import.meta.url), 'utf8');

describe('deshacer una actualización', () => {
	const entry = { title: 'Paper 1.21.1 → 1.21.3', created_at: '2026-12-20T15:04:00.000Z', revert_note: 'El servidor vuelve a como estaba el 2026-12-20 15:04 UTC, también el mundo: se pierde lo jugado.', changed: true };

	it('el cuerpo de la confirmación es la nota del servidor, con título y fecha', () => {
		const r = revertConfirmation(entry, 'Mi servidor', 'Restaura la copia previa.');
		expect(r.body).toContain('«Paper 1.21.1 → 1.21.3»');
		expect(r.body).toContain('2026-12-20 15:04 UTC');
		expect(r.body).toContain('se pierde lo jugado');
		expect(r.body).not.toContain('Restaura la copia previa');
	});
	it('si el cambio tocó los archivos hay que escribir el nombre de la instancia', () => {
		expect(revertConfirmation(entry, 'Mi servidor', '').requireText).toBe('Mi servidor');
		expect(revertConfirmation({ ...entry, changed: false }, 'Mi servidor', '').requireText).toBe('');
	});
	it('sin nota del servidor usa el texto de reserva', () => {
		expect(revertConfirmation({ ...entry, revert_note: '  ' }, 'x', 'Restaura la copia previa.').body).toContain('Restaura la copia previa.');
	});
	it('la pantalla usa la confirmación fuerte', () => {
		const s = src('McUpdates.svelte');
		expect(s).toContain('revertConfirmation(');
		expect(s).toContain('requireText={revertAsk.requireText}');
	});
});

describe('mundos: el reemplazo siempre pasa por la confirmación del 409', () => {
	it('no hay casilla «Reemplazar si ya existe» ni texto para ella', () => {
		const s = src('McWorlds.svelte');
		expect(s).not.toContain('uploadReplace}');
		expect(s).not.toContain('bind:checked={uploadReplace}');
		expect(s).toContain('startWorldUpload(file, false,');
		expect('mc.wd.uploadReplace' in es).toBe(false);
	});
	it('la confirmación enseña lo que dijo el servidor, que nombra el mundo', () => {
		const s = src('McWorlds.svelte');
		expect(s).toContain("replaceMsg = tSavedError(e.message)");
		expect(s).toContain("t('mc.wd.uploadReplaceNamed', { msg: replaceMsg })");
	});
	it('si el mundo de destino ya existe se pide la confirmación antes de enviar el archivo (un 409 tardío llega al navegador como corte de red)', () => {
		const s = src('McWorlds.svelte');
		const fn = s.slice(s.indexOf('async function startWorldUpload'), s.indexOf('function onWorldFile'));
		expect(fn.indexOf("t('mc.wd.willReplace'")).toBeGreaterThan(-1);
		expect(fn.indexOf("t('mc.wd.willReplace'")).toBeLessThan(fn.indexOf('api.mcWorldUpload'));
		expect(es['mc.wd.willReplace']).toContain('{name}');
	});
});

describe('spark', () => {
	it('solo se pinta un enlace de https://spark.lucko.me/', () => {
		expect(safeSparkLink('https://spark.lucko.me/AbCdEf1234')).toBe('https://spark.lucko.me/AbCdEf1234');
		for (const bad of ['', 'http://spark.lucko.me/x', 'javascript:alert(1)', 'https://spark.lucko.me.evil.example/x', 'https://spark.lucko.me@evil.example/x', 'https://evil.example/https://spark.lucko.me/x', 'https://spark.lucko.me', undefined, null, 42]) {
			expect(safeSparkLink(bad)).toBeNull();
		}
	});
	it('la vista previa pide aceptar cada riesgo, avisa del apagado y del plugin nuevo', () => {
		const s = src('McPerformance.svelte');
		expect(s).toContain('sparkPreview.risks');
		expect(s).toContain('bind:checked={sparkAccepted[risk.id]}');
		expect(s).toContain('accept: sparkConfirm.map');
		expect(s).toContain("t('mc.pf.installWarn')");
		expect(es['mc.pf.installWarn']).toMatch(/apaga/);
		expect(es['mc.pf.installWarn']).toMatch(/copia de seguridad/);
		expect(es['mc.pf.installWarn']).toMatch(/plugin o mod/);
		expect(s).toContain('safeSparkLink(r.link)');
	});
});

describe('seguimiento de tareas', () => {
	function harness(lists: Task[][]) {
		const jobs: (() => void)[] = [];
		let n = 0;
		const finished: Task[] = [];
		const actives: number[] = [];
		const f = createFollower({
			list: async () => lists[Math.min(n++, lists.length - 1)],
			onActive: (a) => actives.push(a.length),
			onFinished: (t) => finished.push(t),
			idleTicks: 2,
			schedule: (fn) => {
				jobs.push(fn);
				return () => jobs.splice(jobs.indexOf(fn), 1);
			}
		});
		const step = async () => {
			const j = jobs.shift();
			j?.();
			await new Promise((r) => setTimeout(r, 0));
		};
		return { f, finished, actives, step, jobs: () => jobs.length };
	}

	it('avisa cuando una tarea en marcha termina y se para solo al quedar quieto', async () => {
		const h = harness([[task({ status: 'running' })], [task({ status: 'done', finished_at: 'x' })], [task({ status: 'done' })], [task({ status: 'done' })]]);
		h.f.poke();
		expect(h.f.running).toBe(true);
		await h.step();
		expect(h.finished).toHaveLength(0);
		await h.step();
		expect(h.finished.map((t) => t.status)).toEqual(['done']);
		await h.step();
		await h.step();
		expect(h.f.running).toBe(false);
		expect(h.jobs()).toBe(0);
		expect(h.actives[0]).toBe(1);
		expect(h.actives.at(-1)).toBe(0);
	});
	it('una tarea fallida llega a onFinished con su error y las de otra clase se ignoran', async () => {
		const h = harness([[task({ status: 'running' }), task({ id: 'x', kind: 'backup', status: 'running' })], [task({ status: 'failed', error: 'no arrancó' }), task({ id: 'x', kind: 'backup', status: 'done' })]]);
		h.f.poke();
		await h.step();
		await h.step();
		expect(h.finished).toHaveLength(1);
		expect(h.finished[0]).toMatchObject({ status: 'failed', error: 'no arrancó' });
	});
	it('si la tarea desaparece de la lista también cuenta como terminada', async () => {
		const h = harness([[task({})], []]);
		h.f.poke();
		await h.step();
		await h.step();
		expect(h.finished).toHaveLength(1);
	});
	it('stop() cancela y no vuelve a preguntar', async () => {
		const h = harness([[task({})]]);
		h.f.poke();
		h.f.stop();
		expect(h.jobs()).toBe(0);
		h.f.poke();
		expect(h.jobs()).toBe(0);
	});
	it('reconoce el resultado, también una marcha atrás hecha por Colmena', () => {
		expect(finalOutcome({ status: 'done' })).toBe('done');
		expect(finalOutcome({ status: 'failed' })).toBe('failed');
		expect(finalOutcome({ status: 'reverted', reverted_by: '(colmena)' })).toBe('auto_reverted');
		expect(finalOutcome({ status: 'reverted', reverted_by: 'admin' })).toBe('reverted');
		expect(finalOutcome({ status: 'running' })).toBeNull();
		expect(updateOutcome({ status: 'running' }, { status: 'reverted', reverted_by: '(colmena)' })).toBe('auto_reverted');
		expect(updateOutcome({ status: 'reverting' }, { status: 'reverted', reverted_by: '(colmena)' })).toBe('reverted');
		expect(updateOutcome({ status: 'done' }, { status: 'done' })).toBeNull();
		expect(updateOutcome(undefined, { status: 'done' })).toBeNull();
	});
	it('hay algo en marcha si el historial tiene un cambio en curso o con tarea', () => {
		expect(hasUpdateInFlight([{ status: 'done' }, { status: 'reverting' }])).toBe(true);
		expect(hasUpdateInFlight([{ status: 'done', task: 't9' }])).toBe(true);
		expect(hasUpdateInFlight([{ status: 'done' }, { status: 'failed' }])).toBe(false);
	});
	it('Actualizaciones, Pruebas y Rendimiento se enganchan a la tarea', () => {
		for (const f of ['McUpdates.svelte', 'McStaging.svelte', 'McPerformance.svelte']) {
			const s = src(f);
			expect(s, f).toContain('createFollower(');
			expect(s, f).toContain('McTaskLive');
			expect(s, f).toContain('follower');
		}
	});
});

describe('copias de prueba', () => {
	it('el puerto vacío es automático y si no, de 1024 a 65535', () => {
		expect(parseStagingPort('')).toEqual({ ok: true, port: null });
		expect(parseStagingPort(25590)).toEqual({ ok: true, port: 25590 });
		for (const bad of ['80', '1023', '65536', 'abc', '2.5', '-3']) expect(parseStagingPort(bad)).toEqual({ ok: false });
	});
	it('promover borra la vista previa antes de pedir y no asigna la copia hasta que llega la respuesta', () => {
		const s = src('McStaging.svelte');
		const fn = s.slice(s.indexOf('async function askPromote'), s.indexOf('async function doPromote'));
		expect(fn.indexOf('preview = null')).toBeGreaterThan(-1);
		expect(fn.indexOf('preview = null')).toBeLessThan(fn.indexOf('await api.mcStagingPromotePreview'));
		expect(fn.indexOf('promoteCopy = c')).toBeGreaterThan(fn.indexOf('await api.mcStagingPromotePreview'));
		// si falla, no queda ninguna copia ni riesgos a medias
		expect(fn.slice(fn.indexOf('catch'))).toContain('promoteCopy = null');
	});
	it('el placeholder del puerto sale de i18n y se avisa de que la copia queda visible en la red', () => {
		const s = src('McStaging.svelte');
		expect(s).not.toContain('placeholder="auto"');
		expect(s).toContain("placeholder={t('mc.st.portAuto')}");
		expect(s).toContain("t('mc.st.networkWarn')");
		expect(es['mc.st.networkWarn']).toMatch(/visible en tu red/);
	});
});

describe('reinicio fallido o cancelado', () => {
	const op = (phase: McRestartOp['phase'], error = ''): McRestartOp => ({ action: 'restart', mode: 'countdown', phase, until: null, players: 0, error, user: 'admin', started_at: '2026-12-24T10:00:00Z', finished_at: null });

	it('un fallo no desaparece cuando el servidor deja de mandar la operación', () => {
		setRestartOp('a', op('countdown'));
		setRestartOp('a', op('failed', 'no arrancó'));
		expect(isRestartProblem(restartState.byId.a)).toBe(true);
		setRestartOp('a', null);
		expect(restartState.byId.a?.error).toBe('no arrancó');
		dismissRestartOp('a');
		expect(restartState.byId.a).toBeNull();
	});
	it('cancelado se queda igual; una operación nueva sí lo sustituye', () => {
		setRestartOp('b', op('canceled'));
		setRestartOp('b', null);
		expect(restartState.byId.b?.phase).toBe('canceled');
		setRestartOp('b', op('countdown'));
		expect(restartState.byId.b?.phase).toBe('countdown');
	});
	it('un reinicio que acaba bien no deja aviso', () => {
		setRestartOp('c', op('done'));
		setRestartOp('c', null);
		expect(restartState.byId.c).toBeNull();
	});
	it('la ficha del servidor enseña el banner con descartar', () => {
		const s = src('McInstance.svelte');
		expect(s).toContain('restartProblem');
		expect(s).toContain('dismissRestartOp(inst.id)');
	});
	it('el diálogo ya no tiene el ternario muerto y no ofrece cuenta atrás larga sin nadie dentro', () => {
		const s = src('McRestartDialog.svelte');
		expect(s).not.toContain("? 'countdown' : 'countdown'");
		expect(s).toContain('const empty = $derived(inst.players === 0)');
		expect(s).toContain('showSeconds');
	});
});

describe('ficha de invitar', () => {
	it('al cerrar se limpia la ficha con el código de invitación', () => {
		expect(clearInvite()).toEqual({ card: null, error: null, label: '' });
		const s = src('McInviteCard.svelte');
		expect(s).toContain('clearInvite()');
		expect(s).toContain('if (!open)');
	});
});

describe('maqueta de actualizaciones, pruebas, rendimiento y reinicios', { timeout: 20_000 }, () => {
	async function mockApi() {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		const { mockFetch } = await import('../src/lib/mock');
		return createHttpBackend(mockFetch as unknown as typeof fetch);
	}
	const id = 'k3f9x2m7qa';

	it('el historial trae revert_note y solo el más nuevo se puede deshacer', async () => {
		const api = await mockApi();
		const v = await api.mcUpdates(id);
		const [newest, older] = v.updates;
		expect(newest.revertible).toBe(true);
		expect(newest.revert_note).toContain('también el mundo');
		expect(older.revertible).toBe(false);
		expect(older.revert_note).toContain('cambios posteriores');
	});
	it('instalar spark exige aceptar el riesgo y deja el informe nuevo al terminar la tarea', async () => {
		vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
		try {
			const api = await mockApi();
			const pv = await api.mcPerformanceInstallPreview(id);
			expect(pv.risks.some((r) => r.level === 'confirm')).toBe(true);
			await expect(api.mcPerformanceInstall(id, { auto_revert: true })).rejects.toMatchObject({ status: 409 });
			const started = await api.mcPerformanceInstall(id, { auto_revert: true, accept: pv.risks.filter((r) => r.level === 'confirm').map((r) => r.id) });
			expect((await api.listTasks(id))[0]).toMatchObject({ kind: 'minecraft.update', status: 'running' });
			await vi.advanceTimersByTimeAsync(5000);
			expect((await api.listTasks(id))[0].status).toBe('done');
			expect((await api.mcPerformance(id)).spark).toBe('installed');
			expect((await api.mcUpdateGet(id, started.update.id)).status).toBe('done');
		} finally {
			vi.useRealTimers();
		}
	});
	it('actualizar a una versión que no arranca vuelve atrás sola y se sabe por reverted_by', async () => {
		vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
		try {
			const api = await mockApi();
			const pv = await api.mcUpdatePreview(id, { kind: 'server', mc_version: '1.20.4' });
			const s = await api.mcUpdateStart(id, { kind: 'server', mc_version: '1.20.4', auto_revert: true, accept: pv.risks.filter((r) => r.level === 'confirm').map((r) => r.id) });
			expect(s.update.status).toBe('running');
			await vi.advanceTimersByTimeAsync(5000);
			const done = await api.mcUpdateGet(id, s.update.id);
			expect(finalOutcome(done)).toBe('auto_reverted');
		} finally {
			vi.useRealTimers();
		}
	});
	it('revertir lanza una tarea y deja la actualización como revertida', async () => {
		vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
		try {
			const api = await mockApi();
			const target = (await api.mcUpdates(id)).updates.find((u) => u.revertible)!;
			const r = await api.mcUpdateRevert(id, target.id);
			expect(r.id).toBeTruthy();
			expect((await api.mcUpdates(id)).updates.find((u) => u.id === target.id)).toMatchObject({ status: 'reverting', revertible: false });
			await vi.advanceTimersByTimeAsync(5000);
			expect((await api.mcUpdates(id)).updates.find((u) => u.id === target.id)!.status).toBe('reverted');
		} finally {
			vi.useRealTimers();
		}
	});
	it('promover con el mundo pide aceptar el riesgo; el informe con enlace ajeno se descarta al pintar', async () => {
		const api = await mockApi();
		const copy = (await api.mcStagingCreate(id, { name: 'Pruebas', network: true })).copy;
		expect(copy.warnings.length).toBeGreaterThan(0);
		const pv = await api.mcStagingPromotePreview(id, copy.id, { world: true });
		expect(pv.risks.map((r) => r.level)).toContain('confirm');
		await expect(api.mcStagingPromote(id, copy.id, { world: true })).rejects.toMatchObject({ status: 409 });
		const links = (await api.mcPerformance(id)).reports.map((r) => safeSparkLink(r.link));
		expect(links).toContain(null);
		expect(links.some((l) => l?.startsWith('https://spark.lucko.me/'))).toBe(true);
	});
});
