import { describe, expect, it } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import { emptyDraft } from '../src/lib/minecraft/create';
import { defaultSelection, emptyPlanForm, itemsToSend, planAnswers, planCreateBody, planExpired, safeHref, wizardFromPlan } from '../src/lib/minecraft/planner';
import { cleanText, oneLine } from '../src/lib/minecraft/text';
import type { PlanDraft } from '../src/lib/minecraft/types';

describe('texto de fuera', () => {
	it('quita los caracteres de control y los que reordenan o esconden texto, y corta lo enorme', () => {
		expect(cleanText('a\u0000b\u202Ec\u200Bd\r\ne')).toBe('abcd\ne');
		expect(cleanText('x'.repeat(50_000)).length).toBe(20_000);
		expect(cleanText(null)).toBe('');
		expect(cleanText(42)).toBe('');
	});
	it('una línea suelta no lleva saltos ni pasa del máximo', () => {
		expect(oneLine('a\n\n  b\tc', 50)).toBe('a b c');
		expect(oneLine('x'.repeat(500), 20)).toHaveLength(20);
	});
	it('la ficha solo es un enlace si es https y de una tienda conocida', () => {
		expect(safeHref('https://modrinth.com/plugin/chunky')).toBe('https://modrinth.com/plugin/chunky');
		for (const bad of ['javascript:alert(1)', 'data:text/html,<script>', 'http://modrinth.com/x', 'https://evil.example/x', 'https://modrinth.com.evil.example/x', 'https://user:pw@modrinth.com/x', 'https://modrinth.com:8443/x', '', null, 42]) {
			expect(safeHref(bad)).toBeNull();
		}
	});

});

describe('borrador del plan', () => {
	const draft: PlanDraft = {
		id: 'd1', kind: 'plugins', software: 'paper', software_name: 'Paper', mc_version: '1.21.4', java_major: 21, ram_mb: 3072, players: 6, max_players: 8, difficulty: 'hard', gamemode: 'creative',
		items: [
			{ id: 'ess', source: 'modrinth', name: 'EssentialsX', version: '2', requested: true, why: 'x' },
			{ id: 'wg', source: 'modrinth', name: 'WorldGuard', version: '7', requested: true, why: 'x' },
			{ id: 'we', source: 'modrinth', name: 'WorldEdit', version: '7', requested: false, why: 'lo necesita WorldGuard' }
		],
		dropped: [], notes: [], summary: 's', expires_at: new Date(Date.now() + 3_600_000).toISOString()
	};
	it('las respuestas solo llevan lo que la persona dijo', () => {
		expect(planAnswers({ ...emptyPlanForm(), kind: 'plugins', players: 5 })).toEqual({ kind: 'plugins', players: 5 });
		expect(planAnswers(emptyPlanForm())).toEqual({});
		expect(planAnswers({ ...emptyPlanForm(), players: 9999 }).players).toBe(500);
	});
	it('las casillas empiezan con lo pedido; las dependencias no son casilla y van solas', () => {
		expect(defaultSelection(draft)).toEqual(['ess', 'wg']);
		expect(itemsToSend(draft, new Set(['ess']))).toEqual(['ess']);
		expect(itemsToSend(draft, new Set())).toEqual([]);
		expect(itemsToSend(draft, new Set(['we']))).toEqual([]);
	});
	it('el borrador caduca a las 2 horas', () => {
		expect(planExpired(draft)).toBe(false);
		expect(planExpired({ ...draft, expires_at: new Date(Date.now() - 1000).toISOString() })).toBe(true);
	});
	it('rellena el asistente de creación pero no el EULA ni el nombre que ya había', () => {
		const w = wizardFromPlan(emptyDraft(), draft, 'plugins');
		expect(w).toMatchObject({ kind: 'plugins', software: 'paper', version: '1.21.4', ram_mb: 3072, max_players: 8, difficulty: 'hard', gamemode: 'creative', eula: false });
		expect(w.name).toContain('Paper');
		expect(wizardFromPlan({ ...emptyDraft(), name: 'Mi casa' }, draft, 'plugins').name).toBe('Mi casa');
		expect(wizardFromPlan(emptyDraft(), { ...draft, difficulty: 'raro', gamemode: 'spectator' }, 'plugins')).toMatchObject({ difficulty: 'normal', gamemode: 'survival' });
	});
	it('el cuerpo de crear lleva la casilla del EULA solo si la persona la marcó', () => {
		const w = { ...emptyDraft(), name: ' Casa ', ram_mb: 4096, port: 25570 };
		expect(planCreateBody(w, draft, new Set(['ess']))).toEqual({ name: 'Casa', eula_accepted: false, items: ['ess'], ram_mb: 4096, port: 25570, whitelist: false });
		expect(planCreateBody({ ...w, eula: true }, draft, new Set()).eula_accepted).toBe(true);
	});
});

describe('maqueta de la guía', () => {
	it('propone un plan y crea el servidor con él', async () => {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		const { mockFetch } = await import('../src/lib/mock');
		const api = createHttpBackend(mockFetch as unknown as typeof fetch);
		expect((await api.mcPlanGuide()).questions.map((q) => q.key)).toEqual(['kind', 'style', 'players', 'mc_version']);
		const d = await api.mcPlanDraft({ kind: 'plugins', players: 5 });
		expect(d.items.length).toBeGreaterThan(0);
		const made = await api.mcPlanCreate(d.id, planCreateBody({ ...emptyDraft(), name: 'Guiado', eula: true, ram_mb: 3072, port: 25591 }, d, new Set(defaultSelection(d))));
		expect(made.instance.name).toBe('Guiado');
		expect(made.task).not.toBeNull();
	});
});
