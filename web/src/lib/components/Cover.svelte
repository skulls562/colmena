<script lang="ts">
	import { paisajeDe } from '#lib/bloques.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';

	// Portada: el mapa del mundo real (lo dibuja Colmena) y, mientras no lo haya, un paisaje de bloques
	// CC0 elegido por el id (static/arte/CREDITOS.md). Es decorativa: el nombre va siempre al lado.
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
	// Solo vale lo ya cargado si es de este mismo servidor (la portada de Inicio cambia de uno a otro).
	const kept = $derived(shown && shown.split('?')[0] === src.split('?')[0] ? shown : '');
</script>

<div class="cv" aria-hidden="true">
	<img src={paisajeDe(instance.id || instance.art)} alt="" width="640" height="360" loading="lazy" />
	{#if src}
		<img class="map" class:ok={shown === src} {src} alt="" width="512" height="288" onload={() => (shown = src)} />
		<!-- El mapa anterior se queda puesto mientras llega el nuevo. -->
		{#if kept && kept !== src}<img class="map ok" src={kept} alt="" width="512" height="288" />{/if}
	{/if}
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
	.map.ok {
		opacity: 1;
	}
</style>
