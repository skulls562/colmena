<script lang="ts">
	// Barra lateral de lanzador: cuenta arriba, Inicio, cada servidor como una entrada y Ajustes abajo. En estrechas manda BottomNav.
	import House from 'phosphor-svelte/lib/House';
	import Plus from 'phosphor-svelte/lib/Plus';
	import SignOut from 'phosphor-svelte/lib/SignOut';
	import SlidersHorizontal from 'phosphor-svelte/lib/SlidersHorizontal';
	import { page } from '$app/state';
	import About from './About.svelte';
	import Block from './Block.svelte';
	import Avatar from './Avatar.svelte';
	import { shownName } from '#lib/profile.ts';
	import Cover from './Cover.svelte';
	import { sortInstances } from '#lib/filters.ts';
	import { SECTIONS } from '#lib/navSections.ts';
	import { t } from '#lib/i18n/index.ts';
	import { can, instances, session } from '#lib/stores.svelte.ts';

	let { onlogout }: { onlogout: () => void } = $props();
	const list = $derived(sortInstances(instances.list));
	const path = $derived(page.url.pathname);
</script>

<aside class="side">
	<div class="who">
		<a class="it" href="/cuenta" aria-label="{t('nav.account')}: {session.user?.username}" aria-current={path === '/cuenta' ? 'page' : undefined}>
			<Avatar at={session.user?.profile?.avatar} size={30} />
			<span class="txt"><strong>{shownName(session.user)}</strong><span>{t('nav.accountShort')}</span></span>
		</a>
		<button type="button" class="out" onclick={onlogout} aria-label={t('nav.logout')} title={t('nav.logout')}><SignOut size={18} /></button>
	</div>
	<a class="it" href="/" aria-current={path === '/' ? 'page' : undefined}><House size={30} /><span class="txt"><strong class="up">{t('nav.start')}</strong></span></a>

	<nav class="sections" aria-label={t('nav.sections')}>
		{#each SECTIONS as s (s.href)}
			<a class="it" href={s.href} aria-current={path === s.href || path.startsWith(`${s.href}/`) ? 'page' : undefined}><Block name={s.art} width={30} /><span class="txt"><strong class="up">{t(s.label)}</strong></span></a>
		{/each}
	</nav>

	<nav class="list" aria-label={t('nav.library')}>
		{#each list as i (i.id)}
			<a class="it" href="/i/{i.id}" aria-current={path === `/i/${i.id}` ? 'page' : undefined} data-state={i.state}>
				<span class="thumb"><Cover instance={i} /></span>
				<span class="txt">
					<strong>{i.name}</strong>
					<span><span class="dot" aria-hidden="true"></span>{t(i.asleep && i.state === 'stopped' ? 'state.asleep' : `state.${i.state}`)}</span>
				</span>
			</a>
		{/each}
	</nav>

	<About />

	<a class="it" href="/nuevo" aria-current={path.startsWith('/nuevo') ? 'page' : undefined}><Plus size={30} /><span class="txt"><strong class="up">{t('nav.new')}</strong></span></a>
	{#if can.machine}
		<a class="it" href="/admin" aria-current={path === '/admin' ? 'page' : undefined}><SlidersHorizontal size={30} /><span class="txt"><strong class="up">{t('nav.admin')}</strong></span></a>
	{/if}
</aside>

<style>
	.side {
		display: none;
	}
	@media (min-width: 900px) {
		.side {
			position: fixed;
			z-index: var(--z-nav);
			inset: 0 auto 0 0;
			width: var(--side-w);
			display: flex;
			flex-direction: column;
			background: var(--side);
			border-right: 2px solid var(--line-dark);
		}
	}
	.sections .it {
		min-height: 46px;
	}
	/* En pantallas bajas la lista de servidores conserva sitio. */
	.list {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		overscroll-behavior: none;
	}
	/* Entradas rectangulares apiladas; la activa lleva la marca vertical a la izquierda. */
	.it {
		position: relative;
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 62px;
		padding: 8px 12px 8px 16px;
		border-bottom: 2px solid var(--line-dark);
		box-shadow: inset 0 2px 0 rgb(255 255 255 / 0.05);
		color: var(--text);
		text-decoration: none;
	}
	.it:hover {
		background: var(--card);
		text-decoration: none;
	}
	.it[aria-current='page'] {
		background: var(--control);
	}
	.it[aria-current='page']::before {
		content: '';
		position: absolute;
		left: 4px;
		top: 16px;
		bottom: 16px;
		width: 4px;
		background: var(--text);
	}
	.thumb {
		flex: none;
		width: 44px;
		height: 34px;
		border: 2px solid var(--line-dark);
	}
	.it :global(svg) {
		flex: none;
	}
	.txt {
		display: grid;
		min-width: 0;
		font-size: 13px;
	}
	.txt strong {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		font-size: 14px;
	}
	.txt .up {
		text-transform: uppercase;
		font-size: 13px;
		white-space: normal;
	}
	.txt > span {
		display: flex;
		align-items: center;
		gap: 6px;
		color: var(--muted);
	}
	.dot {
		width: 8px;
		height: 8px;
		background: var(--state);
	}
	.who {
		display: flex;
		align-items: stretch;
		border-bottom: 2px solid var(--line-dark);
	}
	.who .it {
		flex: 1;
		min-width: 0;
		min-height: 72px;
		border-bottom: 0;
	}
	.out {
		width: 44px;
		border: 0;
		background: transparent;
		color: var(--muted);
		cursor: pointer;
	}
	.out:hover {
		color: var(--text);
		background: var(--card);
	}
</style>
