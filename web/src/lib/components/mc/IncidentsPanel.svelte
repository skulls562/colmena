<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, tIncident } from '#lib/i18n/index.ts';
	import { sortIncidents, summarize } from '#lib/minecraft/doctor.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import type { McAutoRestart, McIncident } from '#lib/minecraft/types.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import AutoRestartControl from './AutoRestartControl.svelte';
	import IncidentCard from './IncidentCard.svelte';

	/**
	 * Las alertas del doctor de errores. `card` (Resumen) enseña las más graves y manda a la consola por el resto; `strip` (consola)
	 * es una franja plegable que no aparece si no hay nada que decir.
	 */
	let { inst, variant, limit = 2, emptyText }: { inst: Instance; variant: 'card' | 'strip'; limit?: number; emptyText?: string } = $props();

	let list = $state<McIncident[]>([]);
	let auto = $state<McAutoRestart | null>(null);
	let soon = $state(false);
	let error = $state<string | null>(null);
	let loaded = $state(false);

	async function load() {
		try {
			const r = await api.mcIncidents(inst.id);
			list = sortIncidents(r.incidents);
			auto = r.autorestart;
			error = null;
		} catch (e) {
			list = [];
			if (isSoon(e)) soon = true;
			else error = errorMessage(e);
		} finally {
			loaded = true;
		}
	}
	onMount(() => {
		const timer = setInterval(() => document.visibilityState === 'visible' && load(), 10_000);
		return () => clearInterval(timer);
	});
	// Un cambio de estado (se cayó, se encendió) cambia las alertas: se vuelven a pedir.
	$effect(() => {
		inst.state;
		load();
	});

	const sum = $derived(summarize(list));
	const shown = $derived(variant === 'card' ? list.slice(0, limit) : list);
	const headline = $derived(sum.bad ? t('mc.inc.sumBad', { n: sum.total }) : t('mc.inc.sumWarn', { n: sum.total }));
</script>

{#snippet cards()}
	<div class="cards">
		{#each shown as i, n (i.id)}<IncidentCard {inst} incident={i} onchange={load} open={n === 0} />{/each}
	</div>
{/snippet}

{#if variant === 'card'}
	{#if soon}
		<p class="muted small">{t('mc.ov.alertsSoon')}</p>
	{:else if error && !loaded}
		<p class="err" role="alert">{error}</p>
	{:else if !loaded}
		<div class="skeleton" style="height:60px"></div>
	{:else}
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		{#if list.length === 0}
			<p class="muted small">{emptyText || t('mc.ov.noAlerts')}</p>
		{:else}
			{@render cards()}
			{#if list.length > shown.length}
				<a class="arrow-link more" href="?tab=consola" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.inc.seeAll', { n: list.length })} <span class="arr" aria-hidden="true">→</span></a>
			{/if}
		{/if}
		{#if auto}<AutoRestartControl {inst} status={auto} onchange={(a) => (auto = a)} />{/if}
	{/if}
{:else if loaded && !soon && (list.length > 0 || auto?.enabled)}
	<details class="strip" data-st={sum.bad ? 'bad' : 'warn'}>
		<summary>
			<span class="dot" aria-hidden="true"></span>
			<strong>{list.length ? headline : t('mc.ar.stripOn')}</strong>
			{#if list[0]}<span class="muted top">{tIncident(list[0]).title}</span>{/if}
		</summary>
		<div class="inner">
			{#if list.length}{@render cards()}{/if}
			{#if auto}<AutoRestartControl {inst} status={auto} onchange={(a) => (auto = a)} />{/if}
		</div>
	</details>
{/if}

<style>
	.cards {
		display: grid;
		gap: 12px;
		margin-bottom: 12px;
	}
	.small {
		font-size: 13px;
	}
	.more {
		margin-bottom: 12px;
	}
	.strip {
		border: 1px solid var(--rule);
		border-left: 3px solid var(--warn-text);
		border-radius: var(--r-tile);
		background: var(--well);
	}
	.strip[data-st='bad'] {
		border-left-color: var(--bad);
	}
	summary {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 48px;
		padding: 0 14px;
		cursor: pointer;
		font-size: 14px;
	}
	summary strong {
		font-weight: 500;
		white-space: nowrap;
	}
	.top {
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		font-size: 13px;
	}
	.inner {
		display: grid;
		gap: 12px;
		padding: 0 14px 14px;
	}
	.inner .cards {
		margin: 0;
		grid-template-columns: repeat(auto-fill, minmax(min(100%, 340px), 1fr));
		align-items: start;
	}
</style>
