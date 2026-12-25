<script lang="ts">
	// Un bloque isométrico decorativo.
	import { artVersion, cube, texture } from '#lib/art.svelte.ts';
	import { BLOQUES, type Bloque } from '#lib/bloques.ts';

	let { name, class: cls = '', width = 111 }: { name: Bloque; class?: string; width?: number } = $props();
	let canvas: HTMLCanvasElement | undefined = $state();

	$effect(() => {
		const target = canvas?.getContext('2d');
		if (!target) return;
		const [top, side] = BLOQUES[name];
		const version = artVersion();
		let live = true;
		Promise.all([texture(top, version), texture(side, version)])
			.then(([a, b]) => {
				if (!live) return;
				target.clearRect(0, 0, 128, 128);
				cube(target, 0, 0, 128, a, b);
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
