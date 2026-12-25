<script lang="ts">
	import Block from './Block.svelte';
	import type { Snippet } from 'svelte';

	let { title, body, children, tone = 'neutral' }: { title: string; body?: string; children?: Snippet; tone?: 'neutral' | 'error' } = $props();
</script>

<div class="empty" data-tone={tone} role={tone === 'error' ? 'alert' : undefined}>
	<Block class="art" name={tone === 'error' ? 'rubi' : 'piedra'} width={72} />
	<h2>{title}</h2>
	{#if body}<p class="muted">{body}</p>{/if}
	{#if children}<div class="actions">{@render children()}</div>{/if}
</div>

<style>
	.empty {
		display: grid;
		justify-items: center;
		gap: 10px;
		text-align: center;
		padding: 48px 20px;
		border: 2px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.empty p {
		max-width: 46ch;
	}
	.empty :global(.art) {
		height: auto;
		margin-bottom: 4px;
	}
	.actions {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		justify-content: center;
		margin-top: 6px;
	}
</style>
