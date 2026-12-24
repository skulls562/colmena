<script lang="ts">
	// Marca «Paja» (assets/brand/). Con `word` sale el logotipo horizontal (símbolo + «colmena»);
	// `size` es el alto. Hasta 32 px se usa el corte simplificado, que aguanta a 16, 24 y 32 px.
	let { size = 22, word = false }: { size?: number; word?: boolean } = $props();
	const RATIO = 498.261 / 112; // ancho / alto del logotipo horizontal
	const src = $derived(word ? '/marca/colmena-horizontal-claro.svg' : size <= 32 ? '/marca/colmena-favicon-claro.svg' : '/marca/colmena-simbolo-claro.svg');
</script>

<img class="logo" {src} width={word ? Math.round(size * RATIO) : size} height={size} alt="" aria-hidden="true" />

<style>
	.logo {
		display: block;
		flex: none;
	}
</style>
