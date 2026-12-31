<script lang="ts">
	import type { Snippet } from 'svelte';
	import { api } from '#lib/api.ts';
	import { formatBytes, formatMb } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, instances } from '#lib/stores.svelte.ts';
	import type { HostUsage, Instance } from '#lib/types.ts';
	import Meter from './Meter.svelte';

	/** Con `instance`, los de ese servidor; sin ella, los del equipo entero. `compact` los achica (dentro de una instancia). */
	let { instance, compact = false, noPlayers = false, children }: { instance?: Instance; compact?: boolean; noPlayers?: boolean; children?: Snippet } = $props();

	let host = $state<HostUsage | null>(null);
	const id = $derived(instance?.id);
	let failed = $state<string | null>(null);
	/** Sube al pulsar «Reintentar». */
	let retry = $state(0);
	$effect(() => {
		const current = id;
		retry;
		host = null;
		failed = null;
		let alive = true;
		const load = () =>
			api
				.hostUsage(current)
				.then((h) => {
					if (!alive) return;
					host = h;
					failed = null;
				})
				.catch((e) => alive && (failed = errorMessage(e)));
		load();
		const timer = setInterval(() => document.visibilityState === 'visible' && load(), 5_000);
		return () => {
			alive = false;
			clearInterval(timer);
		};
	});

	const cpu = $derived(instance ? instance.cpu : (host?.cpu ?? -1));
	const ramUsed = $derived(instance ? instance.ram_mb : (host?.ram_used_mb ?? 0));
	const ramMax = $derived(instance ? instance.ram_max_mb || instance.limits.ram_mb || (host?.ram_total_mb ?? 0) : (host?.ram_total_mb ?? 0));
	const players = $derived(instance ? instance.players : instances.list.reduce((n, i) => n + i.players, 0));
	const playersMax = $derived(instance ? instance.players_max : instances.list.filter((i) => i.state === 'running').reduce((n, i) => n + i.players_max, 0));
</script>

<section class="card meters" class:compact aria-label={t(instance ? 'meter.instance' : 'meter.host')}>
	<h3>{t(instance ? 'meter.instance' : 'meter.host')}</h3>
	<div class="row" class:three={noPlayers}>
		<Meter label={t('field.cpu')} value={cpu} max={cpu < 0 ? 0 : 100} text={cpu < 0 ? '—' : `${Math.round(cpu)}%`} />
		<Meter label={t('field.ram')} value={ramUsed} max={ramMax} text={ramMax ? `${Math.round((ramUsed / ramMax) * 100)}%` : formatMb(ramUsed)} detail={ramMax ? `${formatMb(ramUsed)} / ${formatMb(ramMax)}` : ''} />
		<Meter label={t('meter.disk')} value={host?.disk_used ?? 0} max={host?.disk_total ?? 0} text={host?.disk_total ? `${Math.round((host.disk_used / host.disk_total) * 100)}%` : '—'} detail={host?.disk_total ? `${formatBytes(host.disk_used)} / ${formatBytes(host.disk_total)}` : ''} tight={80} full={92} />
		{#if !noPlayers}<Meter label={t('field.players')} value={players} max={playersMax} text={playersMax ? `${players}/${playersMax}` : String(players)} tight={90} full={100} />{/if}
	</div>
	{#if failed}<p class="fail" role="alert">{t('mc.fail.usage')} {failed} <button class="btn sm" onclick={() => retry++}>{t('common.retry')}</button></p>{/if}
	{@render children?.()}
</section>

<style>
	.fail {
		font-size: 13px;
		color: var(--bad-text);
	}
	.meters {
		padding: 14px 16px;
		display: grid;
		gap: 10px;
	}
	.row {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 12px;
	}
	.row.three {
		grid-template-columns: repeat(3, minmax(0, 1fr));
	}
	.compact :global(.dial) {
		width: min(64px, 100%);
	}
	.compact :global(.val) {
		font-size: 13px;
	}
	.compact :global(.name) {
		font-size: 13px;
	}
	.compact :global(.detail) {
		font-size: 11px;
	}
	@media (max-width: 520px) {
		.row:not(.three) {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
</style>
