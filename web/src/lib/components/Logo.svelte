<script lang="ts">
	import Block from './Block.svelte';
	// Marca: un bloque de césped y, con `word`, el nombre en la tipografía de títulos. `size` es el alto.
	let { size = 22, word = false }: { size?: number; word?: boolean } = $props();
</script>

<span class="logo" style="--s:{size}px" aria-hidden="true">
	<Block name="cesped" width={size} />
	{#if word}<span class="w">Colmena</span>{/if}
</span>

<style>
	.logo {
		display: inline-flex;
		align-items: center;
		gap: 9px;
		flex: none;
	}
	.logo :global(canvas) {
		display: block;
	}
	.w {
		font-family: var(--display);
		font-weight: 400;
		font-size: var(--s);
		letter-spacing: -0.02em;
		color: var(--text);
	}
</style>
