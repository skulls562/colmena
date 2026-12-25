<script lang="ts">
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import type { McPerformanceView, McUpdatePreview } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import Dialog from '../Dialog.svelte';

	let { open = $bindable(false), inst }: { open: boolean; inst: Instance } = $props();

	let perf = $state<McPerformanceView | null>(null);
	let loading = $state(false);
	let soon = $state(false);
	let error = $state<string | null>(null);

	let sparkPreview = $state<McUpdatePreview | null>(null);
	let installing = $state(false);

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

	$effect(() => {
		if (open) {
			sparkPreview = null;
			load();
		}
	});

	async function previewSpark() {
		try {
			sparkPreview = await api.mcPerformanceInstallPreview(inst.id);
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}

	async function installSpark() {
		installing = true;
		try {
			await api.mcPerformanceInstall(inst.id, { auto_revert: true });
			toast(t('mc.pf.installStarted'));
			sparkPreview = null;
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
		<h2>{t('mc.pf.title')}</h2>
		{#if loading && !perf}
			<div class="skeleton" style="height:180px"></div>
		{:else if soon}
			<p class="muted">{t('mc.pf.soonTitle')}</p>
		{:else if error}
			<p class="note bad">{error}</p>
		{:else if perf}
			<div class="sum">
				<div>
					<strong class="spark">{t(`mc.pf.spark.${perf.spark}` as MessageKey)}</strong>
					{#if perf.note}<p class="hint">{perf.note}</p>{/if}
				</div>
				<div class="nums mono">
					{#if perf.tps !== null}<span>TPS {perf.tps.toFixed(1)}</span>{/if}
					{#if perf.mspt !== null}<span>MSPT {perf.mspt.toFixed(1)} ms</span>{/if}
				</div>
			</div>

			{#if perf.spark === 'missing' && can.operate}
				{#if sparkPreview}
					<div class="note warn">
						<strong>{sparkPreview.title}</strong>
						{#each sparkPreview.notes as n, i (i)}<p>{n}</p>{/each}
						<div class="inline">
							<button class="btn sm primary" disabled={installing} onclick={installSpark}>{t('mc.pf.installConfirm')}</button>
							<button class="btn sm ghost" onclick={() => (sparkPreview = null)}>{t('common.cancel')}</button>
						</div>
					</div>
				{:else}
					<div><button class="btn sm" onclick={previewSpark}>{t('mc.pf.installSpark')}</button></div>
				{/if}
			{/if}

			<form class="meas" onsubmit={runProfile}>
				<h3>{t('mc.pf.measureTitle')}</h3>
				{#if !perf.online}<p class="hint">{t('mc.pf.needOnline')}</p>{/if}
				<div class="field">
					<label for="pf-sec">{t('mc.pf.seconds')}</label>
					<input id="pf-sec" class="input mono" type="number" min="10" max="120" bind:value={seconds} disabled={!perf.online || !can.operate} />
				</div>
				<label class="check">
					<input type="checkbox" bind:checked={share} onchange={() => { if (!share) acceptUpload = false; }} disabled={!perf.online || !can.operate} />
					<span>{t('mc.pf.share')}</span>
				</label>
				{#if share}
					<div class="note warn">
						<p>{perf.upload_notice}</p>
						<label class="check rchk"><input type="checkbox" bind:checked={acceptUpload} /><span>{t('mc.pf.acceptUpload')}</span></label>
					</div>
				{/if}
				<div class="rfoot">
					<button class="btn primary sm" type="submit" disabled={!perf.online || !can.operate || measuring || (share && !acceptUpload)}>
						{t('mc.pf.run')}
					</button>
				</div>
			</form>

			<section class="reps">
				<h3>{t('mc.pf.reports')}</h3>
				{#if !perf.reports.length}
					<p class="dim small">{t('mc.pf.noReports')}</p>
				{:else}
					<ul class="rows">
						{#each perf.reports as r (r.id)}
							<li>
								<div class="rhead">
									<strong>{r.title || t(`mc.pf.state.${r.state}` as MessageKey)}</strong>
									<span class="st" data-st={r.state}>{t(`mc.pf.state.${r.state}` as MessageKey)}</span>
								</div>
								<p class="dim small mono">
									{relativeTime(r.at)} · {r.source} · {r.seconds}s
									{#if r.tps} · TPS {r.tps.last_1m.toFixed(1)}{/if}
									{#if r.ticks} · p95 {r.ticks.p95.toFixed(1)} ms{/if}
									{#if r.memory} · {r.memory.used_mb}/{r.memory.max_mb} MB{/if}
								</p>
								{#each r.advice as a, i (i)}<p class="hint">{a}</p>{/each}
								<div class="rlinks">
									{#if r.file}<span class="mono dim small">{t('mc.pf.file')}: {r.file}</span>{/if}
									{#if r.link}<a class="btn sm ghost" href={r.link} target="_blank" rel="noopener noreferrer">{t('mc.pf.openLink')}</a>{/if}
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
