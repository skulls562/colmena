<script lang="ts">
	// Franja de lanzador: qué servidor (a la izquierda), el botón grande Encender/Apagar y, a la derecha, estado y
	// dirección para copiar. La usan Inicio y el detalle de cada servidor.
	import type { Snippet } from 'svelte';
	import Copy from 'phosphor-svelte/lib/Copy';
	import { api } from '#lib/api.ts';
	import StateLabel from '#lib/components/StateLabel.svelte';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { shareAddresses } from '#lib/minecraft/access.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';

	let {
		instance,
		stop,
		disabled,
		ontoggle,
		children
	}: { instance: Instance; stop: boolean; disabled: boolean; ontoggle: () => void; children: Snippet } = $props();

	const id = $derived(instance.id);
	const isMc = $derived(instance.template === MC_TEMPLATE);
	const port = $derived(instance.port);
	// Dirección para copiar: en Minecraft la dice el servidor (la pública si la hay); en otros juegos, el equipo y el puerto.
	let shared = $state<ReturnType<typeof shareAddresses>>([]);
	let address = $state('');
	const main = $derived(shared[0]);
	const local = $derived(shared.length > 1 ? shared[shared.length - 1] : undefined);
	$effect(() => {
		const current = id;
		shared = [];
		address = !isMc && port ? `${location.hostname}:${port}` : '';
		if (!isMc) return;
		api
			.mcOverview(current)
			.then((o) => {
				if (current !== id) return;
				shared = shareAddresses(o.address);
				address = shared[0].v;
			})
			.catch(() => {});
	});
	async function copy() {
		try {
			await navigator.clipboard.writeText(address);
			toast(t('mc.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
</script>

<div class="playbar">
	<div class="left">{@render children()}</div>
	<button type="button" class="btn play" class:primary={!stop} {disabled} onclick={ontoggle}>
		{stop ? t('lib.powerOff') : t('lib.powerOn')}
	</button>
	<div class="now">
		<StateLabel state={instance.state} install={instance.install.status} />
		{#if address}
			{#if main}<span class="where">{t(`mc.ov.addr.${main.k}` as MessageKey)}</span>{/if}
			<span class="addr"><span class="mono">{address}</span><button type="button" class="btn sm ghost icon" onclick={copy} aria-label={t('common.copy')} title={t('common.copy')}><Copy size={18} /></button></span>
			{#if local}<span class="where">{t('mc.ov.addr.local')}: <span class="mono">{local.v}</span></span>{/if}
			{#if main && (instance.state === 'stopped' || instance.state === 'crashed')}<span class="where">{t('mc.ov.addr.off')}</span>{/if}
		{/if}
	</div>
</div>

<style>
	.playbar {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
		align-items: center;
		gap: 16px;
		padding: 12px 20px 14px;
		background: var(--head);
		border-top: 3px solid var(--edge);
		border-bottom: 2px solid var(--line-dark);
	}
	.left {
		display: flex;
		min-width: 0;
	}
	/* El botón monta sobre el paisaje, como el de un lanzador. */
	.play {
		position: relative;
		z-index: 1;
		min-width: 280px;
		min-height: 70px;
		margin-top: -34px;
		font-size: 40px;
		letter-spacing: 0.05em;
		text-transform: uppercase;
		border-width: 3px;
	}
	.now {
		justify-self: end;
		display: grid;
		justify-items: end;
		gap: 2px;
		min-width: 0;
	}
	.addr {
		display: flex;
		align-items: center;
		gap: 4px;
		font-size: 14px;
		overflow-wrap: anywhere;
	}
	.where {
		font-size: 12px;
		color: var(--muted);
		text-align: right;
		overflow-wrap: anywhere;
	}
	@media (max-width: 760px) {
		.where {
			flex-basis: 100%;
		}
		.playbar {
			grid-template-columns: minmax(0, 1fr);
			justify-items: stretch;
			gap: 10px;
			padding: 0 12px 12px;
		}
		.play {
			grid-row: 1;
			width: 100%;
			min-width: 0;
		}
		.left {
			width: 100%;
		}
		.now {
			justify-self: stretch;
			display: flex;
			flex-wrap: wrap;
			justify-content: space-between;
			align-items: center;
		}
	}
</style>
