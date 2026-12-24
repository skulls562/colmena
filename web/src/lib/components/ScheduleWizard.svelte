<script lang="ts">
	import ArrowDown from 'phosphor-svelte/lib/ArrowDown';
	import ArrowUp from 'phosphor-svelte/lib/ArrowUp';
	import X from 'phosphor-svelte/lib/X';
	import { api } from '#lib/api.ts';
	import { DEFAULT_CRON } from '#lib/cron.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import {
		ACTIONS,
		describeStep,
		describeTrigger,
		draftToBody,
		emptyDraft,
		MAX_STEPS,
		newStep,
		placeholders,
		scheduleToDraft,
		validateDraft,
		type DraftErrors,
		type ScheduleDraft,
		type StepAction,
		type StepDraft
	} from '#lib/schedule.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance, Schedule, Template, Webhook } from '#lib/types.ts';
	import CronEditor from './CronEditor.svelte';
	import Dialog from './Dialog.svelte';
	import VariableField from './VariableField.svelte';

	let {
		open = $bindable(false),
		instance,
		template,
		webhooks,
		existing = null,
		isAdmin,
		onsaved
	}: { open: boolean; instance: Instance; template: Template | undefined; webhooks: Webhook[]; existing: Schedule | null; isAdmin: boolean; onsaved: (s: Schedule) => void } = $props();

	const STEPS = ['when', 'what', 'review'] as const;
	let step = $state<(typeof STEPS)[number]>('when');
	let draft = $state<ScheduleDraft>(emptyDraft());
	let showErrors = $state(false);
	let saving = $state(false);
	let topError = $state('');
	let now = $state(Date.now());
	const tz = $derived(instance.timezone);

	$effect(() => {
		if (!open) return;
		draft = existing ? scheduleToDraft(existing) : emptyDraft();
		step = 'when';
		showErrors = false;
		topError = '';
		now = Date.now();
	});

	const errors = $derived<DraftErrors>(validateDraft(draft, template, webhooks));
	const stepKeys: Record<(typeof STEPS)[number], (k: string) => boolean> = {
		when: (k) => k === 'name' || k === 'trigger' || k === 'cooldown' || k === 'pattern',
		what: (k) => k === 'steps' || k.startsWith('step.'),
		review: (k) => k === 'retry'
	};
	const stepErrors = (s: (typeof STEPS)[number]) => Object.keys(errors).filter(stepKeys[s]);
	const idx = $derived(STEPS.indexOf(step));
	const msg = (k: string) => (errors[k] ? t(errors[k].key, errors[k].params) : '');

	function next() {
		showErrors = true;
		if (stepErrors(step).length) return;
		showErrors = false;
		step = STEPS[idx + 1];
	}
	function back() {
		showErrors = false;
		step = STEPS[idx - 1];
	}

	async function save() {
		showErrors = true;
		if (Object.keys(errors).length) {
			const bad = STEPS.find((s) => stepErrors(s).length);
			if (bad) step = bad;
			return;
		}
		saving = true;
		topError = '';
		try {
			const body = draftToBody(draft, template);
			const s = existing ? await api.patchSchedule(instance.id, existing.id, body) : await api.createSchedule(instance.id, body);
			toast(t(existing ? 'sched.saved' : 'sched.created', { name: s.name }));
			onsaved(s);
			open = false;
		} catch (e) {
			topError = errorMessage(e);
		} finally {
			saving = false;
		}
	}

	/* ---------- Pasos ---------- */
	function addStep(action: StepAction) {
		if (draft.steps.length >= MAX_STEPS) return;
		const s = newStep(action);
		if (action === 'command') s.command = template?.commands[0]?.key ?? '';
		if (action === 'notify') s.webhook = webhooks[0]?.id ?? '';
		draft.steps = [...draft.steps, s];
	}
	function move(i: number, d: -1 | 1) {
		const to = i + d;
		if (to < 0 || to >= draft.steps.length) return;
		const copy = [...draft.steps];
		[copy[i], copy[to]] = [copy[to], copy[i]];
		draft.steps = copy;
	}
	const remove = (i: number) => (draft.steps = draft.steps.filter((_, k) => k !== i));
	function setAction(s: StepDraft, a: StepAction) {
		s.action = a;
		if (a === 'command' && !s.command) s.command = template?.commands[0]?.key ?? '';
		if (a === 'notify' && !s.webhook) s.webhook = webhooks[0]?.id ?? '';
	}
	function setCommand(s: StepDraft, key: string) {
		s.command = key;
		s.args = {};
	}
	const commandOf = (s: StepDraft) => template?.commands.find((c) => c.key === s.command);
	const holes = $derived(placeholders(draft));
	function insertHole(s: StepDraft, h: string) {
		s.message = `${s.message}${s.message && !s.message.endsWith(' ') ? ' ' : ''}${h}`;
	}
	const summary = $derived(draft.steps.map((s) => describeStep(draftToBody({ ...draft, steps: [s] }, template).steps[0], template, webhooks)));
	const triggerText = $derived(describeTrigger(draftToBody(draft, template).trigger));
</script>

<Dialog bind:open label={existing ? t('sched.edit') : t('sched.new')} wide>
	<div class="box">
		<div class="top">
			<h2>{existing ? t('sched.edit') : t('sched.new')}</h2>
			<ol class="stepper" aria-label={t('sched.stepsLabel')}>
				{#each STEPS as s, i (s)}
					<li aria-current={step === s ? 'step' : undefined} class:done={i < idx}><span class="n mono">{i + 1}</span>{t(`sched.step.${s}` as MessageKey)}</li>
				{/each}
			</ol>
		</div>

		{#if step === 'when'}
			<div class="field">
				<label for="sw-name">{t('sched.name')}</label>
				<input id="sw-name" class="input" bind:value={draft.name} maxlength="60" placeholder={t('sched.namePh')} autocomplete="off" aria-invalid={showErrors && errors.name ? 'true' : undefined} aria-describedby="sw-name-h" />
				<p id="sw-name-h" class={showErrors && errors.name ? 'err' : 'hint'}>{showErrors && errors.name ? msg('name') : t('sched.nameHelp')}</p>
			</div>

			<div class="field">
				<span class="label" id="sw-kind-l">{t('sched.trigger')}</span>
				<div class="seg kinds" role="group" aria-labelledby="sw-kind-l">
					{#each ['cron', 'interval', 'event'] as const as k (k)}
						<button type="button" class="btn" class:on={draft.kind === k} aria-pressed={draft.kind === k} onclick={() => (draft.kind = k)}>{t(`sched.kind.${k}` as MessageKey)}</button>
					{/each}
				</div>
			</div>

			{#if draft.kind === 'cron'}
				<CronEditor bind:draft={draft.cron} {tz} {now} />
				<p class="hint">{t('sched.tz', { tz: tz || t('sched.tzSystem') })}</p>
			{:else if draft.kind === 'interval'}
				<div class="row">
					<div class="field">
						<label for="sw-iv">{t('sched.every')}</label>
						<input id="sw-iv" class="input" type="number" inputmode="numeric" min="1" bind:value={draft.intervalValue} aria-invalid={showErrors && errors.trigger ? 'true' : undefined} />
					</div>
					<div class="field">
						<label for="sw-iu">{t('sched.unit')}</label>
						<select id="sw-iu" class="input" bind:value={draft.intervalUnit}>
							<option value="min">{t('sched.unit.min')}</option>
							<option value="h">{t('sched.unit.h')}</option>
							<option value="d">{t('sched.unit.d')}</option>
						</select>
					</div>
				</div>
				<p class={showErrors && errors.trigger ? 'err' : 'hint'}>{showErrors && errors.trigger ? msg('trigger') : t('sched.intervalHelp')}</p>
			{:else}
				<div class="field">
					<label for="sw-ev">{t('sched.event')}</label>
					<select id="sw-ev" class="input" bind:value={draft.event}>
						{#each template?.events ?? [] as ev (ev)}<option value={ev}>{t(`event.${ev}` as MessageKey)}</option>{/each}
					</select>
					<p class={showErrors && errors.trigger ? 'err' : 'hint'}>{showErrors && errors.trigger ? msg('trigger') : t('sched.eventHelp')}</p>
				</div>
				{#if draft.event === 'console'}
					<div class="field">
						<label for="sw-pat">{t('sched.pattern')}</label>
						<input id="sw-pat" class="input mono" bind:value={draft.pattern} spellcheck="false" autocomplete="off" aria-invalid={showErrors && errors.pattern ? 'true' : undefined} aria-describedby="sw-pat-h" />
						<p id="sw-pat-h" class={showErrors && errors.pattern ? 'err' : 'hint'}>{showErrors && errors.pattern ? msg('pattern') : t('sched.patternHelp')}</p>
					</div>
				{/if}
				<div class="field">
					<label for="sw-cd">{t('sched.cooldown')}</label>
					<input id="sw-cd" class="input" type="number" inputmode="numeric" min="5" bind:value={draft.cooldown} aria-invalid={showErrors && errors.cooldown ? 'true' : undefined} aria-describedby="sw-cd-h" />
					<p id="sw-cd-h" class={showErrors && errors.cooldown ? 'err' : 'hint'}>{showErrors && errors.cooldown ? msg('cooldown') : t('sched.cooldownHelp')}</p>
				</div>
			{/if}
		{:else if step === 'what'}
			<p class="muted lead">{t('sched.whatLead')}</p>
			{#if showErrors && errors.steps}<p class="err" role="alert">{msg('steps')}</p>{/if}
			<ol class="list">
				{#each draft.steps as s, i (s.uid)}
					{@const k = `step.${i}`}
					<li class="st">
						<div class="sh">
							<span class="n mono">{i + 1}</span>
							<label class="sr-only" for="sw-a-{s.uid}">{t('sched.stepKind', { n: i + 1 })}</label>
							<select id="sw-a-{s.uid}" class="input act" value={s.action} onchange={(e) => setAction(s, e.currentTarget.value as StepAction)}>
								{#each ACTIONS as a (a)}<option value={a}>{t(`step.kind.${a}` as MessageKey)}</option>{/each}
							</select>
							<div class="ctl">
								<button type="button" class="btn sm ghost icon" aria-label={t('sched.moveUp')} disabled={i === 0} onclick={() => move(i, -1)}><ArrowUp size={16} /></button>
								<button type="button" class="btn sm ghost icon" aria-label={t('sched.moveDown')} disabled={i === draft.steps.length - 1} onclick={() => move(i, 1)}><ArrowDown size={16} /></button>
								<button type="button" class="btn sm ghost icon" aria-label={t('sched.removeStep', { n: i + 1 })} disabled={draft.steps.length === 1} onclick={() => remove(i)}><X size={16} /></button>
							</div>
						</div>
						{#if s.action === 'wait'}
							<div class="field">
								<label for="sw-w-{s.uid}">{t('sched.waitSeconds')}</label>
								<input id="sw-w-{s.uid}" class="input" type="number" inputmode="numeric" min="1" max="3600" bind:value={s.seconds} aria-invalid={showErrors && errors[k] ? 'true' : undefined} />
							</div>
						{:else if s.action === 'command'}
							<div class="field">
								<label for="sw-c-{s.uid}">{t('sched.command')}</label>
								<select id="sw-c-{s.uid}" class="input" value={s.command} onchange={(e) => setCommand(s, e.currentTarget.value)}>
									{#each template?.commands ?? [] as c (c.key)}<option value={c.key}>{c.label}</option>{/each}
								</select>
								<p class="hint">{commandOf(s)?.description || t('sched.commandHelp')}</p>
							</div>
							{#each commandOf(s)?.params ?? [] as p (p.key)}
								<VariableField variable={p} bind:value={s.args[p.key]} show={showErrors} idPrefix="sw-p-{s.uid}" />
							{/each}
							{#if !(template?.commands.length)}<p class="note warn">{t('sched.noCommands')}</p>{/if}
						{:else if s.action === 'notify'}
							{#if !webhooks.length}
								<p class="note warn">{t('sched.noWebhooks')} {#if isAdmin}<a href="/admin?seccion=avisos">{t('sched.createWebhook')}</a>{/if}</p>
							{:else}
								<div class="field">
									<label for="sw-n-{s.uid}">{t('sched.webhook')}</label>
									<select id="sw-n-{s.uid}" class="input" bind:value={s.webhook}>
										{#each webhooks as w (w.id)}<option value={w.id}>{w.name} · {w.host}</option>{/each}
									</select>
								</div>
								<div class="field">
									<label for="sw-m-{s.uid}">{t('sched.message')}</label>
									<input id="sw-m-{s.uid}" class="input" bind:value={s.message} maxlength="200" aria-invalid={showErrors && errors[k] ? 'true' : undefined} />
									<div class="holes" role="group" aria-label={t('sched.holes')}>
										{#each holes as h (h)}<button type="button" class="btn sm mono" onclick={() => insertHole(s, h)}>{h}</button>{/each}
									</div>
								</div>
							{/if}
						{:else}
							<p class="hint">{t(`step.hint.${s.action}` as MessageKey)}</p>
						{/if}
						{#if showErrors && errors[k]}<p class="err" role="alert">{msg(k)}</p>{/if}
					</li>
				{/each}
			</ol>
			<div class="add" role="group" aria-label={t('sched.addStep')}>
				<span class="muted">{t('sched.addStep')}</span>
				{#each ACTIONS as a (a)}
					<button type="button" class="btn sm" disabled={draft.steps.length >= MAX_STEPS} onclick={() => addStep(a)}>{t(`step.kind.${a}` as MessageKey)}</button>
				{/each}
			</div>
			<p class="hint">{t('sched.stepCount', { n: draft.steps.length, max: MAX_STEPS })}</p>
		{:else}
			<div class="sum">
				<p><strong>{draft.name.trim() || t('sched.unnamed')}</strong></p>
				<p class="muted">{triggerText}{#if draft.kind === 'cron'}&nbsp;·&nbsp;{t('sched.tz', { tz: tz || t('sched.tzSystem') })}{/if}</p>
				<ol class="plan">{#each summary as line, i (i)}<li>{line}</li>{/each}</ol>
			</div>
			<div class="row">
				<div class="field">
					<label for="sw-att">{t('sched.attempts')}</label>
					<input id="sw-att" class="input" type="number" inputmode="numeric" min="1" max="10" bind:value={draft.attempts} aria-invalid={showErrors && errors.retry ? 'true' : undefined} />
				</div>
				<div class="field">
					<label for="sw-rd">{t('sched.retryDelay')}</label>
					<input id="sw-rd" class="input" type="number" inputmode="numeric" min="1" max="3600" bind:value={draft.retryDelay} aria-invalid={showErrors && errors.retry ? 'true' : undefined} />
				</div>
			</div>
			<p class={showErrors && errors.retry ? 'err' : 'hint'}>{showErrors && errors.retry ? msg('retry') : t('sched.retryHelp')}</p>
			<div class="field">
				<label for="sw-missed">{t('sched.missed')}</label>
				<select id="sw-missed" class="input" bind:value={draft.missed}>
					<option value="skip">{t('sched.missed.skip')}</option>
					<option value="run_once">{t('sched.missed.run_once')}</option>
				</select>
				<p class="hint">{t('sched.missedHelp')}</p>
			</div>
			<label class="check"><input type="checkbox" bind:checked={draft.enabled} />{t('sched.enabled')}</label>
			{#if topError}<p class="err" role="alert">{topError}</p>{/if}
		{/if}

		<div class="foot">
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
			<span class="sp"></span>
			{#if idx > 0}<button type="button" class="btn" onclick={back}>{t('wizard.back')}</button>{/if}
			{#if step !== 'review'}
				<button type="button" class="btn primary" onclick={next}>{t('wizard.next')}</button>
			{:else}
				<button type="button" class="btn primary" disabled={saving} onclick={save}>{saving ? t('common.saving') : existing ? t('common.save') : t('sched.create')}</button>
			{/if}
		</div>
	</div>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 16px;
		padding: 22px;
	}
	.top {
		display: grid;
		gap: 12px;
	}
	.stepper {
		margin: 0;
		padding: 0;
		list-style: none;
		display: flex;
		gap: 4px 20px;
		flex-wrap: wrap;
		font-size: 13px;
		color: var(--dim);
	}
	.stepper li {
		display: inline-flex;
		align-items: center;
		gap: 8px;
	}
	.stepper li[aria-current='step'] {
		color: var(--text);
	}
	.stepper li.done {
		color: var(--muted);
	}
	.n {
		display: inline-grid;
		place-items: center;
		width: 22px;
		height: 22px;
		border: 1px solid var(--edge);
		border-radius: 4px;
		font-size: 12px;
	}
	[aria-current='step'] .n {
		border-color: var(--accent);
		color: var(--accent-text);
	}
	.row {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 12px;
	}
	.kinds {
		flex-wrap: wrap;
	}
	.kinds .btn {
		flex: 1 1 auto;
	}
	.lead {
		font-size: 14px;
	}
	.list {
		display: grid;
		gap: 10px;
		margin: 0;
		padding: 0;
	}
	.st {
		display: grid;
		gap: 10px;
		padding: 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
	}
	.sh {
		display: flex;
		align-items: center;
		gap: 10px;
	}
	.act {
		flex: 1 1 auto;
		max-width: 260px;
	}
	.ctl {
		margin-left: auto;
		display: flex;
	}
	.add {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		align-items: center;
	}
	.holes {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
		margin-top: 2px;
	}
	.sum {
		padding: 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
		display: grid;
		gap: 6px;
	}
	.plan {
		margin: 4px 0 0;
		padding-left: 20px;
		display: grid;
		gap: 2px;
		font-size: 14px;
	}
	.foot {
		display: flex;
		gap: 8px;
		align-items: center;
		flex-wrap: wrap;
	}
	.sp {
		flex: 1;
	}
	@media (max-width: 520px) {
		.row {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
