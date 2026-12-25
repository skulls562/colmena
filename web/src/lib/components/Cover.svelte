<script lang="ts">
	import { coverSpec } from '#lib/covers.ts';
	import { bloqueDe, bloqueSrc } from '#lib/bloques.ts';

	// El mismo texto de portada da siempre el mismo bloque (arte de Kenney, CC0: static/arte/CREDITOS.md) y el mismo color.
	let { cover, label = '' }: { cover: string; label?: string } = $props();
	const hue = $derived(coverSpec(cover).hue);
	const bloque = $derived(bloqueDe(cover));
</script>

<div class="cv" style="--h:{hue}" role={label ? 'img' : undefined} aria-label={label || undefined} aria-hidden={label ? undefined : 'true'}>
	<img class="big" src={bloqueSrc(bloque)} alt="" width="111" height="128" />
	<img class="small" src={bloqueSrc(bloque)} alt="" width="111" height="128" />
</div>

<style>
	.cv {
		position: relative;
		width: 100%;
		height: 100%;
		overflow: hidden;
		background: hsl(var(--h) 55% 30%);
	}
	img {
		position: absolute;
		height: auto;
	}
	.big {
		right: 8%;
		top: 50%;
		height: 82%;
		width: auto;
		transform: translateY(-50%);
		filter: drop-shadow(0 6px 0 rgb(0 0 0 / 0.25));
	}
	.small {
		right: 40%;
		bottom: -12%;
		height: 42%;
		width: auto;
		opacity: 0.55;
	}
</style>
