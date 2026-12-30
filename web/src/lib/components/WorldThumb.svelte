<script lang="ts">
	// El mapa del mundo que dibuja Colmena, en pequeño. Mientras no haya (o no sea Minecraft), un bloque.
	import { BLOQUES, type Bloque } from '#lib/bloques.ts';
	import { hashString } from '#lib/covers.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import Block from './Block.svelte';

	let { instance }: { instance: { id: string; template?: string } } = $props();

	const names = Object.keys(BLOQUES) as Bloque[];
	const block = $derived(names[hashString(instance.id) % names.length]!);
	const src = $derived(instance.template === MC_TEMPLATE ? `/api/instances/${encodeURIComponent(instance.id)}/minecraft/map` : '');
	// Sin mapa la petición da 404; la imagen no se enseña y queda el bloque.
	let shown = $state('');
</script>

<span class="thumb" aria-hidden="true">
	{#if !src || shown !== src}<Block name={block} width={40} />{/if}
	{#if src}<img class:ok={shown === src} {src} alt="" width="512" height="288" loading="lazy" onload={() => (shown = src)} />{/if}
</span>

<style>
	.thumb {
		position: relative;
		flex: none;
		display: grid;
		place-items: center;
		width: 80px;
		height: 48px;
		overflow: hidden;
		border: 2px solid var(--line-dark);
		background: var(--well);
	}
	img {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		object-fit: cover;
		opacity: 0;
		image-rendering: pixelated;
	}
	img.ok {
		opacity: 1;
	}
</style>
