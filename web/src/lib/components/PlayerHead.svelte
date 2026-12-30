<script lang="ts">
	// Cabeza de píxeles de un jugador (ver headPixels: se dibuja aquí, no es su skin). Decorativa: el nombre va al lado.
	import { headPixels } from '#lib/sections.ts';

	let { name }: { name: string } = $props();
	const pixels = $derived(headPixels(name));
</script>

<svg viewBox="0 0 8 8" shape-rendering="crispEdges" aria-hidden="true">
	{#each pixels as fill, i (i)}<rect x={i % 8} y={Math.floor(i / 8)} width="1" height="1" {fill} />{/each}
</svg>

<style>
	svg {
		flex: none;
		width: 32px;
		height: 32px;
		border: 2px solid var(--line-dark);
	}
</style>
