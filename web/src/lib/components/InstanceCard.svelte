<script lang="ts">
	import { formatLimit, formatMb } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { Instance } from '#lib/types.ts';
	import Cover from './Cover.svelte';
	import QuickAction from './QuickAction.svelte';
	import StateLabel from './StateLabel.svelte';

	let { instance, featured = false }: { instance: Instance; featured?: boolean } = $props();
	const live = $derived(instance.state === 'running');
</script>

<!-- Refero 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 (Axiom «Product frame») + 61804dea-d56d-48b8-9e18-e4d14da6bb36 (OpenSea «Image tile»):
     marco doble 16/6/10, portada con disolución inferior y título anclado abajo a la izquierda. -->
<article class="frame wrap" class:featured data-state={instance.state}>
	<div class="tile">
		<span class="edge" aria-hidden="true"></span>
		<div class="cover">
			<Cover cover={instance.art} />
			<div class="tile-fade"></div>
			<div class="quick"><QuickAction {instance} glass /></div>
			<div class="head">
				<h2><a class="stretch" href="/i/{instance.id}">{instance.name}</a></h2>
				<p class="mono">{instance.template_name}</p>
			</div>
		</div>
		<div class="meta">
			<div class="state"><StateLabel state={instance.state} install={instance.install.status} /></div>
			<div>
				<span class="sr-only">{t('field.players')}</span>
				<span class="mono">{instance.players}{#if instance.players_max}<span class="dim">/{instance.players_max}</span>{/if} <span class="dim">{t('unit.players')}</span></span>
			</div>
			{#if live}
				<div>
					<span class="sr-only">{t('field.cpu')}</span>
					<span class="mono">{Math.round(instance.cpu)}% <span class="dim">CPU</span></span>
				</div>
				<div>
					<span class="sr-only">{t('field.ram')}</span>
					<span class="mono">{formatMb(instance.ram_mb)}{#if instance.ram_max_mb > 0}<span class="dim">/{formatMb(instance.ram_max_mb)}</span>{/if}</span>
				</div>
			{:else}
				<span class="dim">{t('field.ramLimit', { size: formatLimit(instance.ram_max_mb, t('common.noLimit')) })}</span>
			{/if}
		</div>
	</div>
</article>

<style>
	.wrap {
		position: relative;
		transition: border-color var(--t-card);
	}
	.wrap:hover {
		border-color: var(--edge-hover);
	}
	.wrap:focus-within {
		border-color: var(--accent);
	}
	.tile {
		position: relative;
		background: var(--well);
		border: 1px solid var(--edge);
		border-radius: var(--r-card);
		overflow: hidden;
	}
	.edge {
		position: absolute;
		z-index: 2;
		inset: 0 auto 0 0;
		width: 3px;
		background: var(--state);
	}
	.cover {
		position: relative;
		aspect-ratio: 16 / 9;
		border-radius: var(--r-tile);
		margin: 6px 6px 0 9px;
		overflow: hidden;
	}
	.featured .cover {
		aspect-ratio: 16 / 8;
	}
	.quick {
		position: absolute;
		z-index: 3;
		top: 8px;
		right: 8px;
	}
	.head {
		position: absolute;
		left: 12px;
		right: 12px;
		bottom: 8px;
	}
	h2 {
		font-size: 16px;
		line-height: 1.25;
	}
	.featured h2 {
		font-size: 19px;
	}
	.stretch {
		color: var(--text);
		text-decoration: none;
	}
	/* El enlace cubre toda la tarjeta; el botón de acción queda por encima. */
	.stretch::after {
		content: '';
		position: absolute;
		inset: 0;
		z-index: 1;
	}
	.stretch:focus-visible {
		outline: none;
	}
	.head p {
		font-size: 12px;
		color: var(--muted);
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 16px;
		margin: 0;
		padding: 8px 14px 12px 15px;
		font-size: 13px;
	}
	.state {
		margin-right: auto;
	}
</style>
