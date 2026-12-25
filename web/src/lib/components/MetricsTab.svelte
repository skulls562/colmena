<script lang="ts">
	import { api } from '#lib/api.ts';
	import { formatMb } from '#lib/format.ts';
	import { intlLocale, t } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance, MetricsRange, MetricsSeries } from '#lib/types.ts';
	import EmptyState from './EmptyState.svelte';
	import LineChart from './LineChart.svelte';

	let { instance }: { instance: Instance } = $props();
	let range = $state<MetricsRange>('24h');
	let data = $state<MetricsSeries | null>(null);
	let error = $state<string | null>(null);
	let loading = $state(true);
	let seq = 0;

	async function load(r: MetricsRange) {
		const mine = ++seq;
		loading = true;
		error = null;
		try {
			const d = await api.metrics(instance.id, r);
			if (mine === seq) data = d;
		} catch (e) {
			if (mine === seq) error = errorMessage(e);
		} finally {
			if (mine === seq) loading = false;
		}
	}
	$effect(() => {
		load(range);
	});

	// Siempre con día y hora: en 24 h el principio y el final caerían a la misma hora del reloj.
	const fmtTime = (ts: number) => new Date(ts).toLocaleString(intlLocale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
	const cpu = $derived((data?.points ?? []).map((p) => ({ t: p.ts, v: p.cpu })));
	const ram = $derived((data?.points ?? []).map((p) => ({ t: p.ts, v: p.ram_mb })));
	const players = $derived((data?.points ?? []).filter((p) => p.players !== undefined).map((p) => ({ t: p.ts, v: p.players ?? 0 })));
</script>

<div class="head">
	<h2>{t('metrics.title')}</h2>
	<div class="seg" role="group" aria-label={t('metrics.range')}>
		{#each ['24h', '7d'] as const as r}
			<button class="btn sm" class:on={range === r} aria-pressed={range === r} onclick={() => (range = r)}>{t(`metrics.range.${r}`)}</button>
		{/each}
	</div>
</div>

{#if loading && !data}
	<div class="grid" aria-busy="true">
		{#each [0, 1] as i (i)}<div class="skeleton" style="height:190px"></div>{/each}
	</div>
{:else if error}
	<EmptyState tone="error" title={t('metrics.errorTitle')} body={error}>
		<button class="btn" onclick={() => load(range)}>{t('common.retry')}</button>
	</EmptyState>
{:else if !data || data.points.length < 2}
	<EmptyState title={t('metrics.emptyTitle')} body={t('metrics.emptyBody')} />
{:else}
	<div class="grid" class:busy={loading}>
		<div class="card pad"><LineChart points={cpu} max={100} label={t('field.cpu')} format={(v) => `${Math.round(v)}%`} formatTime={fmtTime} height={140} /></div>
		<div class="card pad"><LineChart points={ram} max={instance.ram_max_mb} label={t('field.ram')} format={formatMb} formatTime={fmtTime} height={140} color="var(--ok)" /></div>
		{#if players.length > 1}
			<div class="card pad wide"><LineChart points={players} max={Math.max(instance.players_max, ...players.map((p) => p.v))} label={t('field.players')} format={(v) => String(Math.round(v))} formatTime={fmtTime} height={100} color="var(--muted)" /></div>
		{/if}
	</div>
{/if}

<style>
	.head {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		margin-bottom: 14px;
	}
	.seg {
		display: flex;
	}
	.seg .btn {
		background: transparent;
		color: var(--muted);
		border-radius: 0;
	}
	.seg .btn:first-child {
		border-radius: var(--r-ctl) 0 0 var(--r-ctl);
	}
	.seg .btn:last-child {
		border-radius: 0 var(--r-ctl) var(--r-ctl) 0;
	}
	.seg .btn.on {
		background: var(--control);
		color: var(--text);
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 12px;
	}
	.grid.busy {
		opacity: 0.6;
		transition: opacity var(--t);
	}
	.wide {
		grid-column: 1 / -1;
	}
	.pad {
		padding: 14px;
	}
	@media (max-width: 760px) {
		.grid {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
