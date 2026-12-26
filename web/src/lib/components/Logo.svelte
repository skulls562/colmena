<script lang="ts">
	import { asset } from '$app/paths';
	// Marca: la colmena del icono y, con `word`, el nombre en la tipografía de títulos. `size` es el alto.
	let { size = 22, word = false }: { size?: number; word?: boolean } = $props();
</script>

<span class="logo" style="--s:{size}px" aria-hidden="true">
	<img src={asset('icon.svg')} width={size} height={size} alt="" />
	{#if word}<span class="w">Colmena</span>{/if}
</span>

<style>
	.logo {
		display: inline-flex;
		align-items: center;
		gap: 9px;
		flex: none;
	}
	.logo img {
		display: block;
		image-rendering: pixelated;
	}
	.w {
		font-family: var(--display);
		font-weight: 400;
		font-size: var(--s);
		letter-spacing: -0.02em;
		color: var(--text);
	}
</style>
