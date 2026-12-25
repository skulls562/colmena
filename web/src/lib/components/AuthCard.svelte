<script lang="ts">
	import type { Snippet } from 'svelte';
	import LanguageSelect from './LanguageSelect.svelte';
	import Logo from './Logo.svelte';

	let { title, lead, children, aside }: { title: string; lead: string; children: Snippet; aside?: Snippet } = $props();
</script>

<div class="auth">
	<div class="panel">
		<div class="logo"><Logo word size={36} /></div>
		<h1>{title}</h1>
		<p class="muted lead">{lead}</p>
		{@render children()}
	</div>
	{#if aside}<div class="aside">{@render aside()}</div>{/if}
	<div class="lang"><LanguageSelect id="lang-auth" /></div>
</div>

<style>
	.auth {
		min-height: 100dvh;
		display: grid;
		place-items: center;
		padding: 24px 16px;
		background:
			radial-gradient(ellipse 60% 50% at 50% -10%, color-mix(in srgb, var(--accent) 10%, transparent), transparent 70%),
			var(--canvas);
		gap: 16px;
		align-content: center;
	}
	.panel {
		width: min(400px, 100%);
		display: grid;
		gap: 14px;
		padding: 28px;
		border: 1px solid var(--rule);
		border-radius: var(--r-frame);
		background: var(--card);
	}
	.logo {
		margin-bottom: 4px;
	}
	.lead {
		margin-top: -6px;
		font-size: 14px;
	}
	.lang {
		width: min(400px, 100%);
	}
	.aside {
		width: min(400px, 100%);
		font-size: 13px;
		color: var(--dim);
	}
</style>
