<script lang="ts">
	// El icono que publica la tienda (lo trae Colmena). Vacío, 204 o roto: el dibujo de siempre.
	import PuzzlePiece from 'phosphor-svelte/lib/PuzzlePiece';

	let { src = '', size = 48 }: { src?: string; size?: number } = $props();
	let failed = $state('');
</script>

<span class="mi" style:--size="{size}px" aria-hidden="true">
	{#if src && failed !== src}
		<img {src} alt="" width={size} height={size} loading="lazy" draggable="false" onerror={() => (failed = src)} />
	{:else}
		<PuzzlePiece size={Math.round(size * 0.55)} weight="duotone" />
	{/if}
</span>

<style>
	.mi {
		display: grid;
		place-items: center;
		flex: none;
		width: var(--size);
		height: var(--size);
		overflow: hidden;
		border-radius: var(--r-card);
		background: var(--control);
		color: var(--honey);
	}
	img {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
</style>
