<script lang="ts">
	// Marca: un bloque isométrico (Kenney, CC0) y, con `word`, el nombre en la tipografía de títulos. `size` es el alto.
	let { size = 22, word = false }: { size?: number; word?: boolean } = $props();
</script>

<span class="logo" style="--s:{size}px" aria-hidden="true">
	<img src="/arte/cesped.png" alt="" height={size} width={Math.round((size * 111) / 128)} />
	{#if word}<span class="w">Colmena</span>{/if}
</span>

<style>
	.logo {
		display: inline-flex;
		align-items: center;
		gap: 9px;
		flex: none;
	}
	img {
		display: block;
		height: var(--s);
		width: auto;
	}
	.w {
		font-family: var(--display);
		font-weight: 400;
		font-size: var(--s);
		letter-spacing: -0.02em;
		color: var(--text);
	}
</style>
