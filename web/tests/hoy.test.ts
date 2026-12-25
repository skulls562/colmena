import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import en from '../src/lib/i18n/en';
import es from '../src/lib/i18n/es';
import { setLocale, t, type MessageKey } from '../src/lib/i18n';
import { defaultSelected, hasGate, HOY_LINES, lastLines, summarizeBackups } from '../src/lib/hoy';
import type { Backup, LogLine } from '../src/lib/types';

afterEach(() => setLocale('es'));

const bk = (o: Partial<Backup>): Backup => ({
	id: 'b', name: 'b', status: 'ready', reason: 'manual', format: 'zip', hot: false, pinned: false, size: 1000, content_size: 1000, files: 1, sha256: '', warnings: [], error: '', user: '',
	created_at: '2026-12-24T10:00:00Z', finished_at: '2026-12-24T10:01:00Z', verified: null, ...o
});

describe('/hoy: lógica', () => {
	it('elige primero una instancia en marcha, si no la primera', () => {
		expect(defaultSelected([{ id: 'a', state: 'stopped' }, { id: 'b', state: 'running' }])).toBe('b');
		expect(defaultSelected([{ id: 'a', state: 'stopped' }])).toBe('a');
		expect(defaultSelected([])).toBe('');
	});
	it('solo Minecraft tiene portería', () => {
		expect(hasGate({ template: 'minecraft-java' })).toBe(true);
		expect(hasGate({ template: 'otro-juego' })).toBe(false);
	});
	it('la consola enseña como mucho las últimas 20 líneas y no muta la lista', () => {
		const all: LogLine[] = Array.from({ length: 50 }, (_, i) => ({ id: i, ts: i, level: 'info', text: `l${i}` }));
		const out = lastLines(all);
		expect(out).toHaveLength(HOY_LINES);
		expect(out[0].id).toBe(30);
		expect(out.at(-1)?.id).toBe(49);
		expect(all).toHaveLength(50);
	});
	it('resume copias: total, última buena y si la última falló', () => {
		const s = summarizeBackups([
			bk({ id: '1', size: 2000, finished_at: '2026-12-23T10:00:00Z' }),
			bk({ id: '2', size: 3000, finished_at: '2026-12-24T10:00:00Z' }),
			bk({ id: '3', status: 'failed', size: 0, finished_at: '2026-12-24T11:00:00Z' }),
			bk({ id: '4', status: 'running', size: 0, finished_at: null })
		]);
		expect(s.count).toBe(2);
		expect(s.totalBytes).toBe(5000);
		expect(s.lastOkAt).toBe('2026-12-24T10:00:00Z');
		expect(s.lastFailed).toBe(true);
		expect(summarizeBackups([])).toEqual({ count: 0, totalBytes: 0, lastOkAt: null, lastFailed: false });
	});
});

describe('/hoy: textos en los dos idiomas', () => {
	const src = readFileSync(new URL('../src/routes/hoy/+page.svelte', import.meta.url), 'utf8') + readFileSync(new URL('../src/lib/components/BottomNav.svelte', import.meta.url), 'utf8') + readFileSync(new URL('../src/lib/components/UpdateBanner.svelte', import.meta.url), 'utf8') + readFileSync(new URL('../src/lib/components/LanguageSelect.svelte', import.meta.url), 'utf8');
	const used = [...new Set([...src.matchAll(/\bt\(\s*(?:'([\w.]+)'|`([\w.]+)\$\{)/g)].map((m) => m[1] ?? m[2]))];
	it('todas las claves que usa la vista existen en español e inglés', () => {
		expect(used.length).toBeGreaterThan(20);
		const staticKeys = used.filter((k) => !k.endsWith('.'));
		expect(staticKeys.filter((k) => !(k in es))).toEqual([]);
		expect(staticKeys.filter((k) => !(k in en))).toEqual([]);
	});
	it('el inglés y el español de «hoy.*» difieren y llevan los mismos marcadores', () => {
		const keys = Object.keys(es).filter((k) => k.startsWith('hoy.') || k.startsWith('pwa.'));
		expect(keys.length).toBeGreaterThan(40);
		for (const k of keys) {
			const a = (es as Record<string, string>)[k];
			const b = (en as Record<string, string>)[k];
			expect(b, k).toBeTruthy();
			expect(b, k).not.toBe(a);
			expect([...b.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort(), k).toEqual([...a.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort());
		}
	});
	it('cambia el título y el plural al cambiar de idioma', () => {
		expect(t('hoy.title')).toBe('Hoy');
		expect(t('hoy.players', { n: 1 })).toBe('1 jugador conectado');
		setLocale('en');
		expect(t('hoy.title' as MessageKey)).toBe('Today');
		expect(t('hoy.players', { n: 1 })).toBe('1 player online');
		expect(t('hoy.players', { n: 3 })).toBe('3 players online');
		expect(t('pwa.updateTitle')).toBe('A new version is available');
	});
});

describe('/hoy: usa solo rutas que ya existen en docs/API.md', () => {
	const res = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
	function harness(body: unknown) {
		const f = vi.fn(async () => res(body));
		const api = createHttpBackend(f as unknown as typeof fetch, '', null);
		return { api, calls: () => f.mock.calls.map((c) => c as unknown as [string, RequestInit]) };
	}
	it('lee la portería y las solicitudes, y las acepta o rechaza por sus rutas documentadas', async () => {
		const h = harness({ requests: [] });
		await h.api.mcAccessRequests('k3f9x2m7qa');
		await h.api.mcAccessDecide('k3f9x2m7qa', 'p4v8n1c6zt', true);
		await h.api.mcAccessDecide('k3f9x2m7qa', 'p4v8n1c6zt', false);
		const [a, b, c] = h.calls();
		expect([a[0], a[1].method]).toEqual(['/api/instances/k3f9x2m7qa/access/requests', 'GET']);
		expect([b[0], b[1].method]).toEqual(['/api/instances/k3f9x2m7qa/access/requests/p4v8n1c6zt/approve', 'POST']);
		expect([c[0], c[1].method]).toEqual(['/api/instances/k3f9x2m7qa/access/requests/p4v8n1c6zt/reject', 'POST']);
	});
	it('enciende y apaga por las rutas de acciones y lista las copias', async () => {
		const h = harness([]);
		await h.api.listBackups('k3f9x2m7qa');
		const [a] = h.calls();
		expect(a[0]).toBe('/api/instances/k3f9x2m7qa/backups');
		const g = vi.fn(async () => res({ id: 'k3f9x2m7qa', name: 'x', template: 'minecraft-java', state: 'running' }));
		const api = createHttpBackend(g as unknown as typeof fetch, '', null);
		await api.instanceAction('k3f9x2m7qa', 'stop').catch(() => {});
		await api.instanceAction('k3f9x2m7qa', 'start').catch(() => {});
		expect(g.mock.calls.map((c) => (c as unknown as [string, RequestInit])[0])).toEqual(['/api/instances/k3f9x2m7qa/stop', '/api/instances/k3f9x2m7qa/start']);
	});
});
