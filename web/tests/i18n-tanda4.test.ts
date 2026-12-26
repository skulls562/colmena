import { afterEach, describe, expect, it, vi } from 'vitest';
import { createHttpBackend } from '../src/lib/api';
import {
	setLocale,
	tAccessWarning,
	tAssistantMessage,
	tAssistantMissing,
	tAssistantNotice,
	tInviteCard,
	tPerfAdvice,
	tPerfNote,
	tPerfTitle,
	tPerfUploadNotice,
	tPlanDrop,
	tPlanNote,
	tPlanReply,
	tPlanStep,
	tPlanSummary,
	tPlanWhy,
	tProposalTitle,
	tProposalWarning,
	tProposalWhyNot,
	tStagingWarning,
	tTaskStep,
	tUpdateChange,
	tUpdateError,
	tUpdateNote,
	tUpdateRevertNote,
	tUpdateRisk,
	tUpdateTitle
} from '../src/lib/i18n';
import {
	ASSISTANT_MESSAGES_EN,
	ASSISTANT_MISSING_EN,
	ASSISTANT_NOTICES_EN,
	PLAN_DROPS_EN,
	PLAN_NOTES_EN,
	PLAN_STEPS_EN,
	PLAN_WHY_EN,
	PROPOSAL_WARNINGS_EN,
	PROPOSAL_WHY_NOT_EN
} from '../src/lib/i18n/en.assistant';
import { ACCESS_WARNINGS_EN, INVITE_WARNINGS_EN } from '../src/lib/i18n/en.invite';
import {
	PERF_ADVICE_EN,
	PERF_NOTES_EN,
	PERF_TITLES_EN,
	PERF_UPLOAD_NOTICE_EN,
	STAGING_WARNINGS_EN,
	TASK_STEPS_EN,
	UPDATE_CHECK_ERRORS_EN,
	UPDATE_ERRORS_EN,
	UPDATE_NOTES_EN,
	UPDATE_REVERT_EN,
	UPDATE_RISKS_EN,
	UPDATE_TITLES_EN
} from '../src/lib/i18n/en.upkeep';
import { localizePhrase, tAction } from '../src/lib/minecraft/actionsText.en';
import { formatTokens, normalizeDraft, normalizeMessage, normalizeProposal, wizardFromPlan } from '../src/lib/minecraft/assistant';
import { emptyDraft } from '../src/lib/minecraft/create';

afterEach(() => setLocale('es'));

const SPANISH = /\b(servidor(es)?|instancia(s)?|copia(s)? de seguridad|contraseña|jugador(es)?|cerrar|guardar|cancelar|eliminar|portería|mundo(s)?|compilación|puerto|ajustes|pruebas)\b|[áéíóúñ¿¡]/i;

describe('Tanda 4: asistente y guía de creación', () => {
	it('envía Accept-Language con el idioma activo de la interfaz', async () => {
		const f = vi.fn(async () => new Response(JSON.stringify({ status: 'ok' }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
		const api = createHttpBackend(f as unknown as typeof fetch);

		setLocale('es');
		await api.health();
		expect(((f.mock.calls[0] as unknown as [string, RequestInit])[1].headers as Record<string, string>)['Accept-Language']).toBe('es');

		setLocale('en');
		await api.health();
		expect(((f.mock.calls[1] as unknown as [string, RequestInit])[1].headers as Record<string, string>)['Accept-Language']).toBe('en');
	});

	it('en español conserva el texto de la API y en inglés traduce por código/clave', () => {
		setLocale('es');
		expect(tAssistantMissing('missing.disabled', 'El asistente está apagado.')).toBe('El asistente está apagado.');
		expect(tAssistantMessage({ text: 'Hecho: save-all.', code: 'system.done', params: { command: 'save-all' } })).toBe('Hecho: save-all.');
		expect(formatTokens(1500)).toBe('1,5 mil');

		setLocale('en');
		expect(tAssistantMissing('missing.disabled', 'ES')).toBe(ASSISTANT_MISSING_EN['missing.disabled']);
		expect(tAssistantMessage({ text: 'Hecho: save-all.', code: 'system.done', params: { command: 'save-all' } })).toBe('Done: save-all.');
		expect(formatTokens(1500)).toBe('1.5k');
		expect(formatTokens(1_500_000)).toBe('1.5M');

		expect(tProposalTitle({ kind: 'setting', key: 'pvp', value: 'false', title: 'Combate entre jugadores: false' })).toBe('Player vs. player: false');
		expect(tProposalTitle({ kind: 'install', title: 'Instalar Chunky', content: { name: 'Chunky' } })).toBe('Install Chunky');
		expect(tProposalTitle({ kind: 'action', action: 'set_ram', title: 'Cambiar la memoria del juego' }, (id, fb) => tAction(id, 'title', fb))).toBe(
			'Change the game memory'
		);
		expect(tProposalWarning({ warning: 'ES', warning_code: 'setting.restart' })).toBe('Takes effect when the server restarts.');
		expect(tProposalWhyNot({ why_not: 'ES', why_not_code: 'proposal.expired' }, localizePhrase)).toBe(PROPOSAL_WHY_NOT_EN['proposal.expired']);

		expect(
			tAssistantNotice(
				'ES',
				{ code: 'reject.unasked_setting', params: { key: 'pvp', label: 'Combate entre jugadores' } },
				(id, fb) => tAction(id, 'title', fb)
			)
		).toContain('“Player vs. player”');
		expect(tAssistantNotice('También propone «Instalar Chunky»: pregúntale en el chat para aplicarlo desde ahí.')).toBe(
			'It also proposes “Instalar Chunky”: ask in the chat to apply it from there.'
		);
	});

	it('traduce pasos, resumen, notas, motivos y nombre por defecto del plan sin perder los campos en los normalizadores', () => {
		setLocale('en');
		const step = tPlanStep({
			key: 'kind',
			label: '¿Cómo quieres jugar?',
			type: 'choice',
			options: [{ value: 'plugins', label: 'Con plugins', detail: 'ES' }]
		});
		expect(step.label).toBe('How do you want to play?');
		expect(step.options?.[0].label).toBe('With plugins');

		const draft = normalizeDraft({
			id: 'p1',
			kind: 'plugins',
			software: 'paper',
			software_name: 'Paper',
			mc_version: '1.21.4',
			java_major: 21,
			ram_mb: 3072,
			players: 10,
			max_players: 12,
			difficulty: 'normal',
			gamemode: 'survival',
			items: [
				{
					source: 'modrinth',
					id: 'chunky',
					name: 'Chunky',
					version: '1.4',
					requested: true,
					why: 'ES',
					why_code: 'recipe.chunky',
					origin: 'colmena',
					warning: 'ES',
					warning_code: 'doubt.few'
				}
			],
			dropped: [{ name: 'Foo', reason: 'ES', code: 'drop.not_found', params: { software: 'Paper' } }],
			modpacks: [],
			reply: 'Un servidor Paper 1.21.4 para 10 jugadores.',
			notes: ['ES'],
			note_codes: [{ code: 'plan.plugins_vanilla', params: { mc: '1.21.4' } }],
			questions: [],
			used_ai: false,
			usage: { input_tokens: 0, output_tokens: 0 },
			summary: 'crear un servidor Paper 1.21.4 con 3072 MB para 12 jugadores e instalar Chunky 1.4',
			expires_at: '2099-01-01T00:00:00Z'
		})!;

		expect(tPlanSummary(draft)).toBe('create a Paper 1.21.4 server with 3072 MB for 12 players and install Chunky 1.4');
		expect(tPlanReply(draft)).toBe('A Paper 1.21.4 server for 10 players.');
		expect(tPlanWhy(draft.items[0])).toBe(PLAN_WHY_EN['recipe.chunky']);
		expect(tProposalWarning(draft.items[0])).toBe(PROPOSAL_WARNINGS_EN['doubt.few']);
		expect(tPlanDrop(draft.dropped[0])).toBe('Not found on Modrinth for Paper.');
		expect(tPlanNote(draft.notes[0], draft.note_codes?.[0])).toContain('1.21.4');
		expect(wizardFromPlan(emptyDraft(), draft, 'plugins').name).toBe('My Paper server');

		const msg = normalizeMessage({
			id: 'm1',
			role: 'assistant',
			text: 'ES',
			code: 'reply.empty',
			notices: ['ES'],
			notice_codes: [{ code: 'notice.links' }],
			proposals: [
				{
					id: 'pr1',
					kind: 'setting',
					title: 'T',
					detail: 'D',
					command: 'pvp=false',
					state: 'open',
					warning: 'ES',
					warning_code: 'setting.restart',
					available: false,
					why_not: 'ES',
					why_not_code: 'phase.running'
				}
			]
		})!;
		expect(msg.code).toBe('reply.empty');
		expect(msg.notice_codes?.[0].code).toBe('notice.links');
		expect(msg.proposals?.[0].warning_code).toBe('setting.restart');
		expect(msg.proposals?.[0].why_not_code).toBe('phase.running');
		expect(normalizeProposal(msg.proposals?.[0])?.warning_code).toBe('setting.restart');
	});
});

describe('Tanda 4: actualizaciones, staging, rendimiento, acceso e invitación', () => {
	it('traduce títulos, riesgos, notas, marcha atrás, errores, staging, spark y pasos de tarea', () => {
		setLocale('en');
		expect(tUpdateTitle({ title: 'ES', title_code: 'content.one', title_params: { name: 'Chunky', to: '2.0' } })).toBe('Update Chunky to 2.0');
		expect(tUpdateTitle({ title: 'Receta: Supervivencia' })).toBe('Recipe: Supervivencia');
		expect(tUpdateRisk({ id: 'players_online', title: 'ES', detail: 'ES', params: { n: '3' } })).toEqual({
			title: 'Players are online',
			detail: 'There are 3 players online and the server shuts down during the change. Let them know first.'
		});
		expect(tUpdateNote('ES', { code: 'note.java_change', params: { from: '17', to: '21' } })).toBe(
			'Switches from Java 17 to Java 21; Colmena downloads it if missing.'
		);
		expect(tUpdateChange({ name: 'Mundo', detail: 'el de la copia sustituye al de aquí' })).toEqual({
			name: 'World',
			detail: 'the copy’s world replaces this one'
		});
		expect(tUpdateRevertNote({ revert_note: 'ES', revert_code: 'revert.ready', revert_params: { at: '2026-12-25 10:00' } })).toContain('2026-12-25 10:00 UTC');
		expect(
			tUpdateError({
				error: 'ES',
				error_code: 'update.check_failed',
				check: { error: 'ES', error_code: 'check.timeout', error_params: { minutes: '15' }, incidents: [], findings: [] }
			})
		).toBe('The server did not start cleanly after the change: Did not finish starting within 15 minutes');

		expect(tStagingWarning('ES', { code: 'outsider.discord', params: { name: 'DiscordSRV' } })).toBe('“DiscordSRV” posts to your Discord using the same bot.');
		expect(tPerfNote({ note: 'ES', note_code: 'spark.bundled', note_params: { software: 'Paper' } })).toBe('Paper already includes it: nothing to install.');
		expect(tPerfUploadNotice('ES')).toBe(PERF_UPLOAD_NOTICE_EN);
		expect(tPerfTitle({ title: 'ES', title_code: 'perf.tps_bad', title_params: { tps: '14.2' } })).toBe('Lagging behind: 14.2 TPS out of 20');
		expect(tPerfAdvice('ES', { code: 'advice.memory', params: { used: '3900', max: '4096' } })).toContain('3900 of 4096 MB');
		expect(tTaskStep('Copiando el mundo')).toBe('Copying the world');
	});

	it('traduce avisos de acceso y la ficha de invitación completa (pasos, texto y avisos)', () => {
		const card = {
			name: 'Friends',
			mc_version: '1.21.4',
			address: 'abc.play.example.com',
			scope: 'internet',
			mode: 'gate',
			offline_mode: false,
			mods: 'Fabric',
			invite: { expires_at: '2026-12-30T15:30:00Z' },
			steps: ['ES1', 'ES2', 'ES3', 'ES4', 'ES5'],
			step_codes: ['mods', 'open_game', 'add_server', 'gate', 'purchased_account'],
			text: 'ES TEXT',
			warnings: ['ESW1', 'ESW2'],
			warning_codes: ['access.no_real_ip', 'invite.tunnel_closed']
		};

		setLocale('es');
		expect(tInviteCard(card)).toEqual({ steps: card.steps, text: card.text, warnings: card.warnings });
		expect(tAccessWarning('ES', 'access.offline')).toBe('ES');

		setLocale('en');
		const en = tInviteCard(card);
		expect(en.steps).toHaveLength(5);
		expect(en.steps[0]).toContain('Install Fabric');
		expect(en.steps[2]).toContain('abc.play.example.com');
		expect(en.text).toContain('I’m inviting you to my Minecraft server “Friends”.');
		expect(en.text).toContain('2026-12-30 15:30 (UTC)');
		expect(en.warnings).toEqual([INVITE_WARNINGS_EN['access.no_real_ip'], INVITE_WARNINGS_EN['invite.tunnel_closed']]);
		expect(tAccessWarning('ES', 'access.offline')).toBe(ACCESS_WARNINGS_EN['access.offline']);
	});

	it('ningún diccionario en inglés de la tanda 4 contiene español residual', () => {
		setLocale('en');
		const p = {
			reason: 'offline',
			want: '4096',
			room: '2048',
			mc: '1.21.4',
			software: 'Paper',
			best: '1.21.1',
			latest: '1.21.4',
			version: '1.21.4',
			asked: 'Chunky',
			command: 'save-all',
			who: 'Steve',
			type: 'shell',
			action: 'boom',
			title: 'Ban',
			player: 'Steve',
			key: 'rcon.port',
			label: 'Allowlist',
			name: 'Chunky',
			error: 'timeout',
			to: '2.0',
			n: '2',
			have: '1.21.1',
			pack: 'ModpackX',
			kind: 'mod',
			at: '2026-12-25 10:00',
			from: '17',
			minutes: '15',
			last: 'crash',
			tps: '15.0',
			ms: '65',
			used: '3800',
			max: '4096'
		};

		const checkMap = (name: string, map: Record<string, string | ((x: Record<string, string>) => string | undefined)>) => {
			for (const [k, v] of Object.entries(map)) {
				const out = typeof v === 'function' ? v(p) : v;
				expect(out, `${name}.${k}`).toBeTruthy();
				expect(SPANISH.test(out!), `${name}.${k}: ${out}`).toBe(false);
			}
		};

		for (const [k, s] of Object.entries(PLAN_STEPS_EN)) {
			expect(SPANISH.test(s.label), `step.${k}`).toBe(false);
			for (const [ok, ov] of Object.entries(s.options ?? {})) {
				expect(SPANISH.test(`${ov.label} ${ov.detail ?? ''}`), `step.${k}.${ok}`).toBe(false);
			}
		}
		checkMap('PLAN_WHY_EN', PLAN_WHY_EN);
		checkMap('PLAN_NOTES_EN', PLAN_NOTES_EN);
		checkMap('PLAN_DROPS_EN', PLAN_DROPS_EN);
		checkMap('PROPOSAL_WARNINGS_EN', PROPOSAL_WARNINGS_EN);
		checkMap('PROPOSAL_WHY_NOT_EN', PROPOSAL_WHY_NOT_EN);
		checkMap('ASSISTANT_MISSING_EN', ASSISTANT_MISSING_EN);
		checkMap('ASSISTANT_MESSAGES_EN', ASSISTANT_MESSAGES_EN);
		checkMap('ASSISTANT_NOTICES_EN', ASSISTANT_NOTICES_EN);
		checkMap('UPDATE_TITLES_EN', UPDATE_TITLES_EN);
		for (const [k, r] of Object.entries(UPDATE_RISKS_EN)) {
			const ti = typeof r.title === 'function' ? r.title(p) : r.title;
			const de = typeof r.detail === 'function' ? r.detail(p) : r.detail;
			expect(ti && de, `risk.${k}`).toBeTruthy();
			expect(SPANISH.test(`${ti} ${de}`), `risk.${k}`).toBe(false);
		}
		checkMap('UPDATE_NOTES_EN', UPDATE_NOTES_EN);
		checkMap('UPDATE_REVERT_EN', UPDATE_REVERT_EN);
		checkMap('UPDATE_CHECK_ERRORS_EN', UPDATE_CHECK_ERRORS_EN);
		checkMap('UPDATE_ERRORS_EN', UPDATE_ERRORS_EN);
		checkMap('STAGING_WARNINGS_EN', STAGING_WARNINGS_EN);
		checkMap('PERF_NOTES_EN', PERF_NOTES_EN);
		expect(SPANISH.test(PERF_UPLOAD_NOTICE_EN)).toBe(false);
		checkMap('PERF_TITLES_EN', PERF_TITLES_EN);
		checkMap('PERF_ADVICE_EN', PERF_ADVICE_EN);
		checkMap('TASK_STEPS_EN', TASK_STEPS_EN);
		checkMap('INVITE_WARNINGS_EN', INVITE_WARNINGS_EN);
	});
});
