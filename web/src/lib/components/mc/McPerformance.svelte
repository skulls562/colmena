<!-- Refero 96a95e41-7c23-4cf7-85fd-2485e62dbe26 (Linear): fondo atenuado del <dialog>, en Dialog.svelte; botones .btn de Axiom 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 en app.css. Sin otro bloque copiado. -->
<script lang="ts">
	import { untrack } from 'svelte';
	import { api } from '#lib/api.ts';
	import { focusHeading } from '#lib/focus.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, tPerfAdvice, tPerfNote, tPerfTitle, tPerfUploadNotice, tSavedError, tUpdateNote, tUpdateRisk, tUpdateTitle, type MessageKey } from '#lib/i18n/index.ts';
	import { safeSparkLink } from '#lib/minecraft/guards.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import { createFollower, finalOutcome, type Follower } from '#lib/minecraft/taskFollow.ts';
	import type { McPerformanceView, McUpdatePreview } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance, Task } from '#lib/types.ts';
	import Dialog from '../Dialog.svelte';
	import McTaskLive from './McTaskLive.svelte';

	let { open = $bindable(false), inst }: { open: boolean; inst: Instance } = $props();

	let perf = $state<McPerformanceView | null>(null);
	let loading = $state(false);
	let soon = $state(false);
	let error = $state<string | null>(null);

	let sparkPreview = $state<McUpdatePreview | null>(null);
	let sparkAccepted = $state<Record<string, boolean>>({});
	let installing = $state(false);
	let active = $state<Task[]>([]);
	/** Informe que acaba de terminar: se resalta sin cerrar y reabrir. */
	let freshReport = $state('');
	let reportNote = $state('');
	let follower: Follower | null = null;
	let installedUpdate = '';

	const sparkBlocked = $derived(!!sparkPreview?.risks.some((r) => r.level === 'blocked'));
	const sparkConfirm = $derived((sparkPreview?.risks ?? []).filter((r) => r.level === 'confirm'));
	const sparkAllAccepted = $derived(sparkConfirm.every((r) => sparkAccepted[r.id]));

	let seconds = $state(30);
	let share = $state(false);
	let acceptUpload = $state(false);
	let measuring = $state(false);

	async function load() {
		loading = true;
		error = null;
		soon = false;
		try {
			perf = await api.mcPerformance(inst.id);
		} catch (e) {
			if (isSoon(e)) soon = true;
			else error = errorMessage(e);
		} finally {
			loading = false;
		}
	}

	async function finished(task: Task) {
		const wasInstall = !!installedUpdate;
		await load();
		if (wasInstall) {
			const id = installedUpdate;
			installedUpdate = '';
			try {
				const o = finalOutcome(await api.mcUpdateGet(inst.id, id));
				if (o) toast(t(`mc.up.out.${o}` as MessageKey), o === 'failed' || o === 'auto_reverted' ? 'error' : 'info');
				return;
			} catch {
				// Sin la ficha, vale el resultado de la tarea.
			}
		}
		// El Ref de la tarea de medir es el id del informe: ese es el que se resalta y se anuncia.
		const fresh = task.status === 'done' ? perf?.reports.find((r) => r.id === task.ref) : undefined;
		if (fresh) {
			freshReport = fresh.id;
			reportNote = t('mc.pf.reportReady', { title: tPerfTitle(fresh) || t(`mc.pf.state.${fresh.state}` as MessageKey) });
		}
		if (task.status === 'failed') {
			reportNote = t('mc.pf.reportFailed', { error: tSavedError(task) });
			toast(reportNote, 'error');
		}
	}

	// Al abrir se sigue lo que haya en marcha (una instalación o una medida); al cerrar se deja de preguntar.
	// `inst` se renueva con cada métrica: se mira solo su id para que el seguimiento no se reinicie a mitad de una medida.
	const instId = $derived(inst.id);
	$effect(() => {
		if (!open) return;
		const id = instId;
		untrack(() => {
			sparkPreview = null;
			freshReport = '';
			reportNote = '';
			follower = createFollower({ list: () => api.listTasks(id), onActive: (a) => (active = a), onFinished: (task) => finished(task) });
			load().then(() => follower?.poke());
		});
		return () => {
			follower?.stop();
			follower = null;
			active = [];
		};
	});

	async function previewSpark() {
		try {
			sparkAccepted = {};
			sparkPreview = await api.mcPerformanceInstallPreview(inst.id);
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}

	async function installSpark() {
		if (!sparkPreview || installing || sparkBlocked || !sparkAllAccepted) return;
		installing = true;
		try {
			const started = await api.mcPerformanceInstall(inst.id, { auto_revert: true, accept: sparkConfirm.map((r) => r.id) });
			installedUpdate = started.update?.id ?? '';
			toast(t('mc.pf.installStarted'));
			sparkPreview = null;
			follower?.poke();
			await load();
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			installing = false;
		}
	}

	async function runProfile(e: SubmitEvent) {
		e.preventDefault();
		if (measuring || !perf?.online) return;
		if (share && !acceptUpload) return;
		measuring = true;
		try {
			await api.mcPerformanceProfile(inst.id, {
				seconds: Math.min(120, Math.max(10, Math.round(seconds))),
				share,
				accept_upload: share && acceptUpload
			});
			toast(t('mc.pf.started'));
			follower?.poke();
			await load();
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			measuring = false;
		}
	}
</script>

<Dialog bind:open label={t('mc.pf.title')}>
	<div class="box">
		<h2 {@attach focusHeading}>{t('mc.pf.title')}</h2>
		{#if loading && !perf}
			<div class="skeleton" style="height:180px"></div>
		{:else if soon}
			<p class="muted">{t('mc.pf.soonTitle')}</p>
		{:else if error}
			<p class="note bad">{error}</p>
		{:else if perf}
			<McTaskLive tasks={active} />
			<p class="sr-only" role="status" aria-live="polite">{reportNote}</p>

			<div class="sum">
				<div>
					<strong class="spark">{t(`mc.pf.spark.${perf.spark}` as MessageKey)}</strong>
					{#if perf.note}<p class="hint">{tPerfNote(perf)}</p>{/if}
				</div>
				<div class="nums mono">
					{#if perf.tps !== null}<span>TPS {perf.tps.toFixed(1)}</span>{/if}
					{#if perf.mspt !== null}<span>MSPT {perf.mspt.toFixed(1)} ms</span>{/if}
				</div>
			</div>

			{#if perf.spark === 'missing' && can.modifyOn(inst, 'power')}
				{#if sparkPreview}
					<div class="note warn" aria-live="polite">
						<strong>{tUpdateTitle(sparkPreview)}</strong>
						<p>{t('mc.pf.installWarn')}</p>
						{#each sparkPreview.notes as n, i (i)}<p>{tUpdateNote(n, sparkPreview.note_codes?.[i])}</p>{/each}
						{#each sparkPreview.risks as risk (risk.id)}
							{@const rk = tUpdateRisk(risk)}
							<div class="note {risk.level === 'blocked' ? 'bad' : risk.level === 'confirm' ? 'warn' : ''}">
								<strong>{rk.title}</strong>
								<p>{rk.detail}</p>
								{#if risk.items.length}<p class="mono small">{risk.items.join(', ')}</p>{/if}
								{#if risk.level === 'confirm'}
									<label class="check rchk"><input type="checkbox" bind:checked={sparkAccepted[risk.id]} /><span>{t('mc.rec.riskAccept')}</span></label>
								{/if}
							</div>
						{/each}
						{#if sparkBlocked}<p class="err">{t('mc.rec.blocked')}</p>{/if}
						<div class="inline">
							<button class="btn sm tall primary" disabled={installing || sparkBlocked || !sparkAllAccepted} onclick={installSpark}>{t('mc.pf.installConfirm')}</button>
							<button class="btn sm tall ghost" onclick={() => (sparkPreview = null)}>{t('common.cancel')}</button>
						</div>
					</div>
				{:else}
					<div><button class="btn sm" disabled={active.length > 0} onclick={previewSpark}>{t('mc.pf.installSpark')}</button></div>
				{/if}
			{/if}

			<form class="meas" onsubmit={runProfile}>
				<h3>{t('mc.pf.measureTitle')}</h3>
				{#if !perf.online}<p class="hint">{t('mc.pf.needOnline')}</p>{/if}
				<div class="field">
					<label for="pf-sec">{t('mc.pf.seconds')}</label>
					<input id="pf-sec" class="input mono" type="number" min="10" max="120" bind:value={seconds} disabled={!perf.online || !can.act(inst, 'console')} />
				</div>
				<label class="check">
					<input type="checkbox" bind:checked={share} onchange={() => { if (!share) acceptUpload = false; }} disabled={!perf.online || !can.act(inst, 'console')} />
					<span>{t('mc.pf.share')}</span>
				</label>
				{#if share}
					<div class="note warn">
						<p>{tPerfUploadNotice(perf.upload_notice)}</p>
						<label class="check rchk"><input type="checkbox" bind:checked={acceptUpload} /><span>{t('mc.pf.acceptUpload')}</span></label>
					</div>
				{/if}
				<div class="rfoot">
					<button class="btn primary sm" type="submit" disabled={!perf.online || !can.act(inst, 'console') || measuring || (share && !acceptUpload)}>
						{t('mc.pf.run')}
					</button>
				</div>
			</form>

			<section class="reps" aria-live="polite">
				<h3>{t('mc.pf.reports')}</h3>
				{#if !perf.reports.length}
					<p class="dim small">{t('mc.pf.noReports')}</p>
				{:else}
					<ul class="rows">
						{#each perf.reports as r (r.id)}
							{@const link = safeSparkLink(r.link)}
							<li class:fresh={r.id === freshReport}>
								<div class="rhead">
									<strong>{tPerfTitle(r) || t(`mc.pf.state.${r.state}` as MessageKey)}</strong>
									<span class="st" data-st={r.state}>{t(`mc.pf.state.${r.state}` as MessageKey)}</span>
								</div>
								<p class="dim small mono">
									{relativeTime(r.at)} · {r.source} · {r.seconds}s
									{#if r.tps} · TPS {r.tps.last_1m.toFixed(1)}{/if}
									{#if r.ticks} · p95 {r.ticks.p95.toFixed(1)} ms{/if}
									{#if r.memory} · {r.memory.used_mb}/{r.memory.max_mb} MB{/if}
								</p>
								{#each r.advice as a, i (i)}<p class="hint">{tPerfAdvice(a, r.advice_codes?.[i])}</p>{/each}
								<div class="rlinks">
									{#if r.file}<span class="mono dim small">{t('mc.pf.file')}: {r.file}</span>{/if}
									{#if link}<a class="btn sm ghost" href={link} target="_blank" rel="noopener noreferrer">{t('mc.pf.openLink')}</a>{/if}
								</div>
							</li>
						{/each}
					</ul>
				{/if}
			</section>
		{/if}
		<div class="foot">
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.close')}</button>
		</div>
	</div>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 16px;
		padding: 22px;
	}
	.sum {
		display: flex;
		justify-content: space-between;
		gap: 12px;
		align-items: flex-start;
		flex-wrap: wrap;
	}
	.spark {
		font-weight: 500;
		font-size: 14px;
	}
	.nums {
		display: flex;
		gap: 12px;
		font-size: 13px;
		color: var(--muted);
	}
	.inline {
		display: flex;
		gap: 8px;
		margin-top: 8px;
	}
	.meas {
		display: grid;
		gap: 10px;
		padding: 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
	}
	h3 {
		font-size: 14px;
		font-weight: 500;
		color: var(--muted);
		margin: 0;
	}
	.rchk {
		margin-top: 8px;
	}
	.rfoot,
	.foot {
		display: flex;
		justify-content: flex-end;
	}
	.reps {
		display: grid;
		gap: 8px;
	}
	.rows {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.rows li {
		display: grid;
		gap: 4px;
		padding: 10px 14px;
		border-bottom: 1px solid var(--rule);
		font-size: 13px;
	}
	.rows li:last-child {
		border-bottom: 0;
	}
	.rows li.fresh {
		background: var(--control);
		box-shadow: inset 2px 0 0 var(--accent);
	}
	.rhead {
		display: flex;
		justify-content: space-between;
		gap: 8px;
		align-items: center;
	}
	.rhead strong {
		font-weight: 500;
	}
	.st[data-st='ok'] {
		color: var(--ok);
	}
	.st[data-st='warn'] {
		color: var(--warn-text);
	}
	.st[data-st='bad'] {
		color: var(--bad-text);
	}
	.rlinks {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
	}
	.small {
		font-size: 12px;
	}
</style>
