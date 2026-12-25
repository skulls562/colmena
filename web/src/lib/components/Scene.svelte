<script lang="ts">
	// Paisaje decorativo que llena su caja. Con las texturas originales, las cabeceras (`header`) usan el panorama del juego.
	import { artVersion, panorama, scene, SCENE_H, SCENE_W } from '#lib/art.svelte.ts';

	let { seed, header = false }: { seed: string; header?: boolean } = $props();
	let canvas: HTMLCanvasElement | undefined = $state();

	$effect(() => {
		const target = canvas?.getContext('2d');
		if (!target) return;
		const current = seed;
		const version = artVersion();
		let live = true;
		// Se dibuja aparte y se copia al final: así no se mezclan dos dibujos.
		const draft = document.createElement('canvas');
		draft.width = SCENE_W;
		draft.height = SCENE_H;
		const d = draft.getContext('2d')!;
		const terrain = () => scene(d, current, version);
		const wide = async () => {
			const img = await panorama(version);
			const h = (img.width * SCENE_H) / SCENE_W;
			d.drawImage(img, 0, (img.height - h) / 2, img.width, h, 0, 0, SCENE_W, SCENE_H);
		};
		(header && version ? wide().catch(terrain) : terrain()).then(() => live && target.drawImage(draft, 0, 0)).catch(() => {});
		return () => (live = false);
	});
</script>

<canvas bind:this={canvas} width={SCENE_W} height={SCENE_H} aria-hidden="true"></canvas>

<style>
	canvas {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
</style>
