<script lang="ts">
	import Cube from 'phosphor-svelte/lib/Cube';
	import Flask from 'phosphor-svelte/lib/Flask';
	import HardDrives from 'phosphor-svelte/lib/HardDrives';
	import { hashString } from '#lib/covers.ts';
	import { coverStamp } from '#lib/images.svelte.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';

	// Portada: un color plano (sale del id, para distinguir servidores) con el icono de su tipo y, si la tiene, la imagen
	// propia encima. Es decorativa: el nombre va siempre al lado.
	let { instance }: { instance: { id: string; template?: string; art: string } } = $props();

	const HUES = ['honey', 'leaf', 'sky', 'orchid', 'clay'];
	const hue = $derived(HUES[hashString(instance.id || instance.art) % HUES.length]);
	const Icon = $derived(instance.template === MC_TEMPLATE ? Cube : instance.template === 'testgame' ? Flask : HardDrives);
	// Sin imagen propia la petición da 404 y no se ve nada.
	const own = $derived(instance.id === 'preview' ? '' : `/api/instances/${encodeURIComponent(instance.id)}/cover?v=${coverStamp.n}`);
	let ownShown = $state('');
</script>

<div class="cv" data-hue={hue} aria-hidden="true">
	<Icon weight="duotone" />
	{#if own}<img class:ok={ownShown === own} src={own} alt="" width="640" height="360" onload={() => (ownShown = own)} />{/if}
</div>

<style>
	.cv {
		position: relative;
		display: grid;
		place-items: center;
		width: 100%;
		height: 100%;
		overflow: hidden;
		container-type: size;
		background: color-mix(in srgb, var(--hue) 20%, var(--card));
		color: var(--hue);
	}
	.cv :global(svg) {
		width: min(52cqmin, 72px);
		height: auto;
	}
	img {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		object-fit: cover;
		opacity: 0;
	}
	img.ok {
		opacity: 1;
	}
</style>
