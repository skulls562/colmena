<script lang="ts">
	import type { Snippet } from 'svelte';

	let { title, body, children, tone = 'neutral' }: { title: string; body?: string; children?: Snippet; tone?: 'neutral' | 'error' } = $props();
</script>

<div class="empty" data-tone={tone} role={tone === 'error' ? 'alert' : undefined}>
	<div class="art" aria-hidden="true">
		<svg viewBox="0 0 120 56" width="120" height="56">
			<path d="M4 52 L36 22 L58 40 L84 10 L116 52 Z" fill="none" stroke="currentColor" stroke-width="1" />
			<path d="M0 52 H120" stroke="currentColor" stroke-width="1" />
		</svg>
	</div>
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
		/* Marco sólido de la superficie «well» de Axiom (39f9e47d-d764-4326-b9e6-0dea27b9c2e0) en lugar de la línea discontinua. */
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: radial-gradient(120% 90% at 50% 0%, #10141d 0%, var(--well) 60%);
	}
	.empty p {
		max-width: 46ch;
	}
	.art {
		color: var(--edge);
		margin-bottom: 4px;
	}
	[data-tone='error'] .art {
		color: rgba(226, 71, 86, 0.5);
	}
	.actions {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		justify-content: center;
		margin-top: 6px;
	}
</style>
