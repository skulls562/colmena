<script lang="ts">
	// Cabecera de un servidor: su mapa (o paisaje) a todo el ancho, el nombre encima y la franja de lanzador.
	import type { Snippet } from 'svelte';
	import ArrowLeft from 'phosphor-svelte/lib/ArrowLeft';
	import Cover from './Cover.svelte';
	import Playbar from './Playbar.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { can } from '#lib/stores.svelte.ts';
	import type { Instance, InstanceAction } from '#lib/types.ts';

	let {
		inst,
		a,
		busy,
		act,
		ask,
		restoringNow,
		noAddress = false,
		meta
	}: {
		inst: Instance;
		a: { start: boolean; stop: boolean } | null;
		busy: InstanceAction | null;
		act: (a: InstanceAction) => void | Promise<void>;
		ask: (a: InstanceAction) => void;
		restoringNow: boolean;
		noAddress?: boolean;
		meta: Snippet;
	} = $props();

	const disabled = $derived(busy !== null || !can.act(inst, 'power') || (a?.stop ? false : !a?.start || restoringNow));
</script>

<header class="banner">
	<div class="scene"><Cover instance={inst} /></div>
	<a class="btn sm glass back" href="/"><ArrowLeft size={16} />{t('nav.library')}</a>
	<h1>{inst.name}</h1>
</header>

<Playbar instance={inst} stop={!!a?.stop} {disabled} ontoggle={() => (a?.stop ? ask('stop') : act('start'))} onaction={(x) => (x === 'start' ? act(x) : ask(x))} busy={busy !== null}	restoring={restoringNow} {noAddress}>
	<div class="info">
		<p class="meta">{@render meta()}</p>
	</div>
</Playbar>

<style>
	.scene {
		position: absolute;
		inset: 0;
	}
	.back {
		position: absolute;
		z-index: 1;
		top: 12px;
		left: 12px;
	}
	h1 {
		position: absolute;
		z-index: 1;
		inset: auto 16px 48px;
		text-align: center;
		overflow-wrap: anywhere;
	}
	.info {
		display: grid;
		gap: 8px;
		min-width: 0;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px 12px;
		font-size: 13px;
	}
</style>
