<script lang="ts">
	import { clock, cronToDraft, dayLetter, dayName, describeCron, draftError, draftToCron, type CronDraft, type CronMode } from '#lib/cron.ts';
	import { formatDateTime } from '#lib/format.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { browserZone, nextRuns, sameClock } from '#lib/weekGrid.ts';

	let { draft = $bindable(), tz, now }: { draft: CronDraft; tz: string; now: number } = $props();

	const MODES: CronMode[] = ['daily', 'weekly', 'monthly', 'hours', 'minutes', 'custom'];
	// Orden de lunes a domingo; el valor es el número de día de cron (0 = domingo).
	const WEEK = [1, 2, 3, 4, 5, 6, 0];
	const expr = $derived(draftToCron(draft));
	const err = $derived(draftError(draft));
	const upcoming = $derived(err ? [] : nextRuns(expr, tz, now, 3));
	// Quien mira puede estar en otra zona que el equipo de Colmena: se dice también su hora.
	const here = browserZone();
	const foreign = $derived(!sameClock(tz, here, now));
	const time = $derived(clock(draft.hour, draft.minute));

	function setMode(m: CronMode) {
		// Al pasar a «avanzado» se conserva la expresión que ya había.
		draft = m === 'custom' ? { ...draft, mode: m, raw: expr } : { ...draft, mode: m };
	}
	function setTime(v: string) {
		const [h, m] = v.split(':').map(Number);
		if (Number.isFinite(h) && Number.isFinite(m)) draft = { ...draft, hour: h, minute: m };
	}
	function toggleDay(d: number) {
		draft = { ...draft, days: draft.days.includes(d) ? draft.days.filter((x) => x !== d) : [...draft.days, d] };
	}
	function setRaw(v: string) {
		const next = cronToDraft(v);
		// Si lo escrito se entiende, se sigue mostrando como «avanzado» hasta que la persona cambie de modo.
		draft = { ...next, mode: 'custom', raw: v };
	}
</script>

<div class="cron">
	<div class="field">
		<label for="cr-mode">{t('cron.when')}</label>
		<select id="cr-mode" class="input" value={draft.mode} onchange={(e) => setMode(e.currentTarget.value as CronMode)}>
			{#each MODES as m (m)}<option value={m}>{t(`cron.mode.${m}` as MessageKey)}</option>{/each}
		</select>
	</div>

	{#if draft.mode === 'minutes' || draft.mode === 'hours'}
		<div class="row">
			<div class="field">
				<label for="cr-every">{draft.mode === 'minutes' ? t('cron.everyMin') : t('cron.everyHour')}</label>
				<input id="cr-every" class="input" type="number" inputmode="numeric" min="1" max={draft.mode === 'minutes' ? 59 : 23} bind:value={draft.every} />
			</div>
			{#if draft.mode === 'hours'}
				<div class="field">
					<label for="cr-min">{t('cron.atMinute')}</label>
					<input id="cr-min" class="input" type="number" inputmode="numeric" min="0" max="59" bind:value={draft.minute} />
				</div>
			{/if}
		</div>
	{:else if draft.mode === 'custom'}
		<div class="field">
			<label for="cr-raw">{t('cron.expr')}</label>
			<input id="cr-raw" class="input mono" value={draft.raw} oninput={(e) => setRaw(e.currentTarget.value)} spellcheck="false" autocomplete="off" aria-describedby="cr-raw-h" aria-invalid={err ? 'true' : undefined} />
			<p id="cr-raw-h" class="hint">{t('cron.exprHelp')}</p>
		</div>
	{:else}
		<div class="row">
			<div class="field">
				<label for="cr-time">{t('cron.atTime')}</label>
				<input id="cr-time" class="input mono" type="time" value={time} onchange={(e) => setTime(e.currentTarget.value)} required />
			</div>
			{#if draft.mode === 'monthly'}
				<div class="field">
					<label for="cr-dom">{t('cron.dayOfMonth')}</label>
					<input id="cr-dom" class="input" type="number" inputmode="numeric" min="1" max="31" bind:value={draft.dom} />
				</div>
			{/if}
		</div>
		{#if draft.mode === 'weekly'}
			<div class="field">
				<span class="label" id="cr-days-l">{t('cron.days')}</span>
				<div class="days" role="group" aria-labelledby="cr-days-l">
					{#each WEEK as d (d)}
						<button type="button" class="btn sm day" class:on={draft.days.includes(d)} aria-pressed={draft.days.includes(d)} aria-label={dayName(d)} onclick={() => toggleDay(d)}>{dayLetter(d)}</button>
					{/each}
				</div>
			</div>
		{/if}
	{/if}

	<div class="preview" aria-live="polite">
		{#if err}
			<p class="err">{err === 'days' ? t('sched.err.days') : t('sched.err.cron')}</p>
		{:else}
			<p><strong>{describeCron(expr)}</strong> <span class="mono dim">{expr}</span></p>
			{#if upcoming.length}
				<p class="muted next">{t('cron.next')} {upcoming.map((u) => formatDateTime(u, tz)).join(' · ')}</p>
				{#if foreign}<p class="muted next">{t('cron.nextHere', { here })} {upcoming.map((u) => formatDateTime(u, here)).join(' · ')}</p>{/if}
			{/if}
		{/if}
	</div>
</div>

<style>
	.cron {
		display: grid;
		gap: 12px;
	}
	.row {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 12px;
	}
	.days {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
	}
	.day {
		width: var(--ctl-h);
		min-width: 40px;
		padding: 0;
	}
	.day.on {
		background: var(--accent-fill);
		border-color: var(--accent);
		color: var(--on-accent);
	}
	.preview {
		padding: 10px 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		background: var(--well);
		font-size: 14px;
		display: grid;
		gap: 4px;
	}
	.next {
		font-size: 13px;
	}
	@media (max-width: 480px) {
		.row {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
