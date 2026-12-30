<script lang="ts">
	import Copy from 'phosphor-svelte/lib/Copy';
	import { api } from '#lib/api.ts';
	import { softwareLabel } from '#lib/filters.ts';
	import { t } from '#lib/i18n/index.ts';
	import { shareAddresses } from '#lib/minecraft/access.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { toast } from '#lib/stores.svelte.ts';
	import type { Instance, InstanceAction } from '#lib/types.ts';
	import Cover from './Cover.svelte';
	import InstanceActions from './InstanceActions.svelte';
	import StateLabel from './StateLabel.svelte';
	import SyncLine from './SyncLine.svelte';

	let { instance, onaction }: { instance: Instance; onaction: (i: Instance, a: InstanceAction) => void } = $props();

	// La dirección que se comparte se pregunta solo al copiar: una lista larga no hace una petición por fila.
	async function copy() {
		let address = `${location.hostname}:${instance.port}`;
		try {
			if (instance.template === MC_TEMPLATE) address = await api.mcOverview(instance.id).then((o) => shareAddresses(o.address)[0]?.v ?? address, () => address);
			await navigator.clipboard.writeText(address);
			toast(t('mc.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
</script>

<div class="row" data-state={instance.state}>
	<span class="thumb" aria-hidden="true"><Cover {instance} /></span>
	<div class="id">
		<a href="/i/{instance.id}" class="name">{instance.name}</a>
		<span class="soft">{softwareLabel(instance)}</span>
		<div class="meta">
			<StateLabel state={instance.state} install={instance.install.status} asleep={instance.asleep} />
			<span class="mono"><span class="sr-only">{t('field.players')}</span>{instance.players}{#if instance.players_max}<span class="dim">/{instance.players_max}</span>{/if} <span class="dim">{t('unit.players')}</span></span>
			{#if instance.port}
				<button type="button" class="copy mono" onclick={copy} aria-label="{t('lib.copyAddress')}: {instance.name}" title={t('lib.copyAddress')}>:{instance.port}<Copy size={14} /></button>
			{/if}
			<SyncLine id={instance.id} />
		</div>
	</div>
	<div class="act"><InstanceActions {instance} {onaction} /></div>
</div>

<style>
	.row {
		display: grid;
		grid-template-columns: 72px minmax(0, 1fr) auto;
		grid-template-areas: 'thumb id act';
		align-items: center;
		gap: 10px 14px;
		padding: 12px 14px;
		border-left: 6px solid var(--state);
	}
	.thumb {
		grid-area: thumb;
		height: 54px;
		overflow: hidden;
		border: 2px solid var(--line-dark);
		border-radius: 2px;
	}
	.id {
		grid-area: id;
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.name {
		color: var(--text);
		font-size: 16px;
		font-weight: 700;
		line-height: 1.25;
		overflow-wrap: anywhere;
	}
	.soft {
		font-size: 12px;
		color: var(--muted);
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 14px;
		font-size: 13px;
	}
	.copy {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		min-height: 28px;
		padding: 0 8px;
		border: 1px solid var(--rule);
		border-radius: 2px;
		background: transparent;
		color: var(--text);
		font-size: 13px;
		cursor: pointer;
	}
	.copy:hover {
		border-color: var(--accent);
	}
	@media (pointer: coarse) {
		.copy {
			min-height: 44px;
		}
	}
	.act {
		grid-area: act;
	}
	/* Cuando la fila es estrecha, los botones bajan a su propia línea. */
	@container library (max-width: 760px) {
		.row {
			grid-template-columns: 56px minmax(0, 1fr);
			grid-template-areas: 'thumb id' 'act act';
		}
		.thumb {
			height: 42px;
			align-self: start;
		}
		.act:empty {
			display: none;
		}
	}
</style>
