<script lang="ts">
	import Archive from 'phosphor-svelte/lib/Archive';
	import ArrowLeft from 'phosphor-svelte/lib/ArrowLeft';
	import Broadcast from 'phosphor-svelte/lib/Broadcast';
	import CaretRight from 'phosphor-svelte/lib/CaretRight';
	import ClockCountdown from 'phosphor-svelte/lib/ClockCountdown';
	import DotsThree from 'phosphor-svelte/lib/DotsThree';
	import FolderOpen from 'phosphor-svelte/lib/FolderOpen';
	import Globe from 'phosphor-svelte/lib/Globe';
	import House from 'phosphor-svelte/lib/House';
	import Package from 'phosphor-svelte/lib/Package';
	import Play from 'phosphor-svelte/lib/Play';
	import SlidersHorizontal from 'phosphor-svelte/lib/SlidersHorizontal';
	import Sparkle from 'phosphor-svelte/lib/Sparkle';
	import Stop from 'phosphor-svelte/lib/Stop';
	import Terminal from 'phosphor-svelte/lib/Terminal';
	import UsersThree from 'phosphor-svelte/lib/UsersThree';
	import { onMount, type Component } from 'svelte';
	import { page } from '$app/state';
	import BackupsTab from '../BackupsTab.svelte';
	import FilesTab from '../FilesTab.svelte';
	import InstanceNotices from '../InstanceNotices.svelte';
	import { dismissRestartOp, isRestartProblem, restartState } from '#lib/minecraft/restartState.svelte.ts';
	import Menu from '../Menu.svelte';
	import SchedulerTab from '../SchedulerTab.svelte';
	import StateLabel from '../StateLabel.svelte';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { badgeText } from '#lib/minecraft/access.ts';
	import { accessAlerts, refreshPending } from '#lib/minecraft/accessAlerts.svelte.ts';
	import { MC_NAV_GROUPS, sectionFrom, type McSection } from '#lib/minecraft/nav.ts';
	import { can } from '#lib/stores.svelte.ts';
	import type { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { Instance, InstanceAction } from '#lib/types.ts';
	import McAssistant from './McAssistant.svelte';
	import McConsole from './McConsole.svelte';
	import McContent from './McContent.svelte';
	import McNetwork from './McNetwork.svelte';
	import McOverview from './McOverview.svelte';
	import McPlayers from './McPlayers.svelte';
	import McSettings from './McSettings.svelte';
	import McWorlds from './McWorlds.svelte';
	import RunConfirm from './RunConfirm.svelte';

	let {
		inst,
		watcher,
		restoringNow,
		a,
		busy,
		act,
		ask
	}: {
		inst: Instance;
		watcher: TaskWatcher | null;
		restoringNow: boolean;
		a: { start: boolean; stop: boolean; restart: boolean; kill: boolean } | null;
		busy: InstanceAction | null;
		act: (a: InstanceAction) => void | Promise<void>;
		ask: (a: InstanceAction) => void;
	} = $props();

	const ICONS: Record<McSection, Component> = {
		resumen: House,
		consola: Terminal,
		jugadores: UsersThree,
		contenido: Package,
		mundos: Globe,
		archivos: FolderOpen,
		copias: Archive,
		programador: ClockCountdown,
		red: Broadcast,
		asistente: Sparkle,
		ajustes: SlidersHorizontal
	};
	const section = $derived(sectionFrom(page.url.searchParams.get('tab')));
	const software = $derived(String(inst.variables.software ?? 'paper'));
	const version = $derived(String(inst.variables.mc_version ?? ''));
	const isMods = $derived(['fabric', 'quilt', 'forge', 'neoforge'].includes(software));
	const label = (k: McSection) => t(`mc.nav.${k}` as MessageKey);
	const href = (k: McSection) => `?tab=${k}`;

	// Barra inferior del móvil: lo más usado a la vista y el resto en «Más».
	const PRIMARY: McSection[] = ['resumen', 'consola', 'jugadores', 'contenido'];
	const MORE: McSection[] = MC_NAV_GROUPS.flat().filter((k) => !PRIMARY.includes(k));
	let more = $state(false);
	$effect(() => {
		section;
		more = false;
	});

	// Solicitudes esperando: el aviso en vivo llega por la consola; esto cubre la primera lectura y los avisos perdidos.
	const waiting = $derived(accessAlerts.pending[inst.id] ?? 0);
	onMount(() => {
		refreshPending(inst.id);
		const timer = setInterval(() => document.visibilityState === 'visible' && refreshPending(inst.id), 30_000);
		return () => clearInterval(timer);
	});

	// Un reinicio que falló o se canceló sin que lo pidiera la persona no desaparece solo: se queda aquí hasta que se descarte.
	const restartOp = $derived(restartState.byId[inst.id] ?? null);
	const restartProblem = $derived(isRestartProblem(restartOp) ? restartOp : null);

	const menuItems = $derived([
		{ key: 'restart', label: t('action.restart'), disabled: !a?.restart || !can.operate || restoringNow },
		{ key: 'kill', label: t('action.kill'), disabled: !a?.kill || !can.operate, danger: true }
	]);
</script>

{#snippet who()}
	<div class="who">
		<h1>{inst.name}</h1>
		<p class="meta">
			<StateLabel state={inst.state} install={inst.install.status} />
			<span class="mono dim">{software} {version}</span>
		</p>
		<div class="acts" role="group" aria-label={t('detail.actions')}>
			{#if a?.stop}
				<button class="btn sm" disabled={busy !== null || !can.operate} onclick={() => ask('stop')}><Stop size={16} weight="fill" />{t('action.stop')}</button>
			{:else}
				<button class="btn sm primary" disabled={!a?.start || busy !== null || !can.operate || restoringNow} onclick={() => act('start')}><Play size={16} weight="fill" />{t('action.start')}</button>
			{/if}
			<Menu items={menuItems} label={t('mc.moreActions')} onpick={(k) => ask(k as InstanceAction)} />
		</div>
	</div>
{/snippet}

<div class="page mc">
	<aside class="rail">
		<a class="back btn sm ghost" href="/"><ArrowLeft size={16} />{t('nav.library')}</a>
		{@render who()}
		<nav aria-label={t('mc.nav.label')} class="side">
			{#each MC_NAV_GROUPS as group, gi (gi)}
				<ul class="grp">
					{#each group as k (k)}
						{@const Icon = ICONS[k]}
						<li>
							<a href={href(k)} class="row" aria-current={section === k ? 'page' : undefined} data-sveltekit-replacestate data-sveltekit-noscroll data-sveltekit-keepfocus>
								<Icon size={18} />
								<span>{label(k)}</span>
								{#if k === 'red' && waiting > 0}<span class="badge mono" aria-hidden="true">{badgeText(waiting)}</span><span class="sr-only">{t('mc.net.reqCount', { n: waiting })}</span>{/if}
								<CaretRight size={14} class="arrow" />
							</a>
						</li>
					{/each}
				</ul>
			{/each}
		</nav>
	</aside>

	<div class="top">
		<a class="back btn sm ghost" href="/"><ArrowLeft size={16} />{t('nav.library')}</a>
		{@render who()}
	</div>

	<section class="stage" aria-label={label(section)}>
		<InstanceNotices {inst} {restoringNow} />
		{#if restartProblem}
			<section class="note bad restartbad" role="alert">
				<div>
					<strong>{t(`mc.rs.problem.${restartProblem.phase === 'failed' ? 'failed' : 'canceled'}` as MessageKey)}</strong>
					<p>{restartProblem.error || t('mc.rs.problem.noReason')}</p>
				</div>
				<button class="btn sm tall" onclick={() => dismissRestartOp(inst.id)}>{t('mc.rs.problem.dismiss')}</button>
			</section>
		{/if}
		<h2 class="sec">{label(section)}</h2>

		<!-- La consola sigue montada: no pierde el búfer ni la conexión al cambiar de sección, y mantiene vivas las métricas. -->
		<div hidden={section !== 'consola'}><McConsole {inst} /></div>
		{#if section === 'resumen'}
			<McOverview {inst} {a} {busy} {act} {ask} {restoringNow} />
		{:else if section === 'jugadores'}
			<McPlayers {inst} />
		{:else if section === 'contenido'}
			<McContent {inst} />
		{:else if section === 'mundos'}
			<McWorlds {inst} />
		{:else if section === 'archivos'}
			<FilesTab instance={inst} {watcher} />
		{:else if section === 'copias'}
			<BackupsTab instance={inst} {watcher} />
		{:else if section === 'programador'}
			<SchedulerTab instance={inst} />
		{:else if section === 'red'}
			<McNetwork {inst} />
		{:else if section === 'asistente'}
			<McAssistant {inst} />
		{:else if section === 'ajustes'}
			<McSettings {inst} />
		{/if}
	</section>
</div>

<RunConfirm />

<nav class="bar" aria-label={t('mc.nav.label')}>
	<ul>
		{#each PRIMARY as k (k)}
			{@const Icon = ICONS[k]}
			<li><a href={href(k)} aria-current={section === k ? 'page' : undefined} data-sveltekit-replacestate data-sveltekit-noscroll><Icon size={22} /><span>{k === 'contenido' ? (isMods ? t('mc.nav.modsShort') : t('mc.nav.pluginsShort')) : label(k)}</span></a></li>
		{/each}
		<li>
			<button class="morebtn" aria-expanded={more} aria-controls="mc-more" onclick={() => (more = !more)} aria-current={MORE.includes(section) ? 'page' : undefined}>
				<DotsThree size={22} weight="bold" />{#if waiting > 0}<i class="dot" aria-hidden="true"></i><span class="sr-only">{t('mc.net.reqCount', { n: waiting })}</span>{/if}<span>{t('mc.nav.more')}</span>
			</button>
		</li>
	</ul>
	{#if more}
		<ul id="mc-more" class="sheet">
			{#each MORE as k (k)}
				{@const Icon = ICONS[k]}
				<li><a href={href(k)} aria-current={section === k ? 'page' : undefined} data-sveltekit-replacestate data-sveltekit-noscroll><Icon size={20} />{label(k)}{#if k === 'red' && waiting > 0}<span class="badge mono" aria-hidden="true">{badgeText(waiting)}</span><span class="sr-only">{t('mc.net.reqCount', { n: waiting })}</span>{/if}</a></li>
			{/each}
		</ul>
	{/if}
</nav>

<style>
	.mc {
		display: grid;
		grid-template-columns: 252px minmax(0, 1fr);
		gap: 0 36px;
		align-items: start;
		padding-top: 12px;
	}
	/* Refero afd725f0-1182-48bc-be7a-7e643412f1a9 – Lightdash: «Chapter index». Marco de filas con líneas de 1 px,
	   fila actual sobre superficie elevada con flecha al final, filas inactivas atenuadas; sin ensanchar el resto. */
	.rail {
		position: sticky;
		top: 72px;
		display: grid;
		gap: 14px;
		max-height: calc(100dvh - 84px);
		overflow-y: auto;
	}
	.back {
		justify-self: start;
		margin-left: -10px;
	}
	.who h1 {
		font-size: 20px;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px 12px;
		margin-top: 4px;
		font-size: 13px;
	}
	.acts {
		display: flex;
		gap: 8px;
		margin-top: 12px;
		align-items: center;
	}
	.side {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		overflow: hidden;
		background: var(--well);
	}
	.grp + .grp {
		border-top: 1px solid var(--rule);
	}
	.row {
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 44px;
		padding: 0 14px;
		color: var(--muted);
		font-size: 14px;
		transition: background var(--t), color var(--t);
	}
	.row:hover {
		background: var(--card);
		color: var(--text);
		text-decoration: none;
	}
	.row[aria-current='page'] {
		background: var(--tint);
		color: var(--text);
		box-shadow: inset 2px 0 0 var(--accent);
	}
	/* Globo de solicitudes esperando: ámbar apagado, mismo «ready» de la marca. */
	.badge {
		min-width: 20px;
		padding: 0 6px;
		border-radius: 10px;
		background: color-mix(in srgb, var(--ready) 16%, transparent);
		color: var(--ready);
		font-size: 12px;
		line-height: 20px;
		text-align: center;
	}
	.row .badge {
		margin-left: auto;
	}
	.row .badge ~ :global(.arrow) {
		margin-left: 8px;
	}
	.sheet .badge {
		margin-left: auto;
	}
	.morebtn {
		position: relative;
	}
	.dot {
		position: absolute;
		top: 8px;
		right: calc(50% - 18px);
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--ready);
	}
	.row :global(.arrow) {
		margin-left: auto;
		opacity: 0;
		transition: opacity var(--t);
	}
	.row[aria-current='page'] :global(.arrow),
	.row:hover :global(.arrow) {
		opacity: 0.7;
	}
	.row:focus-visible {
		outline-offset: -2px;
	}
	.restartbad {
		display: flex;
		margin-bottom: 12px;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.stage {
		min-width: 0;
	}
	.sec {
		font-size: 22px;
		font-weight: 500;
		letter-spacing: -0.01em;
		margin-bottom: 16px;
	}
	.top,
	.bar {
		display: none;
	}
	@media (max-width: 900px) {
		.mc {
			grid-template-columns: minmax(0, 1fr);
			padding-bottom: 96px;
		}
		.rail {
			display: none;
		}
		.top {
			display: grid;
			gap: 6px;
			margin-bottom: 14px;
		}
		.sec {
			font-size: 18px;
		}
		.bar {
			display: block;
			position: fixed;
			inset: auto 0 0 0;
			z-index: var(--z-nav);
			background: var(--canvas);
			border-top: 1px solid var(--rule);
			padding-bottom: env(safe-area-inset-bottom);
		}
		.bar ul:first-child {
			display: grid;
			grid-template-columns: repeat(5, 1fr);
		}
		.bar a,
		.morebtn {
			display: grid;
			justify-items: center;
			align-content: center;
			gap: 2px;
			width: 100%;
			min-height: 56px;
			background: none;
			border: 0;
			color: var(--muted);
			font-size: 11px;
			cursor: pointer;
		}
		.bar a:hover {
			text-decoration: none;
		}
		.bar a[aria-current='page'],
		.morebtn[aria-current='page'] {
			color: var(--text);
			box-shadow: inset 0 2px 0 var(--accent);
		}
		.sheet {
			position: absolute;
			inset: auto 8px 64px 8px;
			background: var(--card);
			border: 1px solid var(--edge);
			border-radius: var(--r-card);
			box-shadow: var(--shadow-card);
			padding: 6px;
		}
		.sheet a {
			display: flex;
			flex-direction: row;
			justify-content: flex-start;
			gap: 12px;
			min-height: 48px;
			padding: 0 12px;
			font-size: 14px;
			color: var(--text);
		}
		.sheet a[aria-current='page'] {
			box-shadow: none;
			color: var(--accent-text);
		}
	}
</style>
