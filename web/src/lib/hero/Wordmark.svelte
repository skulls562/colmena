<script lang="ts">
	// «COLMENA» en letra de bloques propia (rejilla de 5×7), con canto y contorno para leerse sobre cualquier cielo.
	let { frost }: { frost: boolean } = $props();
	const GLYPHS: Record<string, string> = {
		C: '.####|##...|##...|##...|##...|##...|.####',
		O: '.###.|##.##|##.##|##.##|##.##|##.##|.###.',
		L: '##...|##...|##...|##...|##...|##...|#####',
		M: '#...#|##.##|#####|#.#.#|#...#|#...#|#...#',
		E: '#####|##...|##...|####.|##...|##...|#####',
		N: '#...#|##..#|##..#|#.#.#|#..##|#..##|#...#',
		A: '.###.|##.##|##.##|#####|##.##|##.##|##.##'
	};
	const cells = [...'COLMENA'].flatMap((letter, n) =>
		GLYPHS[letter].split('|').flatMap((row, y) => [...row].flatMap((ch, x) => (ch === '#' ? [{ x: n * 6 + x, y, top: y === 0 || GLYPHS[letter].split('|')[y - 1][x] !== '#' }] : [])))
	);
	const face = ['#ffe58a', '#ffd95c', '#ffd04a', '#ffc93c', '#f7b52c', '#eca320', '#dd9016'];
</script>

<svg viewBox="-0.6 -0.6 42.2 9" shape-rendering="crispEdges" aria-hidden="true">
	{#each cells as c (`${c.x}.${c.y}`)}<rect x={c.x - 0.38} y={c.y - 0.38} width="1.76" height="2.55" fill="#140d07" />{/each}
	{#each cells as c (`${c.x}.${c.y}`)}<rect x={c.x} y={c.y + 0.7} width="1.02" height="1.02" fill="#7a4310" />{/each}
	{#each cells as c (`${c.x}.${c.y}`)}
		<rect x={c.x} y={c.y} width="1.02" height="1.02" fill={face[c.y]} />
		{#if c.top}<rect x={c.x} y={c.y} width="1.02" height={frost ? 0.55 : 0.22} fill={frost ? '#f4f9ff' : '#fff7cf'} />{/if}
		{#if frost && c.top && c.x % 3 === 0}<rect x={c.x + 0.25} y={c.y + 0.5} width="0.4" height="0.5" fill="#f4f9ff" />{/if}
	{/each}
</svg>

<style>
	svg {
		display: block;
		width: 100%;
		height: auto;
	}
</style>
