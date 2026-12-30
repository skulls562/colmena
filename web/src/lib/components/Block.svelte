<script lang="ts">
	// Un bloque decorativo, con las proporciones de los del inventario: de textura (bloques.ts) o de icono (iconos.ts).
	import { artVersion, cube, texture } from '#lib/art.svelte.ts';
	import { BLOQUES, type Bloque } from '#lib/bloques.ts';
	import { caras, esIcono, type Icono } from '#lib/iconos.ts';

	let { name, class: cls = '', width = 111 }: { name: Bloque | Icono; class?: string; width?: number } = $props();
	let canvas: HTMLCanvasElement | undefined = $state();
	// Lo que mide en la página (la hoja de estilos de quien lo usa puede cambiarlo).
	let shown = $state(0);

	$effect(() => {
		const element = canvas;
		const target = element?.getContext('2d');
		if (!element || !target) return;
		// Se pinta al tamaño de los píxeles de la pantalla, para que el navegador no lo reescale.
		const size = Math.round((shown || width) * window.devicePixelRatio);
		const version = artVersion();
		const faces = esIcono(name) ? caras(name, version) : Promise.all(BLOQUES[name].map((n) => texture(n, version)));
		let live = true;
		faces
			.then(([top, left, right]) => {
				if (!live) return;
				element.width = element.height = size;
				cube(target, size, top!, left!, right);
			})
			.catch(() => {});
		return () => (live = false);
	});
</script>

<canvas bind:this={canvas} bind:clientWidth={shown} class={cls} style:--w="{width}px" aria-hidden="true"></canvas>

<style>
	canvas {
		flex: none;
		width: var(--w);
		height: auto;
		aspect-ratio: 1;
		image-rendering: pixelated;
	}
</style>
