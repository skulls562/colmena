<script lang="ts">
	// Un bloque isométrico decorativo: de textura (bloques.ts) o dibujado (iconos.ts).
	import { artVersion, cube, texture } from '#lib/art.svelte.ts';
	import { BLOQUES, type Bloque } from '#lib/bloques.ts';
	import { caras, esIcono, type Icono } from '#lib/iconos.ts';

	let { name, class: cls = '', width = 111 }: { name: Bloque | Icono; class?: string; width?: number } = $props();
	let canvas: HTMLCanvasElement | undefined = $state();

	$effect(() => {
		const target = canvas?.getContext('2d');
		if (!target) return;
		const version = artVersion();
		const faces = esIcono(name) ? caras(name, version) : Promise.all(BLOQUES[name].map((n) => texture(n, version)));
		let live = true;
		faces
			.then(([top, left, right]) => {
				if (!live) return;
				target.clearRect(0, 0, 128, 128);
				cube(target, 0, 0, 128, top, left, right);
			})
			.catch(() => {});
		return () => (live = false);
	});
</script>

<canvas bind:this={canvas} class={cls} width="128" height="128" style:width="{width}px" aria-hidden="true"></canvas>

<style>
	canvas {
		height: auto;
		aspect-ratio: 1;
		image-rendering: pixelated;
	}
</style>
