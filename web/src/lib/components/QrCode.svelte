<script lang="ts">
	import { qrMatrix, qrPath } from '#lib/totp.ts';

	let { value, label }: { value: string; label: string } = $props();
	// Se dibuja aquí, en el navegador: el secreto no sale a ningún servicio ni se carga nada externo.
	const shape = $derived(qrPath(qrMatrix(value)));
</script>

<svg class="qr" viewBox="0 0 {shape.size} {shape.size}" role="img" aria-label={label} shape-rendering="crispEdges">
	<rect width={shape.size} height={shape.size} fill="#fff" />
	<path d={shape.d} fill="#0b0d12" />
</svg>

<style>
	.qr {
		display: block;
		width: min(220px, 100%);
		aspect-ratio: 1;
		border-radius: var(--r-ctl);
		background: #fff;
	}
</style>
