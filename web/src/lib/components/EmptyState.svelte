<script lang="ts">
	import Tray from 'phosphor-svelte/lib/Tray';
	import Warning from 'phosphor-svelte/lib/Warning';
	import type { Component, Snippet } from 'svelte';

	let { title, body, children, tone = 'neutral', icon }: { title: string; body?: string; children?: Snippet; tone?: 'neutral' | 'error'; icon?: Component<any> } = $props();
	const Icon = $derived(icon ?? (tone === 'error' ? Warning : Tray));
</script>

<div class="empty" data-tone={tone} role={tone === 'error' ? 'alert' : undefined}>
	<span class="art" aria-hidden="true"><Icon size={28} weight="duotone" /></span>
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
		padding: 40px 20px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.empty p {
		max-width: 46ch;
	}
	.art {
		display: grid;
		place-items: center;
		width: 56px;
		height: 56px;
		border-radius: var(--r-card);
		background: color-mix(in srgb, var(--honey) 16%, var(--card));
		color: var(--honey);
	}
	[data-tone='error'] .art {
		background: color-mix(in srgb, var(--clay) 16%, var(--card));
		color: var(--clay);
	}
	.actions {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		justify-content: center;
		margin-top: 6px;
	}
</style>
