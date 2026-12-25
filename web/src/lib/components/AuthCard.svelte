<script lang="ts">
	import Scene from './Scene.svelte';
	import type { Snippet } from 'svelte';
	import LanguageSelect from './LanguageSelect.svelte';
	import Logo from './Logo.svelte';

	let { title, lead, children, aside }: { title: string; lead: string; children: Snippet; aside?: Snippet } = $props();
</script>

<div class="auth">
	<div class="bg"><Scene seed="claro" header /></div>
	<div class="panel">
		<div class="logo"><Logo word size={44} /></div>
		<h1>{title}</h1>
		<p class="muted lead">{lead}</p>
		{@render children()}
		{#if aside}<div class="aside">{@render aside()}</div>{/if}
		<div class="lang"><LanguageSelect id="lang-auth" /></div>
	</div>
</div>

<style>
	/* El paisaje de bloques a toda la pantalla y el formulario en un panel opaco encima. */
	.auth {
		min-height: 100dvh;
		display: grid;
		place-items: center;
		align-content: center;
		padding: 24px 16px;
	}
	.bg {
		position: fixed;
		inset: 0;
	}
	.bg::after {
		content: '';
		position: absolute;
		inset: 0;
		background: linear-gradient(rgb(8 10 9 / 0.35), rgb(8 10 9 / 0.65));
	}
	.panel {
		position: relative;
		width: min(420px, 100%);
		display: grid;
		gap: 14px;
		padding: 28px;
		border: 3px solid var(--line-dark);
		border-radius: var(--r-card);
		background: var(--card);
		box-shadow: var(--shadow-halo);
	}
	.logo {
		justify-self: center;
	}
	h1 {
		text-align: center;
		text-transform: uppercase;
	}
	.lead {
		margin-top: -6px;
		font-size: 14px;
		text-align: center;
	}
	.panel :global(form > .btn.primary) {
		min-height: 56px;
		font-size: 28px;
		text-transform: uppercase;
	}
	.aside {
		padding-top: 10px;
		border-top: 2px solid var(--rule);
		font-size: 13px;
		color: var(--dim);
	}
</style>
