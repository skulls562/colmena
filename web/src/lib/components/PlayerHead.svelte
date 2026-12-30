<script lang="ts">
	// Cabeza de un jugador: la de su skin si Colmena la tiene; debajo, y mientras tanto, la dibujada a partir del nombre
	// (ver headPixels). Decorativa: el nombre va al lado.
	import { MOCK } from '#lib/api.ts';
	import { headPixels, headSrc } from '#lib/sections.ts';

	let { name }: { name: string } = $props();
	const pixels = $derived(headPixels(name));
	const src = $derived(headSrc(name, MOCK));
	let shown = $state('');
	let failed = $state('');
</script>

<span aria-hidden="true">
	<svg viewBox="0 0 8 8" shape-rendering="crispEdges">
		{#each pixels as fill, i (i)}<rect x={i % 8} y={Math.floor(i / 8)} width="1" height="1" {fill} />{/each}
	</svg>
	<!-- Sin skin la respuesta viene vacía: la imagen falla sin ruido y queda la dibujada. -->
	{#if src && failed !== src}<img class:ok={shown === src} {src} alt="" width="32" height="32" loading="lazy" onload={() => (shown = src)} onerror={() => (failed = src)} />{/if}
</span>

<style>
	span {
		position: relative;
		flex: none;
		width: 32px;
		height: 32px;
		border: 2px solid var(--line-dark);
	}
	svg,
	img {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}
	img {
		image-rendering: pixelated;
		opacity: 0;
	}
	img.ok {
		opacity: 1;
	}
</style>
