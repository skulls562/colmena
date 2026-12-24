<script lang="ts">
	import Hourglass from 'phosphor-svelte/lib/Hourglass';
	import type { Snippet } from 'svelte';

	/** Estado honesto de algo que aún no tiene servidor detrás: dice qué es, que llega, y no finge funcionar. */
	let { title, body, children }: { title: string; body: string; children?: Snippet } = $props();
</script>

<div class="soon" role="status">
	<Hourglass size={22} />
	<div>
		<h2>{title}</h2>
		<p class="muted">{body}</p>
		{#if children}<div class="more">{@render children()}</div>{/if}
	</div>
</div>

<style>
	.soon {
		display: flex;
		gap: 14px;
		align-items: flex-start;
		padding: 18px 20px;
		border: 1px dashed var(--edge);
		border-radius: var(--r-card);
		background: var(--well);
		color: var(--muted);
		max-width: 640px;
	}
	h2 {
		color: var(--text);
		margin-bottom: 4px;
	}
	p {
		font-size: 14px;
	}
	.more {
		margin-top: 12px;
	}
</style>
