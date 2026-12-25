import { describe, expect, it } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import {
	budgetShare,
	cleanText,
	defaultSelection,
	DEFAULT_URLS,
	formatTokens,
	formFromSettings,
	itemsToSend,
	keyWillBeLost,
	needsAllowLan,
	needsConfirm,
	normalizeDraft,
	normalizeExplanation,
	normalizeMessages,
	newFixes,
	normalizeProposal,
	oneLine,
	openProposals,
	planAnswers,
	planCreateBody,
	planExpired,
	proposalBlock,
	reachOf,
	safeHref,
	settingsBody,
	settingsDirty,
	textParagraphs,
	textSegments,
	validateSettings,
	withProposalState,
	wizardFromPlan,
	emptyPlanForm
} from '../src/lib/minecraft/assistant';
import { emptyDraft } from '../src/lib/minecraft/create';
import type { AssistantMessage, AssistantProposal, AssistantSettings, PlanDraft } from '../src/lib/minecraft/types';

const proposal = (over: Partial<AssistantProposal> = {}): AssistantProposal => ({ id: 'p1', kind: 'action', title: 't', detail: 'd', command: 'say hola', state: 'open', danger: false, admin_only: false, available: true, ...over });
const who = { operate: true, modify: true, admin: false };

describe('texto del modelo: siempre texto plano', () => {
	it('una etiqueta HTML, un script y un controlador de eventos quedan como letras, sin segmentos especiales', () => {
		const evil = '<img src=x onerror="alert(1)"> <script>alert(2)</script> <a href="javascript:alert(3)">x</a>';
		const segs = textSegments(evil);
		expect(segs).toEqual([{ kind: 'text', text: evil }]);
	});
	it('un enlace Markdown, una imagen y una dirección suelta no se vuelven nada: son texto literal', () => {
		const s = '[Pulsa](javascript:alert(1)) ![p](https://evil.example/p.png) https://evil.example/robar';
		const segs = textSegments(s);
		expect(segs.every((x) => x.kind === 'text')).toBe(true);
		expect(segs.map((x) => x.text).join('')).toBe(s);
	});
	it('solo se reconocen **negritas** y `código`, y su contenido sigue siendo texto', () => {
		expect(textSegments('Sube a **6 GB** y usa `view-distance=8` ya')).toEqual([
			{ kind: 'text', text: 'Sube a ' },
			{ kind: 'bold', text: '6 GB' },
			{ kind: 'text', text: ' y usa ' },
			{ kind: 'code', text: 'view-distance=8' },
			{ kind: 'text', text: ' ya' }
		]);
		expect(textSegments('**<b>x</b>**')).toEqual([{ kind: 'bold', text: '<b>x</b>' }]);
	});
	it('quita los caracteres de control y los que reordenan o esconden texto, y corta lo enorme', () => {
		expect(cleanText('a\u0000b\u202Ec\u200Bd\r\ne')).toBe('abcd\ne');
		expect(cleanText('x'.repeat(50_000)).length).toBe(20_000);
		expect(cleanText(null)).toBe('');
		expect(cleanText(42)).toBe('');
	});
	it('los párrafos se separan por línea en blanco y un texto vacío no da ninguno', () => {
		expect(textParagraphs('uno\n\n\n\ndos')).toHaveLength(2);
		expect(textParagraphs('   ')).toEqual([]);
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

describe('propuestas', () => {
	it('se pueden aplicar solo si están abiertas, disponibles y la persona tiene el rol', () => {
		expect(proposalBlock(proposal(), who)).toBeNull();
		expect(proposalBlock(proposal({ state: 'applied' }), who)).toMatchObject({ kind: 'done' });
		expect(proposalBlock(proposal({ state: 'dismissed' }), who)).toMatchObject({ kind: 'dismissed' });
		expect(proposalBlock(proposal(), { operate: false, modify: false, admin: false })).toMatchObject({ kind: 'viewer' });
		const plain = { operate: true, modify: false, admin: false };
		for (const kind of ['install', 'remove'] as const) expect(proposalBlock(proposal({ kind }), plain)).toMatchObject({ kind: 'modify' });
		expect(proposalBlock(proposal({ kind: 'setting' }), plain)).toBeNull();
		expect(proposalBlock(proposal({ admin_only: true }), who)).toMatchObject({ kind: 'admin' });
		expect(proposalBlock(proposal({ admin_only: true }), { operate: true, modify: true, admin: true })).toBeNull();
		expect(proposalBlock(proposal({ available: false, why_not: 'apaga el servidor' }), who)).toEqual({ kind: 'unavailable', why: 'apaga el servidor' });
	});
	it('una clase desconocida o sin comando no tiene botón aunque venga «disponible»', () => {
		expect(proposalBlock(proposal({ kind: 'shell' as never }), { operate: true, modify: true, admin: true })).toMatchObject({ kind: 'unknown' });
		expect(proposalBlock(proposal({ command: '' }), { operate: true, modify: true, admin: true })).toMatchObject({ kind: 'unknown' });
	});
	it('instalar, quitar y subir de versión siempre se confirman, aunque el servidor no los marcara peligrosos', () => {
		for (const kind of ['install', 'remove', 'version'] as const) expect(needsConfirm(proposal({ kind, danger: false }))).toBe(true);
		expect(needsConfirm(proposal({ kind: 'setting' }))).toBe(false);
		expect(needsConfirm(proposal({ kind: 'action', danger: true }))).toBe(true);
	});
	it('cambiar el estado no muta la conversación y contar las abiertas ignora las resueltas', () => {
		const msgs: AssistantMessage[] = [{ id: 'm', role: 'assistant', text: 'x', at: '', proposals: [proposal(), proposal({ id: 'p2' })] }];
		const next = withProposalState(msgs, 'p1', 'applied');
		expect(msgs[0].proposals![0].state).toBe('open');
		expect(next[0].proposals!.map((p) => p.state)).toEqual(['applied', 'open']);
		expect(openProposals(next)).toBe(1);
	});
});

describe('lo que llega del servidor se lee con desconfianza', () => {
	it('un cuerpo con formas que no son las del contrato no rompe nada y solo deja lo válido', () => {
		const msgs = normalizeMessages([
			{ id: 'q', role: 'user', text: 12345, at: 'ayer' },
			{ id: 7, role: 'assistant', text: null },
			{ id: 'b', role: 'robot', text: 'hola\u202E', proposals: 'no soy un arreglo', notices: [{ x: 1 }, 'ok'], usage: { input_tokens: 'mucho', output_tokens: -4 } },
			{ role: 'assistant', text: 'sin id' },
			null,
			'texto'
		]);
		expect(msgs.map((m) => m.id)).toEqual(['q', 'b']);
		expect(msgs[0].text).toBe('');
		expect(msgs[1]).toMatchObject({ role: 'assistant', text: 'hola', notices: ['ok'], usage: { input_tokens: 0, output_tokens: 0 } });
		expect(normalizeMessages('no soy un arreglo')).toEqual([]);
		expect(normalizeMessages(undefined)).toEqual([]);
	});
	it('una propuesta sin id o sin comando no es una propuesta; el comando se conserva idéntico para poder devolverlo', () => {
		expect(normalizeProposal({ id: 'p' })).toBeNull();
		expect(normalizeProposal({ command: 'x' })).toBeNull();
		expect(normalizeProposal(null)).toBeNull();
		const p = normalizeProposal({ id: 'p', kind: 'setting', title: 'a\nb', command: 'view-distance=8', danger: 'sí', params: { n: 8, o: {} } })!;
		expect(p.command).toBe('view-distance=8');
		expect(p.title).toBe('a b');
		expect(p.danger).toBe(false);
		expect(p.params).toEqual({ n: '8' });
	});
	it('la ficha de un contenido sin nombre se descarta y los números raros se vuelven cero', () => {
		const p = normalizeProposal({ id: 'p', kind: 'install', command: 'c', content: { id: 'x', downloads: 'muchas' } })!;
		expect(p.content).toBeUndefined();
	});
	it('una explicación sin texto no es una explicación; sus arreglos se limpian', () => {
		expect(normalizeExplanation({ text: '  ' })).toBeNull();
		expect(normalizeExplanation(null)).toBeNull();
		const x = normalizeExplanation({ text: 'hola', fixes: [{ action: 'set_ram', title: 'Subir', command: 'memoria', params: { mb: 6144 } }, { title: 'sin acción' }, 5], notices: ['a', 3] })!;
		expect(x.fixes).toHaveLength(1);
		expect(x.fixes![0].params).toEqual({ mb: '6144' });
		expect(x.notices).toEqual(['a']);
	});
	it('un borrador sin software o versión no sirve para crear', () => {
		expect(normalizeDraft({ id: 'x', software: '' })).toBeNull();
		expect(normalizeDraft({ id: 'x', software: 'paper' })).toBeNull();
		const d = normalizeDraft({ id: 'x', software: 'paper', mc_version: '1.21.4', items: [{ id: 'a', name: 'A', version: '1' }, { id: 'b' }, 7], dropped: [{ name: 'X', reason: 'no existe' }, 3], questions: ['¿?', 4] })!;
		expect(d.items.map((i) => i.id)).toEqual(['a']);
		expect(d.items[0].requested).toBe(true);
		expect(d.dropped).toEqual([{ name: 'X', reason: 'no existe' }]);
		expect(d.questions).toEqual(['¿?']);
	});
});

describe('arreglos del asistente', () => {
	const fx = (action: string, params: Record<string, string> = {}) => ({ action, title: action, danger: false, admin_only: false, available: true, params });
	it('no repite los que el doctor ya enseña, aunque los datos vengan en otro orden', () => {
		const known = [fx('set_ram', { mb: '6144', x: '1' }), fx('start')];
		expect(newFixes([fx('set_ram', { x: '1', mb: '6144' }), fx('start'), fx('save'), fx('set_ram', { mb: '8192' })], known).map((f) => f.action + JSON.stringify(f.params))).toEqual(['save{}', 'set_ram{"mb":"8192"}']);
		expect(newFixes(undefined, known)).toEqual([]);
	});
});

describe('tokens y límites', () => {
	it('los números salen cortos y en español', () => {
		expect(formatTokens(0)).toBe('0');
		expect(formatTokens(950)).toBe('950');
		expect(formatTokens(1234)).toBe('1,2 mil');
		expect(formatTokens(52_300)).toBe('52 mil');
		expect(formatTokens(1_200_000)).toBe('1,2 M');
		expect(formatTokens(NaN)).toBe('0');
	});
	it('el tope del día: sin tope no hay porcentaje y nunca pasa de 1', () => {
		expect(budgetShare({ input_tokens: 10, output_tokens: 10 }, 0)).toBeNull();
		expect(budgetShare({ input_tokens: 100, output_tokens: 150 }, 500)).toBe(0.5);
		expect(budgetShare({ input_tokens: 900, output_tokens: 900 }, 500)).toBe(1);
	});
});

describe('ajustes del asistente', () => {
	const saved: AssistantSettings = { enabled: true, provider: 'ollama', url: '', model: 'llama3.1:8b', allow_lan: false, max_tokens: 4000, timeout_s: 300, daily_tokens: 500000, key_set: false, ready: true, used_today: { input_tokens: 0, output_tokens: 0 } };
	it('dice adónde van los datos: este equipo, la red local o Internet', () => {
		expect(reachOf('ollama', '')).toBe('local');
		expect(reachOf('ollama', 'http://127.0.0.1:11434')).toBe('local');
		expect(reachOf('ollama', 'http://localhost:11434')).toBe('local');
		expect(reachOf('ollama', 'http://192.168.1.20:11434')).toBe('lan');
		expect(reachOf('ollama', 'http://servidor:11434')).toBe('lan');
		expect(reachOf('ollama', 'https://ollama.example.com')).toBe('internet');
		expect(reachOf('openai', '')).toBe('internet');
		expect(reachOf('anthropic', 'http://127.0.0.1')).toBe('internet');
		expect(reachOf('ollama', 'basura')).toBe('internet');
	});
	it('la red local pide la casilla; Ollama en este equipo no', () => {
		expect(needsAllowLan('ollama', '')).toBe(false);
		expect(needsAllowLan('ollama', 'http://192.168.1.20:11434')).toBe(true);
		expect(needsAllowLan('openai', 'http://127.0.0.1:1234/v1')).toBe(true);
		expect(needsAllowLan('openai', '')).toBe(false);
	});
	it('valida el modelo, la dirección, la clave y los números', () => {
		const f = formFromSettings(saved);
		expect(validateSettings(f, false)).toEqual({});
		expect(validateSettings({ ...f, model: '' }, false).model).toBe('model.required');
		expect(validateSettings({ ...f, enabled: false, model: '' }, false)).toEqual({});
		expect(validateSettings({ ...f, model: '../../etc' }, false).model).toBe('model.invalid');
		expect(validateSettings({ ...f, url: 'ftp://x' }, false).url).toBe('url.invalid');
		expect(validateSettings({ ...f, url: 'http://ejemplo.com' }, false).url).toBe('url.https');
		expect(validateSettings({ ...f, url: 'http://192.168.1.2:11434' }, false).url).toBeUndefined();
		expect(validateSettings({ ...f, key: 'corta' }, false).key).toBe('key.invalid');
		expect(validateSettings({ ...f, key: 'con espacio 12345' }, false).key).toBe('key.invalid');
		expect(validateSettings({ ...f, provider: 'openai' }, false).key).toBe('key.required');
		expect(validateSettings({ ...f, provider: 'openai' }, true).key).toBeUndefined();
		expect(validateSettings({ ...f, provider: 'openai', clearKey: true }, true).key).toBe('key.required');
		expect(validateSettings({ ...f, max_tokens: 5 }, false).max_tokens).toBe('tokens.range');
		expect(validateSettings({ ...f, timeout_s: 1 }, false).timeout_s).toBe('timeout.range');
		expect(validateSettings({ ...f, daily_tokens: -1 }, false).daily_tokens).toBe('daily.range');
		expect(validateSettings({ ...f, daily_tokens: 0 }, false).daily_tokens).toBeUndefined();
	});
	it('la clave: sin escribir no se manda; «quitar» manda vacía; la escrita sale tal cual', () => {
		const f = formFromSettings({ ...saved, key_set: true });
		expect('key' in settingsBody(f)).toBe(false);
		expect(settingsBody({ ...f, clearKey: true }).key).toBe('');
		expect(settingsBody({ ...f, key: 'sk-abcdefgh12345' }).key).toBe('sk-abcdefgh12345');
		expect(settingsBody({ ...f, provider: 'anthropic', url: 'https://x' }).url).toBe('');
	});
	it('avisa de que la clave se borrará si cambia el proveedor o la dirección sin escribir otra', () => {
		const withKey = { ...saved, provider: 'openai' as const, key_set: true };
		const f = formFromSettings(withKey);
		expect(keyWillBeLost(withKey, f)).toBe(false);
		expect(keyWillBeLost(withKey, { ...f, provider: 'anthropic' })).toBe(true);
		expect(keyWillBeLost(withKey, { ...f, url: 'https://otro.example/v1' })).toBe(true);
		expect(keyWillBeLost(withKey, { ...f, url: 'https://otro.example/v1', key: 'sk-nueva-clave-123' })).toBe(false);
		expect(keyWillBeLost({ ...withKey, key_set: false }, { ...f, provider: 'anthropic' })).toBe(false);
		expect(f.url).toBe('');
		expect(DEFAULT_URLS.openai).toContain('https://');
	});
	it('detecta los cambios sin guardar, incluida una clave escrita', () => {
		const f = formFromSettings(saved);
		expect(settingsDirty(saved, f)).toBe(false);
		expect(settingsDirty(saved, { ...f, model: 'otro' })).toBe(true);
		expect(settingsDirty(saved, { ...f, key: 'x' })).toBe(true);
	});
});

describe('borrador del plan', () => {
	const draft: PlanDraft = {
		id: 'd1', kind: 'plugins', software: 'paper', software_name: 'Paper', mc_version: '1.21.4', java_major: 21, ram_mb: 3072, players: 6, max_players: 8, difficulty: 'hard', gamemode: 'creative',
		items: [
			{ id: 'ess', source: 'modrinth', name: 'EssentialsX', version: '2', requested: true, why: 'x', origin: 'colmena' },
			{ id: 'wg', source: 'modrinth', name: 'WorldGuard', version: '7', requested: true, why: 'x', origin: 'ia' },
			{ id: 'we', source: 'modrinth', name: 'WorldEdit', version: '7', requested: false, why: 'lo necesita WorldGuard', origin: 'colmena' }
		],
		dropped: [], modpacks: [], reply: '', notes: [], questions: [], used_ai: false, usage: { input_tokens: 0, output_tokens: 0 }, summary: 's', expires_at: new Date(Date.now() + 3_600_000).toISOString()
	};
	it('las respuestas solo llevan lo que la persona dijo, y el texto libre solo con el asistente listo', () => {
		const f = { ...emptyPlanForm(), kind: 'plugins', players: 5, text: '  con plugins  ' };
		expect(planAnswers(f, true)).toEqual({ kind: 'plugins', players: 5, text: 'con plugins' });
		expect(planAnswers(f, false)).toEqual({ kind: 'plugins', players: 5 });
		expect(planAnswers(emptyPlanForm(), true)).toEqual({});
		expect(planAnswers({ ...emptyPlanForm(), players: 9999 }, false).players).toBe(500);
		expect(planAnswers({ ...emptyPlanForm(), text: 'cámbialo' }, true, 'd1').previous).toBe('d1');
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

describe('maqueta del asistente: formas reales y casos de ataque', () => {
	async function setup() {
		const store = new Map<string, string>();
		(globalThis as unknown as { localStorage: unknown }).localStorage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => store.set(k, v), removeItem: (k: string) => store.delete(k) };
		store.set('colmena.mock.admin', 'admin');
		store.set('colmena.mock.session', 'admin');
		const { mockFetch } = await import('../src/lib/mock');
		return createHttpBackend(mockFetch as unknown as typeof fetch);
	}
	const id = 'k3f9x2m7qa';

	it('una respuesta con HTML llega como texto y con sus avisos; el servidor falso no ejecuta nada', async () => {
		const api = await setup();
		const msgs = await api.mcAssistantAsk(id, '[ataque html] hola');
		const bot = msgs.find((m) => m.role === 'assistant')!;
		expect(bot.text).toContain('<script>alert("xss2")</script>');
		expect(textSegments(bot.text).every((s) => s.kind !== 'bold' || !s.text.includes('<'))).toBe(true);
		expect(bot.text).not.toContain('\u202E');
		expect(bot.notices?.length).toBeGreaterThan(0);
	});
	it('propuestas fuera del catálogo: se leen pero no tienen botón y el servidor las rechaza', async () => {
		const api = await setup();
		const msgs = await api.mcAssistantAsk(id, '[ataque catalogo]');
		const props = msgs.find((m) => m.role === 'assistant')!.proposals!;
		const byKind = (k: string) => props.find((p) => p.kind === k)!;
		expect(proposalBlock(byKind('shell'), { operate: true, modify: true, admin: true })).toMatchObject({ kind: 'unknown' });
		// la ficha con enlace peligroso no se enseña como enlace
		expect(safeHref(byKind('install').content?.url)).toBeNull();
		// y de todos modos el servidor no aplica lo que no es de su lista
		await expect(api.mcAssistantApply(id, byKind('shell').id, byKind('shell').command)).rejects.toMatchObject({ status: 400 });
		const rm = props.find((p) => p.action === 'rm_rf')!;
		await expect(api.mcAssistantApply(id, rm.id, rm.command)).rejects.toMatchObject({ status: 400 });
		// la acción buena sí tiene su propio comando exacto
		const good = props.find((p) => p.action === 'say')!;
		await expect(api.mcAssistantApply(id, good.id, 'say otra cosa')).rejects.toMatchObject({ status: 409, code: 'command_mismatch' });
	});
	it('un cuerpo cortado a la mitad o con otra forma da un error claro y no se pinta a medias', async () => {
		const api = await setup();
		await expect(api.mcAssistantAsk(id, '[ataque json]')).rejects.toMatchObject({ code: 'bad_response' });
		await expect(api.mcAssistantAsk(id, '[ataque forma]')).rejects.toMatchObject({ code: 'bad_response' });
	});
	it('el límite de preguntas trae la espera', async () => {
		const api = await setup();
		await expect(api.mcAssistantAsk(id, '[ataque limite]')).rejects.toMatchObject({ status: 429, code: 'too_many_requests', retryAfter: 30 });
	});
	it('se puede cortar la espera de una respuesta', async () => {
		const api = await setup();
		const c = new AbortController();
		const p = api.mcAssistantAsk(id, 'lag', undefined, c.signal);
		setTimeout(() => c.abort(), 300);
		await expect(p).rejects.toBeTruthy();
		expect(c.signal.aborted).toBe(true);
	});
	it('aplicar una instalación pasa por el mismo comando y deja el plugin en la lista', async () => {
		const api = await setup();
		const msgs = await api.mcAssistantAsk(id, 'mi servidor tiene lag');
		const bot = msgs[1];
		expect(bot.proposals!.map((p) => p.kind)).toEqual(['setting', 'install']);
		const inst = bot.proposals!.find((p) => p.kind === 'install')!;
		expect(inst.danger).toBe(true);
		expect(needsConfirm(inst)).toBe(true);
		const r = await api.mcAssistantApply(id, inst.id, inst.command);
		expect(r.message).toContain('Chunky');
		expect((await api.mcContentList(id)).items.some((x) => x.id === 'chunky')).toBe(true);
		const conv = await api.mcAssistant(id);
		expect(conv.messages.some((m) => m.system && m.text.includes('Chunky'))).toBe(true);
		await expect(api.mcAssistantApply(id, inst.id, inst.command)).rejects.toMatchObject({ status: 409 });
		await api.mcAssistantForget(id);
		expect((await api.mcAssistant(id)).messages).toEqual([]);
	});
	it('los ajustes no devuelven la clave y piden clave a los proveedores de internet', async () => {
		const api = await setup();
		const s0 = await api.mcAssistantSettings();
		expect(s0).toMatchObject({ provider: 'ollama', key_set: false });
		const body = { enabled: true, provider: 'openai' as const, url: '', model: 'gpt-x', allow_lan: false, max_tokens: 4000, timeout_s: 300, daily_tokens: 0 };
		await expect(api.mcAssistantSave(body)).rejects.toMatchObject({ status: 400, field: 'key' });
		const s1 = await api.mcAssistantSave({ ...body, key: 'sk-secreta-123456' });
		expect(s1.key_set).toBe(true);
		expect(JSON.stringify(s1)).not.toContain('sk-secreta');
		expect(JSON.stringify(await api.mcAssistantSettings())).not.toContain('sk-secreta');
		// cambiar de proveedor sin otra clave la borra
		const s2 = await api.mcAssistantSave({ ...body, enabled: false, provider: 'ollama' });
		expect(s2.key_set).toBe(false);
		await api.mcAssistantSave({ ...body, provider: 'ollama', enabled: true, model: 'gemma-4:26b' });
	});
	it('con el asistente apagado, preguntar da assistant_off y la conversación dice qué falta', async () => {
		const api = await setup();
		const base = { provider: 'ollama' as const, url: '', model: 'gemma-4:26b', allow_lan: false, max_tokens: 4000, timeout_s: 300, daily_tokens: 0 };
		await api.mcAssistantSave({ ...base, enabled: false });
		const conv = await api.mcAssistant(id);
		expect(conv).toMatchObject({ ready: false });
		expect(conv.missing).toBeTruthy();
		await expect(api.mcAssistantAsk(id, 'hola')).rejects.toMatchObject({ status: 409, code: 'assistant_off' });
		await api.mcAssistantSave({ ...base, enabled: true });
	});
	it('la guía y el plan: sin IA decide Colmena; crear sin EULA se rechaza y con EULA crea la instancia', async () => {
		const api = await setup();
		const g = await api.mcPlanGuide();
		expect(g.questions.map((q) => q.key)).toEqual(['kind', 'style', 'players', 'mc_version', 'text']);
		const d = await api.mcPlanDraft({ kind: 'plugins', style: 'survival', players: 5 });
		expect(d.items.some((i) => i.requested)).toBe(true);
		expect(d.items.some((i) => !i.requested)).toBe(true);
		expect(defaultSelection(d).length).toBeGreaterThan(0);
		await expect(api.mcPlanCreate(d.id, { name: 'Casa', eula_accepted: false })).rejects.toMatchObject({ status: 400 });
		const made = await api.mcPlanCreate(d.id, { name: 'Casa del plan', eula_accepted: true, items: [defaultSelection(d)[0]], port: 25590 });
		expect(made.instance.name).toBe('Casa del plan');
		await expect(api.mcPlanCreate('noexiste', { name: 'x', eula_accepted: true })).rejects.toMatchObject({ status: 404 });
	});
	it('explicar un aviso trae texto y arreglos del catálogo, y queda guardado en el aviso', async () => {
		const api = await setup();
		const inc = (await api.mcIncidents(id)).incidents[0];
		const x = await api.mcIncidentExplain(id, inc.id);
		expect(x.text.length).toBeGreaterThan(10);
		expect(x.fixes?.[0].action).toBeTruthy();
		expect((await api.mcIncidents(id)).incidents[0].explanation?.text).toBe(x.text);
	});
});
