<script lang="ts">
	// Una abeja de la hoja de static/bees (ver su LEEME). Decorativa: nunca es el único aviso de nada.
	// `fly`: vuela en el sitio; `walk`: patea; `rest`: posada, casi quieta. La escala es entera para no emborronar el píxel.
	let {
		variant = 'honey',
		mode = 'fly',
		scale = 2,
		flip = false
	}: { variant?: 'honey' | 'striped' | 'bumble' | 'dark'; mode?: 'fly' | 'walk' | 'rest'; scale?: number; flip?: boolean } = $props();

	const ROW = { honey: 1, striped: 4, bumble: 7, dark: 10 };
	const ANIM = { rest: { row: 0, frames: 4, ms: 1600 }, walk: { row: 1, frames: 3, ms: 360 }, fly: { row: 2, frames: 3, ms: 270 } };
	const a = $derived(ANIM[mode]);
</script>

<span class="bee" class:flip aria-hidden="true" style:--s={Math.round(scale)} style:--row={ROW[variant] + a.row} style:--n={a.frames} style:--ms="{a.ms}ms"></span>

<style>
	.bee {
		display: block;
		flex: none;
		width: calc(16px * var(--s));
		height: calc(16px * var(--s));
		background: url('/bees/buzzy-bees.png') no-repeat;
		background-size: calc(96px * var(--s)) calc(224px * var(--s));
		background-position: calc(-16px * var(--s)) calc(-16px * var(--row) * var(--s));
		image-rendering: pixelated;
		animation: frames var(--ms) steps(var(--n)) infinite;
	}
	.flip {
		transform: scaleX(-1);
	}
	@keyframes frames {
		to {
			background-position-x: calc(-16px * (1 + var(--n)) * var(--s));
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.bee {
			animation: none;
		}
	}
</style>
