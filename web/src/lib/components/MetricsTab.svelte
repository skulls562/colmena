<script lang="ts">
	import { api } from '#lib/api.ts';
	import { formatMb } from '#lib/format.ts';
	import { intlLocale, t } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance, MetricsRange, MetricsSeries } from '#lib/types.ts';
	import EmptyState from './EmptyState.svelte';
	import LineChart from './LineChart.svelte';

	let { instance, titled = true }: { instance: Instance; titled?: boolean } = $props();
	let range = $state<MetricsRange>('24h');
	let data = $state<MetricsSeries | null>(null);
	let error = $state<string | null>(null);
	let loading = $state(true);
	let seq = 0;
	// El eje acaba cuando llegaron los datos, así el tiempo apagado también ocupa su sitio.
	let until = $state(0);
	const spans: Record<MetricsRange, number> = { '1h': 3_600_000, '24h': 86_400_000, '7d': 604_800_000 };

	async function load(r: MetricsRange) {
		const mine = ++seq;
		loading = true;
		error = null;
		try {
			const d = await api.metrics(instance.id, r);
			if (mine === seq) {
				data = d;
				until = Date.now();
			}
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
	const domain = $derived<[number, number]>([until - spans[data?.range ?? range], until]);
	const gap = $derived((data?.step_s ?? 60) * 1500);
	const percent = (v: number) => `${Math.round(v)}%`;
	const count = (v: number) => String(Math.round(v));

	function note(hint: string, points: { v: number }[], format: (v: number) => string) {
		if (!points.length) return hint;
		const avg = points.reduce((sum, p) => sum + p.v, 0) / points.length;
		return `${hint} ${t('metrics.stats', { avg: format(avg), max: format(Math.max(...points.map((p) => p.v))) })}`;
	}
</script>

<div class="head">
	{#if titled}<h2>{t('metrics.title')}</h2>{/if}
	<div class="seg" role="group" aria-label={t('metrics.range')}>
		{#each ['1h', '24h', '7d'] as const as r}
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
{:else if !data || !data.points.length}
	<EmptyState title={t('metrics.emptyTitle')} body={t('metrics.emptyBody')} />
{:else}
	<div class="grid" class:busy={loading}>
		<div class="card pad"><LineChart points={cpu} max={100} label={t('field.cpu')} format={percent} formatTime={fmtTime} height={140} {domain} {gap} note={note(t('metrics.cpu.hint'), cpu, percent)} /></div>
		<div class="card pad"><LineChart points={ram} max={instance.ram_max_mb} label={t('field.ram')} format={formatMb} formatTime={fmtTime} height={140} color="var(--ok)" {domain} {gap} note={note(t('metrics.ram.hint'), ram, formatMb)} /></div>
		{#if players.length}
			<div class="card pad wide"><LineChart points={players} max={Math.max(instance.players_max, ...players.map((p) => p.v))} label={t('field.players')} format={count} formatTime={fmtTime} height={100} color="var(--muted)" {domain} {gap} note={note(t('metrics.players.hint'), players, count)} /></div>
		{/if}
		<p class="wide dim gaps">{t('metrics.gaps')}</p>
	</div>
{/if}

<style>
	.head {
		display: flex;
		justify-content: space-between;
		align-items: center;
		flex-wrap: wrap;
		gap: 12px;
		margin-bottom: 14px;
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
	.gaps {
		margin: 0;
		font-size: 12.5px;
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
