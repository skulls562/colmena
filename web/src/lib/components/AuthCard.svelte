<script lang="ts">
	import Scene from './Scene.svelte';
	import type { Snippet } from 'svelte';
	import LanguageSelect from './LanguageSelect.svelte';
	import Logo from './Logo.svelte';
	import { t } from '#lib/i18n/index.ts';

	/** Con `tab` salen las dos opciones, «Ya tengo cuenta» y «Crear cuenta». */
	let { title, lead, children, aside, tab }: { title: string; lead: string; children: Snippet; aside?: Snippet; tab?: 'login' | 'register' } = $props();
</script>

<div class="auth">
	<div class="bg"><Scene seed="claro" header /></div>
	<div class="panel">
		<div class="logo"><Logo word size={44} /></div>
		{#if tab}
			<nav class="choice" aria-label={t('signin.choice')}>
				<a href="/login" aria-current={tab === 'login' ? 'page' : undefined}>{t('auth.register.back')}</a>
				<a href="/registro" aria-current={tab === 'register' ? 'page' : undefined}>{t('auth.register.title')}</a>
			</nav>
		{/if}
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
	.choice {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 6px;
		padding: 4px;
		border: 2px solid var(--line-dark);
		border-radius: var(--r-card);
		background: var(--well);
	}
	.choice a {
		display: grid;
		place-items: center;
		min-height: 44px;
		padding: 4px 6px;
		border-radius: var(--r-ctl);
		color: var(--muted);
		font-weight: 800;
		text-align: center;
		text-decoration: none;
	}
	.choice a[aria-current='page'] {
		background: var(--card);
		color: var(--text);
		box-shadow: inset 0 -4px 0 var(--accent);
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
