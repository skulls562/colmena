<script lang="ts">
	/**
	 * La «G» de Google en pixel art. Vive sola para poder cambiarla por la marca oficial sin tocar los botones.
	 * Cada letra del dibujo es un píxel: azul, rojo, amarillo y verde.
	 */
	let { size = 18 }: { size?: number } = $props();

	const COLORS: Record<string, string> = { B: '#4285f4', R: '#ea4335', Y: '#fbbc05', G: '#34a853' };
	const ROWS = [
		'...RRRRRR...',
		'..RRRRRRRR..',
		'.RRR....RR..',
		'YYR.........',
		'YY..........',
		'YY....BBBBBB',
		'YY....BBBBBB',
		'YY........BB',
		'YYG......BBB',
		'.GGG....GBB.',
		'..GGGGGGGG..',
		'...GGGGGG...'
	];
	const PIXELS = ROWS.flatMap((row, y) => [...row].flatMap((c, x) => (c === '.' ? [] : [{ x, y, fill: COLORS[c] }])));
</script>

<svg width={size} height={size} viewBox="0 0 12 12" shape-rendering="crispEdges" aria-hidden="true" focusable="false">
	{#each PIXELS as p (`${p.x}-${p.y}`)}<rect x={p.x} y={p.y} width="1.02" height="1.02" fill={p.fill} />{/each}
</svg>
