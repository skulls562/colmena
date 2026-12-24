import { describe, expect, it } from 'vitest';
import { fromApiSchedule, fromApiTemplate } from '../src/lib/model';
import { describeStep, describeTrigger, draftToBody, emptyDraft, newStep, placeholders, scheduleToDraft, splitInterval, validateDraft } from '../src/lib/schedule';

const tpl = fromApiTemplate({
	id: 'testgame',
	events: ['ready', 'crashed', 'console', 'player_join'],
	commands: [
		{ key: 'say', label: 'Hablar en el chat', params: [{ key: 'text', label: 'Mensaje', type: 'string', required: true, max: 20 }] },
		{ key: 'join', label: 'Simular', params: [{ key: 'player', label: 'Nombre', type: 'string', required: true, pattern: '^[A-Za-z0-9_]{1,16}$' }] }
	]
});
const hooks = [{ id: 'w1', name: 'Discord', host: 'discord.com', allow_private: false, created_at: '' }];
const good = () => ({ ...emptyDraft(), name: 'Reinicio' });

describe('asistente de tareas programadas', () => {
	it('un borrador sencillo es válido', () => expect(validateDraft(good(), tpl, hooks)).toEqual({}));
	it('pide nombre y al menos un paso', () => {
		expect(validateDraft({ ...good(), name: ' ' }, tpl, hooks).name?.key).toBe('sched.err.name');
		expect(validateDraft({ ...good(), steps: [] }, tpl, hooks).steps?.key).toBe('sched.err.noSteps');
		expect(validateDraft({ ...good(), steps: Array.from({ length: 21 }, () => newStep()) }, tpl, hooks).steps?.key).toBe('sched.err.tooManySteps');
	});
	it('valida el intervalo (1 min a 30 días) y el reloj', () => {
		const iv = (v: number, u: 'min' | 'h' | 'd') => validateDraft({ ...good(), kind: 'interval', intervalValue: v, intervalUnit: u }, tpl, hooks).trigger;
		expect(iv(1, 'min')).toBeUndefined();
		expect(iv(0, 'min')).toBeDefined();
		expect(iv(31, 'd')).toBeDefined();
		expect(iv(30, 'd')).toBeUndefined();
		const d = good();
		d.cron = { ...d.cron, mode: 'custom', raw: 'no es cron' };
		expect(validateDraft(d, tpl, hooks).trigger?.key).toBe('sched.err.cron');
		d.cron = { ...d.cron, mode: 'weekly', days: [] };
		expect(validateDraft(d, tpl, hooks).trigger?.key).toBe('sched.err.days');
	});
	it('los sucesos salen de la plantilla; «console» exige un patrón válido', () => {
		const ev = (o: object) => validateDraft({ ...good(), kind: 'event', ...o }, tpl, hooks);
		expect(ev({ event: 'crashed' })).toEqual({});
		expect(ev({ event: 'nope' }).trigger).toBeDefined();
		expect(ev({ event: 'crashed', cooldown: 4 }).cooldown).toBeDefined();
		expect(ev({ event: 'console', pattern: '' }).pattern?.key).toBe('sched.err.patternEmpty');
		expect(ev({ event: 'console', pattern: '(' }).pattern?.key).toBe('search.err.invalid');
		expect(ev({ event: 'console', pattern: 'Done' })).toEqual({});
	});
	it('valida cada tipo de paso', () => {
		const wait = { ...newStep('wait'), seconds: 4000 };
		const cmd = { ...newStep('command'), command: 'say', args: { text: '' } };
		const bad = { ...newStep('command'), command: 'rm' };
		const hook = { ...newStep('notify'), webhook: 'otro', message: 'hola' };
		const e = validateDraft({ ...good(), steps: [wait, cmd, bad, hook] }, tpl, hooks);
		expect(e['step.0']?.key).toBe('sched.err.wait');
		expect(e['step.1.text']?.key).toBe('var.err.required');
		expect(e['step.2']?.key).toBe('sched.err.command');
		expect(e['step.3']?.key).toBe('sched.err.webhook');
		const ok = validateDraft({ ...good(), steps: [{ ...newStep('command'), command: 'join', args: { player: 'Ana_7' } }, { ...newStep('notify'), webhook: 'w1', message: '{instance} listo' }] }, tpl, hooks);
		expect(ok).toEqual({});
		const longMsg = validateDraft({ ...good(), steps: [{ ...newStep('notify'), webhook: 'w1', message: 'x'.repeat(201) }] }, tpl, hooks);
		expect(longMsg['step.0']?.key).toBe('sched.err.message');
	});
	it('el cuerpo que se manda tiene la forma de la API', () => {
		const d = good();
		d.cron = { ...d.cron, mode: 'daily', hour: 4, minute: 0 };
		d.steps = [{ ...newStep('command'), command: 'say', args: { text: 'Reinicio en 1 minuto' } }, { ...newStep('wait'), seconds: 60 }, newStep('backup'), newStep('restart'), { ...newStep('notify'), webhook: 'w1', message: '{instance} reiniciado' }];
		expect(draftToBody(d, tpl)).toEqual({
			name: 'Reinicio',
			enabled: true,
			trigger: { type: 'cron', cron: '0 4 * * *' },
			steps: [
				{ action: 'command', command: 'say', args: { text: 'Reinicio en 1 minuto' } },
				{ action: 'wait', seconds: 60 },
				{ action: 'backup' },
				{ action: 'restart' },
				{ action: 'notify', webhook: 'w1', message: '{instance} reiniciado' }
			],
			retry: { max_attempts: 1, delay_s: 30 },
			missed: 'skip'
		});
		expect(draftToBody({ ...d, kind: 'interval', intervalValue: 2, intervalUnit: 'h' }, tpl).trigger).toEqual({ type: 'interval', every_s: 7200 });
		expect(draftToBody({ ...d, kind: 'event', event: 'console', pattern: ' Done ', cooldown: 60 }, tpl).trigger).toEqual({ type: 'event', event: 'console', cooldown_s: 60, pattern: 'Done' });
		expect(draftToBody({ ...d, kind: 'event', event: 'crashed', cooldown: 60 }, tpl).trigger).toEqual({ type: 'event', event: 'crashed', cooldown_s: 60 });
	});
	it('ida y vuelta con una tarea guardada', () => {
		const s = fromApiSchedule({
			id: 's1', name: 'Aviso', enabled: false, trigger: { type: 'interval', every_s: 21600 },
			steps: [{ action: 'wait', seconds: 5 }, { action: 'command', command: 'say', args: { text: 'hola' } }],
			retry: { max_attempts: 3, delay_s: 10 }, missed: 'run_once'
		});
		const d = scheduleToDraft(s);
		expect(d).toMatchObject({ name: 'Aviso', enabled: false, kind: 'interval', intervalValue: 6, intervalUnit: 'h', attempts: 3, retryDelay: 10, missed: 'run_once' });
		const b = draftToBody(d, tpl);
		expect(b.trigger).toEqual(s.trigger);
		expect(b.steps).toEqual(s.steps);
	});
	it('elige la unidad más grande que divide exacto', () => {
		expect(splitInterval(60)).toEqual({ value: 1, unit: 'min' });
		expect(splitInterval(7200)).toEqual({ value: 2, unit: 'h' });
		expect(splitInterval(172800)).toEqual({ value: 2, unit: 'd' });
		expect(splitInterval(90)).toEqual({ value: 2, unit: 'min' });
	});
	it('describe disparadores y pasos; los huecos dependen del suceso', () => {
		expect(describeTrigger({ type: 'interval', every_s: 21600 })).toBe('Cada 6 horas');
		expect(describeTrigger({ type: 'event', event: 'crashed' })).toBe('Cuando se caiga');
		expect(describeTrigger({ type: 'event', event: 'raro' })).toBe('Cuando ocurra «raro»');
		expect(describeStep({ action: 'command', command: 'say', args: {} }, tpl, hooks)).toBe('Enviar el comando «Hablar en el chat»');
		expect(describeStep({ action: 'notify', webhook: 'w1', message: '' }, tpl, hooks)).toBe('Avisar por «Discord»');
		expect(placeholders({ kind: 'cron', event: 'crashed' })).toEqual(['{instance}', '{schedule}']);
		expect(placeholders({ kind: 'event', event: 'player_join' })).toContain('{player}');
		expect(placeholders({ kind: 'event', event: 'console' })).toContain('{line}');
	});
});
