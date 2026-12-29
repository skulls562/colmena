<script lang="ts">
	import { nearest, segments } from '#lib/chart.ts';
	import { t } from '#lib/i18n/index.ts';

	let {
		points,
		max,
		label,
		format,
		formatTime,
		height = 120,
		color = 'var(--accent)',
		domain,
		gap,
		note
	}: {
		points: { t: number; v: number }[];
		max: number;
		label: string;
		format: (v: number) => string;
		formatTime: (t: number) => string;
		height?: number;
		color?: string;
		/** Principio y fin del eje; sin él, las muestras se reparten por igual. */
		domain?: [number, number];
		/** Con `domain`: más de estos ms sin muestras es un hueco. */
		gap?: number;
		note?: string;
	} = $props();

	let width = $state(480);
	let hover = $state<number | null>(null);
	const pad = { l: 0, r: 0, t: 8, b: 4 };
	const n = $derived(points.length);
	const frac = (i: number) => {
		if (domain) return Math.min(Math.max((points[i].t - domain[0]) / (domain[1] - domain[0] || 1), 0), 1);
		return n <= 1 ? 0 : i / (n - 1);
	};
	const xs = (i: number) => pad.l + frac(i) * (width - pad.l - pad.r);
	const ys = (v: number) => pad.t + (1 - Math.min(Math.max(v / (max || 1), 0), 1)) * (height - pad.t - pad.b);
	const runs = $derived.by(() => {
		let i = 0;
		return segments(points, domain ? gap : undefined).map((run) => {
			const from = i;
			i += run.length;
			const line = run.map((p, k) => `${k ? 'L' : 'M'}${xs(from + k).toFixed(1)} ${ys(p.v).toFixed(1)}`).join(' ');
			const area = `${line} L${xs(i - 1).toFixed(1)} ${height} L${xs(from).toFixed(1)} ${height} Z`;
			return { from, single: run.length === 1, line, area };
		});
	});
	const uid = $props.id();
	const last = $derived(points[n - 1]);
	const lo = $derived(n ? Math.min(...points.map((p) => p.v)) : 0);
	const hi = $derived(n ? Math.max(...points.map((p) => p.v)) : 0);
	const shown = $derived(hover !== null ? points[hover] : last);
	const summary = $derived(n ? t('chart.summary', { label, last: format(last.v), min: format(lo), max: format(hi) }) : label);

	function move(e: PointerEvent) {
		const r = (e.currentTarget as SVGElement).getBoundingClientRect();
		const x = (e.clientX - r.left) / r.width;
		if (!n) return;
		hover = domain ? nearest(points, domain[0] + x * (domain[1] - domain[0])) : Math.max(0, Math.min(n - 1, Math.round(x * (n - 1))));
	}
	function key(e: KeyboardEvent) {
		if (!n) return;
		if (e.key === 'ArrowLeft') hover = Math.max(0, (hover ?? n - 1) - 1);
		else if (e.key === 'ArrowRight') hover = Math.min(n - 1, (hover ?? n - 1) + 1);
		else if (e.key === 'Escape') hover = null;
		else return;
		e.preventDefault();
	}
</script>

<figure class="chart">
	<figcaption>
		<span class="muted">{label}</span>
		{#if shown}<span class="mono val">{format(shown.v)}{#if hover !== null}<span class="dim"> {formatTime(shown.t)}</span>{/if}</span>{/if}
	</figcaption>
	<div class="plot" bind:clientWidth={width}>
		<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
		<svg
			{width}
			{height}
			viewBox="0 0 {width} {height}"
			role="img"
			aria-label={summary}
			tabindex="0"
			onpointermove={move}
			onpointerdown={move}
			onpointerleave={() => (hover = null)}
			onkeydown={key}
			onblur={() => (hover = null)}
		>
			<defs>
				<linearGradient id="a-{uid}" x1="0" y1="0" x2="0" y2="1">
					<stop offset="0" stop-color={color} stop-opacity="0.28" />
					<stop offset="1" stop-color={color} stop-opacity="0" />
				</linearGradient>
			</defs>
			{#each [0.25, 0.5, 0.75] as g}
				<line x1="0" x2={width} y1={pad.t + g * (height - pad.t - pad.b)} y2={pad.t + g * (height - pad.t - pad.b)} stroke="var(--rule)" stroke-width="1" />
			{/each}
			{#each runs as run (run.from)}
				{#if run.single}
					<circle cx={xs(run.from)} cy={ys(points[run.from].v)} r="2" fill={color} />
				{:else}
					<path d={run.area} fill="url(#a-{uid})" />
					<path d={run.line} fill="none" stroke={color} stroke-width="1.5" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
				{/if}
			{/each}
			{#if hover !== null && points[hover]}
				<line x1={xs(hover)} x2={xs(hover)} y1="0" y2={height} stroke="var(--edge)" />
				<circle cx={xs(hover)} cy={ys(points[hover].v)} r="3.5" fill={color} stroke="var(--card)" stroke-width="2" />
			{/if}
		</svg>
	</div>
	{#if n > 1 || (domain && n)}
		<div class="axis mono dim"><span>{formatTime(domain?.[0] ?? points[0].t)}</span><span>{formatTime(domain?.[1] ?? points[n - 1].t)}</span></div>
	{/if}
	{#if note}<p class="note-line dim">{note}</p>{/if}
</figure>

<style>
	.chart {
		margin: 0;
		display: grid;
		gap: 6px;
	}
	figcaption {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		font-size: 13px;
	}
	.val {
		font-size: 14px;
	}
	.plot {
		min-width: 0;
	}
	svg {
		display: block;
		cursor: crosshair;
		border-radius: var(--r-ctl);
		touch-action: pan-y;
	}
	.note-line {
		margin: 0;
		font-size: 12.5px;
	}
	.axis {
		display: flex;
		justify-content: space-between;
		font-size: 11.5px;
	}
</style>
