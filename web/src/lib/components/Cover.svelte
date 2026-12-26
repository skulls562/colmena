<script lang="ts">
	import Scene from './Scene.svelte';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { coverStamp } from '#lib/images.svelte.ts';

	// Portada: el mapa del mundo real (lo dibuja Colmena) y, mientras no lo haya, un paisaje de bloques
	// dibujado a partir del id (art.svelte.ts). Es decorativa: el nombre va siempre al lado.
	let { instance }: { instance: { id: string; template?: string; art: string; state?: string } } = $props();

	const isMc = $derived(instance.template === MC_TEMPLATE && instance.id !== 'preview');
	// El mapa se dibuja en segundo plano: se vuelve a pedir un rato después de cada cambio de estado.
	let tries = $state(0);
	$effect(() => {
		void instance.state;
		if (!isMc) return;
		const timers = [4000, 20000].map((ms) => setTimeout(() => tries++, ms));
		return () => timers.forEach(clearTimeout);
	});
	const src = $derived(isMc ? `/api/instances/${encodeURIComponent(instance.id)}/minecraft/map?v=${instance.state}-${tries}` : '');
	let shown = $state('');
	// La imagen propia, si la hay, tapa el mapa; sin ella la petición da 404 y no se ve nada.
	const own = $derived(instance.id === 'preview' ? '' : `/api/instances/${encodeURIComponent(instance.id)}/cover?v=${coverStamp.n}`);
	let ownShown = $state('');
	// Solo vale lo ya cargado si es de este mismo servidor (la portada de Inicio cambia de uno a otro).
	const kept = $derived(shown && shown.split('?')[0] === src.split('?')[0] ? shown : '');
</script>

<div class="cv" aria-hidden="true">
	<Scene seed={instance.id || instance.art} />
	{#if src}
		<img class="map" class:ok={shown === src} {src} alt="" width="512" height="288" onload={() => (shown = src)} />
		<!-- El mapa anterior se queda puesto mientras llega el nuevo. -->
		{#if kept && kept !== src}<img class="map ok" src={kept} alt="" width="512" height="288" />{/if}
	{/if}
	{#if own}<img class:ok={ownShown === own} class="own" src={own} alt="" width="640" height="360" onload={() => (ownShown = own)} />{/if}
</div>

<style>
	.cv {
		position: relative;
		width: 100%;
		height: 100%;
		overflow: hidden;
	}
	img {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	.map {
		image-rendering: pixelated;
		opacity: 0;
	}
	.own {
		opacity: 0;
	}
	.own.ok,
	.map.ok {
		opacity: 1;
	}
</style>
