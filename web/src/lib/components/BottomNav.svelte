<script lang="ts">
	import ShieldCheck from 'phosphor-svelte/lib/ShieldCheck';
	import SquaresFour from 'phosphor-svelte/lib/SquaresFour';
	import Sun from 'phosphor-svelte/lib/Sun';
	import UserCircle from 'phosphor-svelte/lib/UserCircle';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.ts';
	import { can } from '#lib/stores.svelte.ts';

	const path = $derived(page.url.pathname);
	const onInstances = $derived(path === '/' || path.startsWith('/i/') || path === '/nuevo');
</script>

<!-- Refero 84326e18-f784-44c1-9dda-24d6ce29851d – Superlist «Today»: barra inferior de cuatro pestañas, icono + etiqueta,
     la activa en blanco con una línea de acento de 2 px; reconstruida de la imagen con los tokens de Colmena. -->
<nav class="tabs" aria-label={t('nav.bottom')}>
	<a href="/" aria-current={onInstances ? 'page' : undefined}><SquaresFour size={22} weight={onInstances ? 'fill' : 'regular'} /><span>{t('nav.library')}</span></a>
	<a href="/hoy" aria-current={path === '/hoy' ? 'page' : undefined}><Sun size={22} weight={path === '/hoy' ? 'fill' : 'regular'} /><span>{t('nav.today')}</span></a>
	{#if can.machine}
		<a href="/admin" aria-current={path === '/admin' ? 'page' : undefined}><ShieldCheck size={22} weight={path === '/admin' ? 'fill' : 'regular'} /><span>{t('nav.admin')}</span></a>
	{/if}
	<a href="/cuenta" aria-current={path === '/cuenta' ? 'page' : undefined}><UserCircle size={22} weight={path === '/cuenta' ? 'fill' : 'regular'} /><span>{t('nav.accountShort')}</span></a>
</nav>

<style>
	.tabs {
		display: none;
	}
	@media (max-width: 720px) {
		.tabs {
			position: fixed;
			z-index: var(--z-nav);
			left: 0;
			right: 0;
			bottom: 0;
			display: flex;
			padding: 0 env(safe-area-inset-right) env(safe-area-inset-bottom) env(safe-area-inset-left);
			background: var(--side);
			border-top: 1px solid var(--rule);
			backdrop-filter: blur(12px);
		}
	}
	a {
		position: relative;
		flex: 1;
		min-height: 56px;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 2px;
		color: var(--muted);
		font-size: 12px;
		font-weight: 700;
		touch-action: manipulation;
		transition: color var(--t);
	}
	a:hover {
		text-decoration: none;
		color: var(--text);
	}
	a[aria-current='page'] {
		color: var(--text);
	}
	a[aria-current='page'] :global(svg) {
		color: var(--accent-text);
	}
	a[aria-current='page']::before {
		content: '';
		position: absolute;
		top: -1px;
		left: 28%;
		right: 28%;
		height: 2px;
		border-radius: 0 0 2px 2px;
		background: var(--accent);
	}
	a:focus-visible {
		outline-offset: -3px;
	}
</style>
