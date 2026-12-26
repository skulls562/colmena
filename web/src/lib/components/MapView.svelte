<script lang="ts">
	import { anchor, layoutMap, NODE_H } from '#lib/mapLayout.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { Instance } from '#lib/types.ts';

	let { list }: { list: Instance[] } = $props();

	let width = $state(960);
	const layout = $derived(layoutMap(list.length, width));
	const stateColor: Record<string, string> = {
		running: 'var(--ok)',
		starting: 'var(--accent)',
		stopping: 'var(--accent)',
		stopped: 'var(--edge)',
		crashed: 'var(--bad)'
	};
</script>

<div class="map card" bind:clientWidth={width}>
	<svg viewBox="0 0 {layout.width} {layout.height}" width={layout.width} height={layout.height} role="group" aria-label={t('map.label')}>
		<!-- Líneas finas: las instancias en marcha llevan trazo discontinuo (estático con reduced-motion). -->
		{#each layout.nodes as n, i (list[i].id)}
			{@const a = anchor(layout.hub, n)}
			{@const b = anchor(n, layout.hub)}
			{#if layout.compact}
				<path d="M20 {layout.hub.h} V{n.y + NODE_H / 2} H{n.x}" fill="none" stroke="var(--edge)" stroke-width="1" class:flow={list[i].state === 'running'} />
			{:else}
				<line x1={a.x} y1={a.y} x2={b.x} y2={b.y} stroke="var(--edge)" stroke-width="1" class:flow={list[i].state === 'running'} />
			{/if}
		{/each}
		<g>
			<rect x={layout.hub.x} y={layout.hub.y} width={layout.hub.w} height={layout.hub.h} rx="8" fill="var(--control)" stroke="var(--edge)" />
			<text x={layout.hub.x + layout.hub.w / 2} y={layout.hub.y + layout.hub.h / 2 + 5} text-anchor="middle" class="hub">{t('map.host')}</text>
		</g>
		{#each layout.nodes as n, i (list[i].id)}
			{@const inst = list[i]}
			<a href="/i/{inst.id}" aria-label="{inst.name}, {t(inst.asleep && inst.state === 'stopped' ? 'state.asleep' : `state.${inst.state}`)}">
				<g class="node" data-state={inst.state}>
					<rect x={n.x} y={n.y} width={n.w} height={n.h} rx="8" fill="var(--card)" stroke="var(--rule)" class="box" />
					<rect x={n.x} y={n.y + 8} width="3" height={n.h - 16} rx="1.5" fill={stateColor[inst.state]} />
					<text x={n.x + 16} y={n.y + 24} class="nm">{inst.name.length > 22 ? inst.name.slice(0, 21) + '…' : inst.name}</text>
					<text x={n.x + 16} y={n.y + 43} class="sub">{t(inst.asleep && inst.state === 'stopped' ? 'state.asleep' : `state.${inst.state}`)}  {inst.players}{inst.players_max ? `/${inst.players_max}` : ''}  {inst.port ? `:${inst.port}` : ''}</text>
					<title>{inst.template_name}</title>
				</g>
			</a>
		{/each}
	</svg>
</div>

<style>
	.map {
		overflow-x: auto;
		overscroll-behavior: none;
		padding: 0;
		background: var(--well);
	}
	svg {
		display: block;
		max-width: none;
	}
	.hub {
		fill: var(--muted);
		font-family: var(--font);
		font-size: 13px;
	}
	.nm {
		fill: var(--text);
		font-family: var(--font);
		font-size: 14px;
		font-weight: 500;
	}
	.sub {
		fill: var(--muted);
		font-family: var(--mono);
		font-size: 11.5px;
		white-space: pre;
	}
	a {
		outline: none;
	}
	.box {
		transition: stroke var(--t);
	}
	a:hover .box,
	a:focus-visible .box {
		stroke: var(--accent);
	}
	a:focus-visible .box {
		stroke-width: 2;
	}
	@keyframes dash {
		to {
			stroke-dashoffset: -16;
		}
	}
	.flow {
		stroke: var(--ok);
		stroke-dasharray: 4 4;
	}
	@media (prefers-reduced-motion: no-preference) {
		.flow {
			animation: dash 1.4s linear infinite;
		}
	}
</style>
