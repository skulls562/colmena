<script lang="ts">
	/** Cómo va la sincronización, en una línea. Nada si este servidor no se sincroniza. */
	import CloudCheck from 'phosphor-svelte/lib/CloudCheck';
	import CloudSlash from 'phosphor-svelte/lib/CloudSlash';
	import CloudArrowUp from 'phosphor-svelte/lib/CloudArrowUp';
	import DesktopTower from 'phosphor-svelte/lib/DesktopTower';
	import { t } from '#lib/i18n/index.ts';
	import { syncs } from '#lib/stores.svelte.ts';
	import { percent, syncLine } from '#lib/sync.ts';

	let { id }: { id: string } = $props();
	const s = $derived(syncs.map[id]);
	const line = $derived(s && syncLine(s));
	const pct = $derived(s?.phase ? percent(s) : null);
</script>

{#if s && line}
	<span class="sync" data-tone={line.tone}>
		{#if s.where === 'elsewhere' || s.where === 'stale'}<DesktopTower size={16} />{:else if line.tone === 'bad' || s.offline_since}<CloudSlash size={16} />{:else if line.tone === 'ok'}<CloudCheck size={16} />{:else}<CloudArrowUp size={16} />{/if}
		{t(line.key)}{#if pct !== null}&nbsp;<span class="mono">{pct}%</span>{/if}
	</span>
{/if}

<style>
	.sync {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-size: 13px;
		color: var(--muted);
	}
	.sync :global(svg) {
		flex: none;
	}
	[data-tone='ok'] {
		color: var(--ok-text);
	}
	[data-tone='warn'] {
		color: var(--warn-text);
	}
	[data-tone='bad'] {
		color: var(--bad-text);
	}
</style>
