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

<!-- Refero 5b6fe855-d622-4ed8-a989-5062996487dd (IFTTT «Feature card»: pozo de arte arriba, título pesado y datos debajo). -->
<article class="wrap" class:featured data-state={instance.state}>
	<div class="cover">
		<Cover {instance} />
	</div>
	<div class="body">
		<div class="head">
			<h2><a class="stretch" href="/i/{instance.id}">{instance.name}</a></h2>
			<p class="mono">{instance.template_name}</p>
		</div>
		<div class="quick"><QuickAction {instance} /></div>
		<div class="meta">
			<StateLabel state={instance.state} install={instance.install.status} asleep={instance.asleep} />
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
		height: 100%;
		display: flex;
		flex-direction: column;
		background: var(--card);
		border: 2px solid color-mix(in srgb, var(--text) 10%, transparent);
		border-radius: var(--r-card);
		overflow: hidden;
		box-shadow: var(--shadow-card);
		transition:
			border-color var(--t-card),
			transform var(--t-card);
	}
	.wrap:hover {
		border-color: var(--accent);
		transform: translateY(-3px);
	}
	.wrap:focus-within {
		border-color: var(--accent);
	}
	.cover {
		aspect-ratio: 16 / 8;
	}
	.featured .cover {
		aspect-ratio: auto;
		flex: 1;
		min-height: 150px;
	}
	/* Parado: el escenario pierde color; el estado además se dice con texto. */
	[data-state='stopped'] .cover {
		filter: saturate(0.45);
	}
	.body {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 10px 12px;
		align-items: center;
		padding: 14px 16px 16px;
	}
	h2 {
		font-size: 19px;
		line-height: 1.15;
		overflow-wrap: anywhere;
	}
	.featured h2 {
		font-size: 24px;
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
	.quick {
		position: relative;
		z-index: 2;
	}
	.quick :global(.btn) {
		width: 48px;
		min-height: 48px;
		background: var(--accent-fill);
		color: var(--on-accent);
	}
	.meta {
		grid-column: 1 / -1;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 14px;
		font-size: 13px;
	}
</style>
