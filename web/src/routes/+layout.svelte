<script lang="ts">
	import { art, loadArt } from '#lib/art.svelte.ts';
	import '@fontsource/jersey-15';
	import '@fontsource-variable/figtree';
	import '@fontsource-variable/geist-mono';
	import '../app.css';
	import IconContext from 'phosphor-svelte/lib/IconContext';
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlass';
	import Plus from 'phosphor-svelte/lib/Plus';
	import ShieldCheck from 'phosphor-svelte/lib/ShieldCheck';
	import SignOut from 'phosphor-svelte/lib/SignOut';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount, untrack } from 'svelte';
	import { api, MOCK, setTotpSetupHandler, setUnauthorizedHandler } from '#lib/api.ts';
	import BottomNav from '#lib/components/BottomNav.svelte';
	import FirewallNotice from '#lib/components/FirewallNotice.svelte';
	import CommandPalette from '#lib/components/CommandPalette.svelte';
	import Logo from '#lib/components/Logo.svelte';
	import Sidebar from '#lib/components/Sidebar.svelte';
	import TexturesWelcome from '#lib/components/TexturesWelcome.svelte';
	import Toasts from '#lib/components/Toasts.svelte';
	import UpdateBanner from '#lib/components/UpdateBanner.svelte';
	import { SECTIONS } from '#lib/navSections.ts';
	import { applyProfileLocale, initLocale, t } from '#lib/i18n/index.ts';
	import Avatar from '#lib/components/Avatar.svelte';
	import { homePath, shownName } from '#lib/profile.ts';
	import { disablePush, syncPush } from '#lib/pwa/push.ts';
	import { registerWorker } from '#lib/pwa/register.ts';
	import { pwaState } from '#lib/pwa/state.svelte.ts';
	import { can, loadSession, loadTemplates, refreshInstances, refreshLoans, refreshSyncs, session, startPolling, stopPolling } from '#lib/stores.svelte.ts';

	let { children } = $props();
	// Antes de pintar nada: idioma guardado o, la primera vez, el del navegador (no se envía nada fuera).
	initLocale();
	let palette = $state(false);

	onMount(() => {
		setUnauthorizedHandler(() => {
			session.status = 'anon';
		});
		// El rol exige la verificación en dos pasos y la cuenta no la tiene: solo sirve la página de la cuenta.
		setTotpSetupHandler(() => {
			if (session.user) session.user = { ...session.user, totp: { ...session.user.totp, required: true } };
		});
		loadSession();
		registerWorker((h) => {
			pwaState.update = h;
			pwaState.dismissed = false;
		});
		return () => {
			setUnauthorizedHandler(null);
			setTotpSetupHandler(null);
			stopPolling();
		};
	});

	const authPage = $derived(['/login', '/registro', '/setup'].includes(page.url.pathname));

	// Guardia de rutas según la sesión.
	$effect(() => {
		const path = page.url.pathname;
		if (session.status === 'loading') return;
		if (session.status === 'setup' && path !== '/setup') goto('/setup', { replace: true });
		else if (session.status === 'anon' && !authPage) goto('/login', { replace: true });
		else if (session.status === 'authed' && (path === '/login' || path === '/registro' || path === '/setup')) goto(homePath(session.user), { replace: true });
		else if (session.status === 'authed' && session.user?.totp.required && !session.user.totp.enabled && path !== '/cuenta') goto('/cuenta', { replace: true });
	});

	// El inicio del perfil solo vale al entrar, no al pulsar «Inicio» después.
	let entered = false;
	$effect(() => {
		if (session.status !== 'authed') {
			entered = false;
			return;
		}
		if (entered) return;
		entered = true;
		untrack(() => {
			const home = homePath(session.user);
			if (page.url.pathname === '/' && home !== '/') goto(home, { replace: true });
		});
	});
	$effect(() => {
		const accent = session.status === 'authed' ? session.user?.profile?.accent : '';
		if (accent) document.documentElement.dataset.accent = accent;
		else delete document.documentElement.dataset.accent;
	});
	$effect(() => {
		if (session.status === 'authed') applyProfileLocale(session.user?.profile?.lang ?? '');
	});

	$effect(() => {
		if (session.status === 'authed') {
			refreshInstances();
			refreshSyncs();
			refreshLoans();
			loadTemplates();
			startPolling();
		} else stopPolling();
	});

	// Los avisos de este navegador son de quien los activó, no de quien entre después.
	const userId = $derived(session.status === 'authed' ? session.user?.id : undefined);
	// Si el administrador activó las texturas originales, la interfaz las usa.
	let artAsked = $state(false);
	let welcome = $state(false);
	$effect(() => {
		if (userId) void loadArt().finally(() => (artAsked = true));
		else {
			art.state = 'off';
			art.ask = undefined;
			artAsked = welcome = false;
		}
	});
	// Mientras bajan, se pregunta cada poco.
	$effect(() => {
		if (art.state !== 'downloading') return;
		const timer = setInterval(loadArt, 2000);
		return () => clearInterval(timer);
	});
	// La primera pantalla de la dueña del equipo; se queda hasta que la cierra, aunque ya haya decidido.
	$effect(() => {
		if (art.ask) welcome = true;
	});
	const totpPending = $derived(!!session.user?.totp.required && !session.user.totp.enabled);
	const welcoming = $derived(welcome && session.status === 'authed' && !authPage && !totpPending);
	// Para que no asome la biblioteca antes de saber si toca.
	const holding = $derived(session.status === 'authed' && !authPage && can.machine && !artAsked);
	const chrome = $derived(session.status === 'authed' && !authPage && !welcoming && !holding);
	$effect(() => {
		if (userId) syncPush(userId);
	});

	async function logout() {
		// Sin red no se espera más: el resto lo hace syncPush cuando alguien vuelva a entrar.
		await Promise.race([disablePush(), new Promise((r) => setTimeout(r, 3000))]);
		await api.logout().catch(() => {});
		session.user = null;
		session.status = 'anon';
	}

	function onKey(e: KeyboardEvent) {
		if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && session.status === 'authed' && !welcoming) {
			e.preventDefault();
			palette = !palette;
		}
	}
</script>

<svelte:window onkeydown={onKey} />
<svelte:head><title>Colmena</title></svelte:head>

<!-- Los iconos son decorativos: cada botón o enlace lleva su propio nombre accesible. -->
<IconContext values={{ 'aria-hidden': 'true', weight: 'regular' }}>
<a class="skip btn" href="#main">{t('nav.skip')}</a>

{#if chrome}
	<Sidebar onlogout={logout} />
	<header class="top withSide">
		<div class="in">
			<a class="brand" href="/" aria-label={t('nav.home')}><Logo word size={28} /></a>
			<div class="sec">
				<span class="sect" aria-hidden="true">Colmena</span>
				<nav aria-label={t('nav.main')}>
					<a href="/" aria-current={page.url.pathname === '/' ? 'page' : undefined}>{t('nav.library')}</a>
					<a href="/hoy" aria-current={page.url.pathname === '/hoy' ? 'page' : undefined}>{t('nav.today')}</a>
					<!-- Con barra lateral ya están ahí. -->
					{#each SECTIONS as s (s.href)}
						<a class="narrow" href={s.href} aria-current={page.url.pathname === s.href ? 'page' : undefined}>{t(s.label)}</a>
					{/each}
				</nav>
			</div>
			<div class="end">
				{#if MOCK}<span class="mock mono" title={t('nav.mockHint')}>{t('nav.mock')}</span>{/if}
				<button class="btn sm glass search" onclick={() => (palette = true)} aria-label="{t('nav.search')} Ctrl K" aria-keyshortcuts="Control+K">
					<MagnifyingGlass size={16} />
					<span class="lbl">{t('nav.search')}</span>
					<kbd class="mono">Ctrl K</kbd>
				</button>
				<a class="btn sm primary" href="/nuevo" aria-label={t('nav.new')}><Plus size={16} /><span class="lbl">{t('nav.new')}</span></a>
				{#if can.machine}<a class="btn sm ghost who" href="/admin" aria-label={t('nav.admin')} aria-current={page.url.pathname === '/admin' ? 'page' : undefined}><ShieldCheck size={18} /><span class="lbl">{t('nav.admin')}</span></a>{/if}
				<a class="btn sm ghost who" href="/cuenta" aria-label="{t('nav.account')}: {session.user?.username}" aria-current={page.url.pathname === '/cuenta' ? 'page' : undefined}><Avatar at={session.user?.profile?.avatar} size={18} /><span class="lbl">{shownName(session.user)}</span></a>
				<button class="btn sm ghost icon out" onclick={logout} aria-label={t('nav.logout')} title="{t('nav.logout')} ({session.user?.username})"><SignOut size={18} /></button>
			</div>
		</div>
	</header>
{/if}

<main id="main" tabindex="-1" class:withTabs={chrome} class:withSide={chrome}>
	<UpdateBanner />
	{#if chrome && can.machine}<FirewallNotice />{/if}
	{#if session.status === 'loading' || holding}
		<div class="boot" role="status" aria-label={t('common.loading')}>
			<Logo size={56} />
		</div>
	{:else if welcoming}
		<TexturesWelcome onclose={() => (welcome = false)} />
	{:else}
		{@render children()}
	{/if}
</main>

{#if session.status === 'authed' && !welcoming}<CommandPalette bind:open={palette} />{/if}
{#if chrome}<BottomNav />{/if}
<Toasts />
</IconContext>

<style>
	.skip {
		position: fixed;
		left: 12px;
		top: -60px;
		z-index: 100;
	}
	.skip:focus {
		top: 12px;
	}
	/* Cabecera de lanzador: nombre de la sección en pequeño y, debajo, pestañas en línea con subrayado verde. */
	.top {
		position: sticky;
		top: 0;
		z-index: var(--z-nav);
		background: var(--head);
		border-bottom: 2px solid var(--line-dark);
	}
	.in {
		height: calc(72px + env(safe-area-inset-top));
		padding: env(safe-area-inset-top) max(20px, env(safe-area-inset-right)) 0 max(20px, env(safe-area-inset-left));
		display: flex;
		align-items: center;
		gap: 20px;
	}
	.brand {
		display: flex;
		align-items: center;
		min-height: 44px;
		text-decoration: none;
	}
	.sec {
		align-self: stretch;
		display: flex;
		flex-direction: column;
		justify-content: flex-end;
		gap: 2px;
	}
	.sect {
		font-size: 12px;
		font-weight: 800;
		text-transform: uppercase;
		letter-spacing: 0.04em;
	}
	nav {
		display: flex;
		gap: 22px;
	}
	nav a {
		display: inline-flex;
		align-items: center;
		min-height: 36px;
		border-bottom: 4px solid transparent;
		color: var(--muted);
		font-size: 16px;
		font-weight: 500;
	}
	nav a:hover {
		color: var(--text);
		text-decoration: none;
	}
	nav a[aria-current='page'] {
		color: var(--text);
		font-weight: 800;
		border-bottom-color: var(--accent);
	}
	@media (min-width: 900px) {
		.top.withSide,
		main.withSide {
			margin-left: var(--side-w);
		}
		nav a.narrow,
		.brand,
		.end .who,
		.end .primary,
		.end .out {
			display: none;
		}
	}
	.end {
		margin-left: auto;
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.search kbd {
		font-size: 11px;
		color: var(--dim);
		border: 1px solid var(--rule);
		border-radius: 4px;
		padding: 0 5px;
	}
	.mock {
		font-size: 11px;
		color: var(--muted);
		border: 1px solid var(--edge);
		border-radius: 4px;
		padding: 2px 6px;
	}
	:global(:root) {
		--bottom-nav-h: 0px;
	}
	.boot {
		min-height: 100dvh;
		display: grid;
		place-items: center;
	}
	/* Tableta sin barra lateral: los botones de la cabecera se quedan en icono para no salirse. */
	@media (min-width: 721px) and (max-width: 899px) {
		.brand,
		.end .lbl,
		.search kbd,
		.mock {
			display: none;
		}
		.end {
			gap: 2px;
		}
		nav {
			gap: 14px;
		}
	}
	@media (max-width: 720px) {
		:global(:root) {
			--bottom-nav-h: 56px;
		}
		.in {
			padding: env(safe-area-inset-top) max(12px, env(safe-area-inset-right)) 0 max(12px, env(safe-area-inset-left));
			gap: 4px;
		}
		main.withTabs {
			padding-bottom: calc(var(--bottom-nav-h) + env(safe-area-inset-bottom));
		}
		.end {
			gap: 2px;
		}
		.lbl,
		.search kbd,
		.mock {
			display: none;
		}
		.search,
		.end .who,
		.end .primary {
			width: 44px;
			min-height: 44px;
			padding: 0;
		}
		.sec {
			display: none;
		}
	}
</style>
