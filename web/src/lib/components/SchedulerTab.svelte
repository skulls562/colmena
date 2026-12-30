<script lang="ts">
	import Help from './Help.svelte';
	import CalendarBlank from 'phosphor-svelte/lib/CalendarBlank';
	import ListBullets from 'phosphor-svelte/lib/ListBullets';
	import Play from 'phosphor-svelte/lib/Play';
	import { api } from '#lib/api.ts';
	import { formatDateTime, relativeTime } from '#lib/format.ts';
	import { t, tSavedError, type MessageKey } from '#lib/i18n/index.ts';
	import { deny, need, stepsCaps, type Perm } from '#lib/perms.ts';
	import { describeStep, describeTrigger, MAX_SCHEDULES } from '#lib/schedule.ts';
	import { can, errorMessage, session, templates, toast, upsertInstance } from '#lib/stores.svelte.ts';
	import type { Instance, Run, Schedule, Webhook } from '#lib/types.ts';
	import { browserZone, sameClock } from '#lib/weekGrid.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import EmptyState from './EmptyState.svelte';
	import ScheduleWizard from './ScheduleWizard.svelte';
	import WeekGrid from './WeekGrid.svelte';

	let { instance, titled = true }: { instance: Instance; titled?: boolean } = $props();
	const id = $derived(instance.id);
	const tpl = $derived(templates.list.find((x) => x.id === instance.template));
	const tz = $derived(instance.zone);
	const here = browserZone();

	let list = $state<Schedule[] | null>(null);
	let webhooks = $state<Webhook[]>([]);
	let error = $state<string | null>(null);
	// En pantallas estrechas la cuadrícula obliga a desplazarse de lado: empieza en la lista.
	let view = $state<'week' | 'list'>(typeof matchMedia === 'function' && matchMedia('(max-width: 640px)').matches ? 'list' : 'week');
	let selectedId = $state<string | null>(null);
	let runs = $state<Run[] | null>(null);
	let wizard = $state(false);
	let editing = $state<Schedule | null>(null);
	let delAsk = $state(false);
	let now = $state(Date.now());
	let seq = 0;

	const adminPerm = $derived(need(instance.access, 'owner'));
	const runPerm = $derived(can.on(instance, 'power', 'operator'));
	const createPerm = $derived(adminPerm.ok && (list?.length ?? 0) >= MAX_SCHEDULES ? { ok: false, reason: t('sched.max', { n: MAX_SCHEDULES }) } : adminPerm);
	// Las horas son las de esa zona, no las de quien mira: se dice, y su dueño puede pasarlas a la suya.
	const foreign = $derived(!sameClock(tz, here, now));
	let zoneAsk = $state(false);
	async function useMyZone() {
		try {
			upsertInstance(await api.patchInstance(id, { timezone: here }));
			await load();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	const selected = $derived(list?.find((s) => s.id === selectedId) ?? null);

	$effect(() => {
		const tick = setInterval(() => (now = Date.now()), 30_000);
		return () => clearInterval(tick);
	});

	async function load() {
		const mine = ++seq;
		error = null;
		try {
			const [l, w] = await Promise.all([api.listSchedules(id), can.owns(instance) ? api.listWebhooks().catch(() => [] as Webhook[]) : Promise.resolve([] as Webhook[])]);
			if (mine !== seq) return;
			list = l;
			webhooks = w;
			if (selectedId && !l.some((s) => s.id === selectedId)) selectedId = null;
		} catch (e) {
			if (mine === seq) error = errorMessage(e);
		}
	}
	$effect(() => {
		void id;
		list = null;
		selectedId = null;
		load();
	});

	// Mientras algo se ejecuta, se vuelve a preguntar cada pocos segundos para ver cómo termina.
	const busy = $derived(!!list?.some((s) => s.running) || !!runs?.some((r) => r.status === 'running'));
	$effect(() => {
		if (!busy) return;
		const poll = setInterval(() => {
			load();
			if (selectedId) loadRuns(selectedId, true);
		}, 2000);
		return () => clearInterval(poll);
	});

	async function loadRuns(sid: string, quiet = false) {
		if (!quiet) runs = null;
		try {
			const r = await api.listRuns(id, sid);
			if (selectedId === sid) runs = r;
		} catch {
			if (selectedId === sid) runs = [];
		}
	}
	function select(sid: string) {
		selectedId = selectedId === sid ? null : sid;
		if (selectedId) loadRuns(sid);
		now = Date.now();
	}

	async function toggle(s: Schedule) {
		try {
			const u = await api.patchSchedule(id, s.id, { enabled: !s.enabled });
			list = (list ?? []).map((x) => (x.id === u.id ? u : x));
			toast(t(u.enabled ? 'sched.nowOn' : 'sched.nowOff', { name: u.name }));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	/** Lanzarla pide poder hacer cada paso; una apagada solo la lanza un administrador. */
	function runOf(s: Schedule): Perm {
		if (!runPerm.ok) return runPerm;
		if (!s.enabled && !adminPerm.ok) return adminPerm;
		return stepsCaps(s.steps).every((c) => can.sees(instance, c)) ? runPerm : deny(t('perm.noArea'));
	}
	const mayRun = $derived(selected ? runOf(selected) : runPerm);
	async function runNow(s: Schedule) {
		try {
			await api.runSchedule(id, s.id);
			toast(t('sched.started', { name: s.name }));
			list = (list ?? []).map((x) => (x.id === s.id ? { ...x, running: true } : x));
			if (selectedId === s.id) loadRuns(s.id);
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	async function remove() {
		const s = selected;
		if (!s) return;
		try {
			await api.deleteSchedule(id, s.id);
			toast(t('sched.deleted', { name: s.name }));
			selectedId = null;
			await load();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	function openWizard(s: Schedule | null) {
		editing = s;
		wizard = true;
	}
	function saved(s: Schedule) {
		selectedId = s.id;
		loadRuns(s.id);
		load();
	}
	const nextText = (s: Schedule) => (!s.enabled ? t('sched.off') : s.next_run_at ? `${relativeTime(s.next_run_at, now)} · ${formatDateTime(s.next_run_at, tz)}` : s.trigger.type === 'event' ? t('sched.byEvent') : '—');
	const runCause = (c: string) => {
		const k = `sched.cause.${c}` as MessageKey;
		const x = t(k);
		return x === k ? c : x;
	};
</script>

<div class="head">
	<div class="shead" class:push={!titled}>
		<h2 class:sr-only={!titled}>{t('tab.scheduler')}</h2>
			<Help topic={t('tab.scheduler')} text={t('sched.lead')} />
		</div>
	<div class="tools">
		<div class="seg" role="group" aria-label={t('sched.view')}>
			<button class="btn sm" class:on={view === 'week'} aria-pressed={view === 'week'} onclick={() => (view = 'week')}><CalendarBlank size={16} />{t('sched.viewWeek')}</button>
			<button class="btn sm" class:on={view === 'list'} aria-pressed={view === 'list'} onclick={() => (view = 'list')}><ListBullets size={16} />{t('sched.viewList')}</button>
		</div>
		<button class="btn primary" disabled={!createPerm.ok} title={createPerm.reason} onclick={() => openWizard(null)}>{t('sched.new')}</button>
	</div>
</div>
{#if !adminPerm.ok}<p class="note perm" role="note">{t('sched.viewerNote')}</p>{/if}
{#if foreign}
	<p class="note perm" role="note">
		{t('sched.tzForeign', { tz, here })}
		{#if adminPerm.ok}<button class="btn sm" onclick={() => (zoneAsk = true)}>{t('sched.tzUse')}</button>{/if}
	</p>
{/if}

{#if error}
	<EmptyState tone="error" title={t('sched.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !list}
	<div class="skeleton" style="height:320px" aria-busy="true"></div>
{:else if !list.length}
	<EmptyState title={t('sched.emptyTitle')} body={t('sched.emptyBody')}>
		{#if createPerm.ok}<button class="btn primary" onclick={() => openWizard(null)}>{t('sched.new')}</button>{/if}
	</EmptyState>
{:else}
	{#if view === 'week'}
		<WeekGrid schedules={list} {tz} {now} selected={selectedId} onselect={select} />
		{#if list.some((s) => !s.enabled)}
			<p class="off muted">{t('sched.disabledNote', { names: list.filter((s) => !s.enabled).map((s) => s.name).join(', ') })}</p>
		{/if}
	{:else}
		<ul class="rows card">
			{#each list as s (s.id)}
				<li class="r" class:sel={selectedId === s.id} class:dis={!s.enabled}>
					<button class="main" aria-expanded={selectedId === s.id} onclick={() => select(s.id)}>
						<span class="nm">{s.name}{#if s.running}<span class="run">&nbsp;·&nbsp;{t('sched.running')}</span>{/if}</span>
						<span class="muted tr">{describeTrigger(s.trigger)}</span>
						<span class="muted nx">{nextText(s)}</span>
					</button>
					<button class="sw" role="switch" aria-checked={s.enabled} aria-label={t('sched.toggle', { name: s.name })} disabled={!adminPerm.ok} title={adminPerm.reason} onclick={() => toggle(s)}><span class="knob"></span></button>
				</li>
			{/each}
		</ul>
	{/if}

	{#if selected}
		<section class="panel card" aria-labelledby="sp-h">
			<div class="ph">
				<div>
					<h3 id="sp-h">{selected.name}</h3>
					<p class="muted">{describeTrigger(selected.trigger)} · {t('sched.next')}: {nextText(selected)}</p>
				</div>
				<div class="pa">
					<button class="btn sm" disabled={!mayRun.ok || selected.running} title={selected.running ? t('sched.alreadyRunning') : mayRun.reason} onclick={() => runNow(selected)}><Play size={14} weight="fill" />{t('sched.runNow')}</button>
					<button class="btn sm" disabled={!adminPerm.ok} title={adminPerm.reason} onclick={() => toggle(selected)}>{selected.enabled ? t('sched.disable') : t('sched.enable')}</button>
					<button class="btn sm" disabled={!adminPerm.ok} title={adminPerm.reason} onclick={() => openWizard(selected)}>{t('sched.editBtn')}</button>
					<button class="btn sm danger" disabled={!adminPerm.ok} title={adminPerm.reason} onclick={() => (delAsk = true)}>{t('backups.delete')}</button>
				</div>
			</div>
			<div class="cols">
				<div>
					<h4>{t('sched.steps')}</h4>
					<ol class="plan">{#each selected.steps as st, i (i)}<li>{describeStep(st, tpl, webhooks)}</li>{/each}</ol>
					<p class="hint">{t('sched.retryLine', { n: selected.retry.max_attempts, s: selected.retry.delay_s })} · {t(`sched.missedLine.${selected.missed}` as MessageKey)}</p>
				</div>
				<div>
					<h4>{t('sched.history')}</h4>
					{#if !runs}
						<div class="skeleton" style="height:90px" aria-busy="true"></div>
					{:else if !runs.length}
						<p class="muted">{t('sched.noRuns')}</p>
					{:else}
						<table class="tbl runs">
							<thead><tr><th>{t('sched.runWhen')}</th><th>{t('sched.runResult')}</th></tr></thead>
							<tbody>
								{#each runs as r (r.id)}
									<tr>
										<td><span title={formatDateTime(r.started_at, tz)}>{relativeTime(r.started_at, now)}</span> <span class="muted">·&nbsp;{runCause(r.cause)}{#if r.user}&nbsp;·&nbsp;{r.user}{/if}</span></td>
										<td>
											<span class="rs" data-s={r.status}>{t(`sched.run.${r.status}` as MessageKey)}</span>
											{#if r.status === 'failed'}<span class="muted">&nbsp;·&nbsp;{t('sched.failedAt', { n: r.step + 1, a: r.attempts })}</span>{/if}
											{#if r.error}<div class="err sm">{tSavedError(r)}</div>{/if}
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					{/if}
				</div>
			</div>
		</section>
	{/if}
{/if}

<ScheduleWizard bind:open={wizard} instance={instance} template={tpl} {webhooks} existing={editing} onsaved={saved} />
<ConfirmDialog bind:open={delAsk} title={t('sched.deleteTitle')} body={t('sched.deleteBody', { name: selected?.name ?? '' })} confirmLabel={t('backups.delete')} onconfirm={remove} />
<ConfirmDialog bind:open={zoneAsk} title={t('sched.tzUse')} body={t('sched.tzUseBody', { tz, here })} confirmLabel={t('sched.tzUse')} onconfirm={useMyZone} />

<style>
	.head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 12px 24px;
		flex-wrap: wrap;
		margin-bottom: 12px;
	}
	.tools {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		align-items: center;
	}
	.perm {
		margin-bottom: 12px;
	}
	.off {
		font-size: 13px;
		margin-top: 8px;
	}
	.rows li {
		display: flex;
		align-items: center;
		gap: 8px;
		border-bottom: 1px solid var(--rule);
	}
	.rows li:last-child {
		border-bottom: 0;
	}
	.r.sel {
		background: color-mix(in srgb, var(--accent) 7%, transparent);
	}
	.r.dis .nm {
		color: var(--muted);
	}
	.main {
		flex: 1;
		min-width: 0;
		display: grid;
		grid-template-columns: minmax(0, 1.2fr) minmax(0, 1.4fr) minmax(0, 1.2fr);
		gap: 4px 16px;
		align-items: center;
		padding: 10px 14px;
		min-height: 52px;
		background: none;
		border: 0;
		color: var(--text);
		text-align: left;
		cursor: pointer;
		font-size: 14px;
	}
	.nm {
		font-weight: 500;
	}
	.run {
		color: var(--accent-text);
		font-weight: 400;
	}
	.tr,
	.nx {
		font-size: 13px;
	}
	.sw {
		flex: none;
		position: relative;
		width: 44px;
		height: 44px;
		margin-right: 6px;
		background: none;
		border: 0;
		cursor: pointer;
	}
	.sw::before {
		content: '';
		position: absolute;
		left: 6px;
		top: 12px;
		width: 32px;
		height: 20px;
		border-radius: 6px;
		border: 1px solid var(--edge);
		background: var(--well);
		transition: background var(--t);
	}
	.knob {
		position: absolute;
		top: 15px;
		left: 9px;
		width: 14px;
		height: 14px;
		border-radius: 4px;
		background: var(--muted);
		transition: transform var(--t), background var(--t);
	}
	.sw[aria-checked='true']::before {
		background: var(--accent-fill);
		border-color: var(--accent);
	}
	.sw[aria-checked='true'] .knob {
		transform: translateX(12px);
		background: #fff;
	}
	.sw:disabled {
		opacity: 0.45;
		cursor: not-allowed;
	}
	.panel {
		margin-top: 16px;
		padding: 18px;
		display: grid;
		gap: 16px;
	}
	.ph {
		display: flex;
		justify-content: space-between;
		gap: 12px;
		flex-wrap: wrap;
	}
	.pa {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
		align-items: flex-start;
	}
	.cols {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 1.3fr);
		gap: 24px;
	}
	h4 {
		font-size: 13px;
		font-weight: 500;
		color: var(--muted);
		margin-bottom: 6px;
	}
	.plan {
		margin: 0;
		padding-left: 20px;
		display: grid;
		gap: 3px;
		font-size: 14px;
	}
	.rs[data-s='ok'] {
		color: var(--ok-text);
	}
	.rs[data-s='failed'] {
		color: var(--bad-text);
	}
	.rs[data-s='running'] {
		color: var(--accent-text);
	}
	.sm {
		font-size: 12px;
	}
	.runs td {
		vertical-align: top;
		font-size: 13px;
	}
	@media (max-width: 760px) {
		.cols {
			grid-template-columns: minmax(0, 1fr);
		}
		.main {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
