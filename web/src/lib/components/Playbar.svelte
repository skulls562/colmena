<script lang="ts">
	// Franja de lanzador: qué servidor (a la izquierda), el botón grande Encender/Apagar con Dormir o Despertar,
	// Reiniciar y «más» debajo, y, a la derecha, estado y dirección para copiar. La usan Inicio y el detalle de cada servidor.
	import type { Snippet } from 'svelte';
	import ArrowClockwise from 'phosphor-svelte/lib/ArrowClockwise';
	import Copy from 'phosphor-svelte/lib/Copy';
	import Moon from 'phosphor-svelte/lib/Moon';
	import Sun from 'phosphor-svelte/lib/Sun';
	import { api } from '#lib/api.ts';
	import Menu from '#lib/components/Menu.svelte';
	import StateLabel from '#lib/components/StateLabel.svelte';
	import { actionsFor } from '#lib/filters.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { shareAddresses } from '#lib/minecraft/access.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance, InstanceAction } from '#lib/types.ts';

	let {
		instance,
		stop,
		disabled,
		ontoggle,
		onaction,
		busy = false,
		restoring = false,
		noAddress = false,
		children
	}: {
		instance: Instance;
		stop: boolean;
		disabled: boolean;
		ontoggle: () => void;
		onaction: (a: InstanceAction) => void;
		busy?: boolean;
		restoring?: boolean;
		noAddress?: boolean;
		children: Snippet;
	} = $props();

	const a = $derived(actionsFor(instance));
	const off = $derived(busy || !can.act(instance, 'power'));

	const id = $derived(instance.id);
	const isMc = $derived(instance.template === MC_TEMPLATE);
	const port = $derived(instance.port);
	// Dirección para copiar: en Minecraft la dice el servidor (la pública si la hay); en otros juegos, el equipo y el puerto.
	let shared = $state<ReturnType<typeof shareAddresses>>([]);
	let address = $state('');
	const main = $derived(shared[0]);
	const local = $derived(shared.length > 1 ? shared[shared.length - 1] : undefined);
	let addressError = $state<string | null>(null);
	/** Sube al pulsar «Reintentar». */
	let retry = $state(0);
	$effect(() => {
		const current = id;
		retry;
		addressError = null;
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
			.catch((e) => {
				if (current === id) addressError = errorMessage(e);
			});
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
	<div class="mid">
		{#if can.sees(instance, 'power')}
		<button type="button" class="btn play" class:primary={!stop} class:halt={stop} {disabled} onclick={ontoggle}>
		{stop ? t('lib.powerOff') : t('lib.powerOn')}
	</button>
		<div class="power" role="group" aria-label={t('detail.actions')}>
			{#if instance.asleep}
				<button type="button" class="btn sm primary" disabled={off || restoring || !a.start} onclick={() => onaction('start')}><Sun size={16} />{t('action.wake')}</button>
			{:else if instance.can_sleep && a.sleep}
				<button type="button" class="btn sm nap" disabled={off} onclick={() => onaction('sleep')}><Moon size={16} />{t('action.sleep')}</button>
			{/if}
			<button type="button" class="btn sm again" disabled={off || restoring || !a.restart} onclick={() => onaction('restart')}><ArrowClockwise size={16} />{t('action.restart')}</button>
			<Menu items={[{ key: 'kill', label: t('action.kill'), disabled: !a.kill || off, danger: true }]} label={t('mc.moreActions')} onpick={() => onaction('kill')} />
		</div>
		{/if}
	</div>
	<div class="now">
		<StateLabel state={instance.state} install={instance.install.status} asleep={instance.asleep} />
		{#if address && !noAddress}
			{#if main}<span class="where">{t(`mc.ov.addr.${main.k}` as MessageKey)}</span>{/if}
			<span class="addr"><span class="mono">{address}</span><button type="button" class="btn sm ghost icon" onclick={copy} aria-label={t('common.copy')} title={t('common.copy')}><Copy size={18} /></button></span>
			{#if local}<span class="where">{t('mc.ov.addr.local')}: <span class="mono">{local.v}</span></span>{/if}
			{#if !instance.asleep && main && (instance.state === 'stopped' || instance.state === 'crashed')}<span class="where">{t('mc.ov.addr.off')}</span>{/if}
		{/if}
		{#if addressError && !noAddress}<span class="where" role="alert">{t('mc.fail.address')} {addressError} <button type="button" class="btn sm" onclick={() => retry++}>{t('common.retry')}</button></span>{/if}
		{#if instance.asleep}<span class="where">{t('sleep.hint')}</span>{/if}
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
	.mid {
		display: grid;
		gap: 8px;
		justify-items: center;
		margin-top: -34px;
	}
	/* Bajo la cabecera compacta de un servidor no hay paisaje sobre el que montar. */
	:global(.banner) + .playbar .mid {
		margin-top: 0;
	}
	.power {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		align-items: center;
		gap: 8px;
	}
	.play {
		position: relative;
		z-index: 1;
		min-width: 280px;
		min-height: 70px;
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
	/* Con la barra lateral, tres columnas dejan sin sitio al selector: el botón arriba y, debajo, selector y dirección. */
	@media (min-width: 761px) and (max-width: 1100px) {
		.playbar {
			grid-template-columns: minmax(min(300px, 100%), 1fr) minmax(0, 1fr);
		}
		.mid {
			grid-column: 1 / -1;
			grid-row: 1;
		}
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
		:global(.banner) + .playbar {
			padding-top: 12px;
		}
		.mid {
			grid-row: 1;
		}
		.play {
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
