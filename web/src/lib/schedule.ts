/** Borradores del asistente de tareas programadas: validación y conversión de/hacia el cuerpo de la API. */
import { cronToDraft, DEFAULT_CRON, describeCron, draftError, draftToCron, type CronDraft } from './cron';
import { t, type MessageKey } from './i18n/index';
import type { Schedule, ScheduleBody, Step, Template, TemplateVariable, Trigger, Webhook } from './types';
import { coerceVariables, validateVariable } from './variables';

export const MAX_STEPS = 20;
export const MAX_SCHEDULES = 50;
export const INTERVAL_MIN_S = 60;
export const INTERVAL_MAX_S = 2_592_000;
export const COOLDOWN_MIN_S = 5;
export const COOLDOWN_MAX_S = 86_400;
export const WAIT_MIN_S = 1;
export const WAIT_MAX_S = 3600;
export const NAME_MAX = 60;
export const MESSAGE_MAX = 200;

export type TriggerKind = 'interval' | 'cron' | 'event';
export type IntervalUnit = 'min' | 'h' | 'd';
export type StepAction = Step['action'];
export const ACTIONS: readonly StepAction[] = ['start', 'stop', 'restart', 'backup', 'command', 'wait', 'notify'];
const UNIT_S: Record<IntervalUnit, number> = { min: 60, h: 3600, d: 86400 };

export interface StepDraft {
	uid: number;
	action: StepAction;
	seconds: number;
	command: string;
	args: Record<string, unknown>;
	webhook: string;
	message: string;
}
export interface ScheduleDraft {
	name: string;
	enabled: boolean;
	kind: TriggerKind;
	intervalValue: number;
	intervalUnit: IntervalUnit;
	cron: CronDraft;
	event: string;
	cooldown: number;
	pattern: string;
	steps: StepDraft[];
	attempts: number;
	retryDelay: number;
	missed: 'skip' | 'run_once';
}

let uidSeq = 0;
export const newStep = (action: StepAction = 'backup'): StepDraft => ({ uid: ++uidSeq, action, seconds: 60, command: '', args: {}, webhook: '', message: '{instance}: {schedule} terminó' });

export function emptyDraft(): ScheduleDraft {
	return {
		name: '',
		enabled: true,
		kind: 'cron',
		intervalValue: 6,
		intervalUnit: 'h',
		cron: { ...DEFAULT_CRON },
		event: 'crashed',
		cooldown: 30,
		pattern: '',
		steps: [newStep('backup')],
		attempts: 1,
		retryDelay: 30,
		missed: 'skip'
	};
}

/** Intervalo en la unidad más grande que lo divida exacto (7200 s → 2 h). */
export function splitInterval(everyS: number): { value: number; unit: IntervalUnit } {
	if (everyS % UNIT_S.d === 0) return { value: everyS / UNIT_S.d, unit: 'd' };
	if (everyS % UNIT_S.h === 0) return { value: everyS / UNIT_S.h, unit: 'h' };
	return { value: Math.max(1, Math.round(everyS / 60)), unit: 'min' };
}

export function scheduleToDraft(s: Schedule): ScheduleDraft {
	const d = emptyDraft();
	d.name = s.name;
	d.enabled = s.enabled;
	d.attempts = s.retry.max_attempts;
	d.retryDelay = s.retry.delay_s;
	d.missed = s.missed;
	const tr = s.trigger;
	d.kind = tr.type;
	if (tr.type === 'interval') {
		const i = splitInterval(tr.every_s);
		d.intervalValue = i.value;
		d.intervalUnit = i.unit;
	} else if (tr.type === 'cron') d.cron = cronToDraft(tr.cron);
	else {
		d.event = tr.event;
		d.cooldown = tr.cooldown_s ?? 30;
		d.pattern = tr.pattern ?? '';
	}
	d.steps = s.steps.map((st) => {
		const x = newStep(st.action);
		if (st.action === 'wait') x.seconds = st.seconds;
		if (st.action === 'command') {
			x.command = st.command;
			x.args = { ...st.args };
		}
		if (st.action === 'notify') {
			x.webhook = st.webhook;
			x.message = st.message;
		}
		return x;
	});
	return d;
}

export interface FieldError {
	key: MessageKey;
	params?: Record<string, string | number>;
}
export type DraftErrors = Record<string, FieldError>;

const paramError = (v: TemplateVariable, value: unknown): FieldError | null => {
	const e = validateVariable(v, value);
	if (!e) return null;
	return { key: `var.err.${e.key}` as MessageKey, params: 'n' in e ? { n: e.n } : undefined };
};

export function validateDraft(d: ScheduleDraft, tpl: Template | undefined, webhooks: readonly Webhook[]): DraftErrors {
	const e: DraftErrors = {};
	if (!d.name.trim()) e.name = { key: 'sched.err.name' };
	else if (d.name.trim().length > NAME_MAX) e.name = { key: 'var.err.maxLen', params: { n: NAME_MAX } };

	if (d.kind === 'interval') {
		const s = intervalSeconds(d);
		if (!Number.isInteger(d.intervalValue) || s < INTERVAL_MIN_S || s > INTERVAL_MAX_S) e.trigger = { key: 'sched.err.interval' };
	} else if (d.kind === 'cron') {
		const c = draftError(d.cron);
		if (c) e.trigger = { key: c === 'days' ? 'sched.err.days' : 'sched.err.cron' };
	} else {
		if (!tpl?.events.includes(d.event)) e.trigger = { key: 'sched.err.event' };
		else if (!Number.isInteger(d.cooldown) || d.cooldown < COOLDOWN_MIN_S || d.cooldown > COOLDOWN_MAX_S) e.cooldown = { key: 'sched.err.cooldown' };
		else if (d.event === 'console') {
			if (!d.pattern.trim()) e.pattern = { key: 'sched.err.patternEmpty' };
			else
				try {
					new RegExp(d.pattern);
				} catch {
					e.pattern = { key: 'search.err.invalid' };
				}
		}
	}

	if (!d.steps.length) e.steps = { key: 'sched.err.noSteps' };
	else if (d.steps.length > MAX_STEPS) e.steps = { key: 'sched.err.tooManySteps', params: { n: MAX_STEPS } };
	d.steps.forEach((s, i) => {
		const k = `step.${i}`;
		if (s.action === 'wait' && (!Number.isInteger(s.seconds) || s.seconds < WAIT_MIN_S || s.seconds > WAIT_MAX_S)) e[k] = { key: 'sched.err.wait' };
		if (s.action === 'notify') {
			if (!webhooks.some((w) => w.id === s.webhook)) e[k] = { key: 'sched.err.webhook' };
			else if (!s.message.trim() || s.message.length > MESSAGE_MAX) e[k] = { key: 'sched.err.message', params: { n: MESSAGE_MAX } };
		}
		if (s.action === 'command') {
			const cmd = tpl?.commands.find((c) => c.key === s.command);
			if (!cmd) e[k] = { key: 'sched.err.command' };
			else
				for (const p of cmd.params) {
					const pe = paramError(p, s.args[p.key]);
					if (pe) e[`${k}.${p.key}`] = pe;
				}
		}
	});

	if (!Number.isInteger(d.attempts) || d.attempts < 1 || d.attempts > 10) e.retry = { key: 'sched.err.retry' };
	else if (!Number.isInteger(d.retryDelay) || d.retryDelay < 1 || d.retryDelay > 3600) e.retry = { key: 'sched.err.retry' };
	return e;
}

export const intervalSeconds = (d: Pick<ScheduleDraft, 'intervalValue' | 'intervalUnit'>) => d.intervalValue * UNIT_S[d.intervalUnit];

export function draftToBody(d: ScheduleDraft, tpl: Template | undefined): ScheduleBody {
	let trigger: Trigger;
	if (d.kind === 'interval') trigger = { type: 'interval', every_s: intervalSeconds(d) };
	else if (d.kind === 'cron') trigger = { type: 'cron', cron: draftToCron(d.cron) };
	else trigger = { type: 'event', event: d.event, cooldown_s: d.cooldown, ...(d.event === 'console' ? { pattern: d.pattern.trim() } : {}) };
	const steps: Step[] = d.steps.map((s): Step => {
		if (s.action === 'wait') return { action: 'wait', seconds: s.seconds };
		if (s.action === 'notify') return { action: 'notify', webhook: s.webhook, message: s.message.trim() };
		if (s.action === 'command') {
			const cmd = tpl?.commands.find((c) => c.key === s.command);
			return { action: 'command', command: s.command, args: cmd ? coerceVariables({ variables: cmd.params }, s.args) : s.args };
		}
		return { action: s.action };
	});
	return { name: d.name.trim(), enabled: d.enabled, trigger, steps, retry: { max_attempts: d.attempts, delay_s: d.retryDelay }, missed: d.missed };
}

/** Huecos que el servidor rellena en `message` y en los textos de `args` (docs/API.md). */
export function placeholders(d: Pick<ScheduleDraft, 'kind' | 'event'>): string[] {
	const out = ['{instance}', '{schedule}'];
	if (d.kind === 'event' && (d.event === 'player_join' || d.event === 'player_leave')) out.push('{player}');
	if (d.kind === 'event' && d.event === 'console') out.push('{line}');
	return out;
}

/* ---------- Descripciones ---------- */
export function describeTrigger(tr: Trigger): string {
	if (tr.type === 'cron') return describeCron(tr.cron);
	if (tr.type === 'interval') {
		const { value, unit } = splitInterval(tr.every_s);
		return `Cada ${value} ${unit === 'min' ? (value === 1 ? 'minuto' : 'minutos') : unit === 'h' ? (value === 1 ? 'hora' : 'horas') : value === 1 ? 'día' : 'días'}`;
	}
	return t(`event.${tr.event}` as MessageKey) === `event.${tr.event}` ? `Cuando ocurra «${tr.event}»` : t(`event.${tr.event}` as MessageKey);
}

export function describeStep(s: Step, tpl: Template | undefined, webhooks: readonly Webhook[]): string {
	switch (s.action) {
		case 'start':
		case 'stop':
		case 'restart':
		case 'backup':
			return t(`step.${s.action}` as MessageKey);
		case 'wait':
			return t('step.waitN', { n: s.seconds });
		case 'command':
			return t('step.commandN', { name: tpl?.commands.find((c) => c.key === s.command)?.label ?? s.command });
		case 'notify':
			return t('step.notifyN', { name: webhooks.find((w) => w.id === s.webhook)?.name ?? '?' });
	}
}
