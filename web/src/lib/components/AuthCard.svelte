<script lang="ts">
	import type { Snippet } from 'svelte';
	import { asset } from '$app/paths';
	import LanguageSelect from './LanguageSelect.svelte';
	import Logo from './Logo.svelte';
	import { getLocale, t } from '#lib/i18n/index.ts';

	/** Con `tab`, bajo el formulario sale el paso a la otra pantalla («Crear cuenta», si desde aquí se puede, o «Entrar»). */
	let { title, lead, children, aside, tab, signup = false }: { title: string; lead?: string; children: Snippet; aside?: Snippet; tab?: 'login' | 'register'; signup?: boolean } = $props();
</script>

<!-- Disposición de Refero, pantalla 9d91ab67-f630-4959-9d2b-8cc0c53108d3 (alta de Marathon): columna estrecha con la marca
     arriba y el formulario alineado a la izquierda; al lado, un bloque de color con el producto, que se sale por dos bordes. -->
<div class="auth">
	<div class="side">
		<Logo word size={30} />
		<main class="main">
			<header>
				<h1>{title}</h1>
				{#if lead}<p class="lead">{lead}</p>{/if}
			</header>
			{@render children()}
			{#if tab === 'register' || (tab && signup)}
				<p class="switch">
					{t(tab === 'login' ? 'signin.noAccount' : 'signin.hasAccount')}
					<a href={tab === 'login' ? '/registro' : '/login'}>{t(tab === 'login' ? 'auth.register.title' : 'auth.enter')}</a>
				</p>
			{/if}
			{#if aside}<p class="aside">{@render aside()}</p>{/if}
		</main>
		<div class="lang"><LanguageSelect id="lang-auth" /></div>
	</div>
	<!-- Captura real del panel con servidores de ejemplo; solo en pantallas anchas. -->
	<div class="shot" aria-hidden="true">
		<img src={asset(`signin/panel-${getLocale()}.webp`)} width="1320" height="864" alt="" loading="lazy" />
	</div>
</div>

<style>
	.auth {
		min-height: 100dvh;
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		background: var(--canvas);
	}
	.side {
		display: flex;
		flex-direction: column;
		gap: 32px;
		min-width: 0;
		padding: 20px 20px 24px;
	}
	.side > :global(.logo) {
		align-self: flex-start;
	}
	.main {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 14px;
		align-content: start;
		width: min(360px, 100%);
		margin-inline: auto;
	}
	/* Título y entradilla del mismo cuerpo, uno en claro y otra apagada: la jerarquía de la referencia. */
	h1 {
		font-size: 30px;
		line-height: 1.15;
		text-wrap: balance;
	}
	.lead {
		margin-top: 6px;
		margin-bottom: 8px;
		color: var(--muted);
		font-size: 17px;
		line-height: 1.4;
		text-wrap: pretty;
	}
	.switch {
		color: var(--muted);
		font-size: 14px;
	}
	.switch a {
		display: inline-block;
		min-height: 44px;
		padding-block: 11px;
		color: var(--text);
		font-weight: 800;
		text-decoration: underline;
		text-underline-offset: 3px;
	}
	.aside {
		color: var(--muted);
		font-size: 13px;
		line-height: 1.5;
	}
	.lang {
		width: min(360px, 100%);
		margin: auto auto 0;
	}
	.shot {
		display: none;
	}
	@media (min-width: 900px) {
		.auth {
			grid-template-columns: minmax(400px, 36%) minmax(0, 1fr);
			height: 100dvh;
		}
		.side {
			gap: 20px;
			padding: 24px 40px;
			overflow-y: auto;
		}
		.main {
			margin-block: auto;
		}
		.lang {
			margin-block: 0;
		}
		.shot {
			display: block;
			position: relative;
			overflow: hidden;
			margin: 14px 14px 14px 0;
			border-radius: var(--r-card);
			/* Un solo color plano, el de la miel, igual en claro y en oscuro. */
			background: #d99a1f;
		}
		.shot img {
			position: absolute;
			top: clamp(28px, 7vh, 72px);
			left: clamp(28px, 4vw, 64px);
			width: max(960px, 100%);
			height: auto;
			max-width: none;
			border: 1px solid #0e0a05;
			border-radius: var(--r-card);
			box-shadow: 0 24px 60px rgb(20 12 0 / 0.45);
		}
	}
	.main :global(form > .btn.primary) {
		min-height: 48px;
		font-size: 18px;
	}
	/* Los códigos (correo, dos pasos, recuperación) se leen de un vistazo. */
	.main :global(input[autocomplete='one-time-code']) {
		min-height: 48px;
		font-family: var(--mono);
		font-size: 20px;
		letter-spacing: 0.2em;
		text-align: center;
	}
	/* Google va aparte del formulario, separado por una línea. */
	.main :global(form:not([hidden]) + .google),
	.main :global(div:not([hidden]):has(> form) + .google) {
		padding-top: 12px;
		border-top: 1px solid var(--rule);
	}
	.lang :global(.field) {
		grid-template-columns: auto minmax(0, 1fr);
		align-items: center;
		gap: 4px 10px;
	}
	.lang :global(.hint) {
		grid-column: 1 / -1;
		font-size: 12px;
	}
</style>
