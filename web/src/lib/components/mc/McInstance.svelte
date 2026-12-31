<script lang="ts">
	import Archive from 'phosphor-svelte/lib/Archive';
	import Broadcast from 'phosphor-svelte/lib/Broadcast';
	import CaretRight from 'phosphor-svelte/lib/CaretRight';
	import ChartLine from 'phosphor-svelte/lib/ChartLine';
	import ClockCountdown from 'phosphor-svelte/lib/ClockCountdown';
	import DotsThree from 'phosphor-svelte/lib/DotsThree';
	import SquaresFour from 'phosphor-svelte/lib/SquaresFour';
	import Sun from 'phosphor-svelte/lib/Sun';
	import FolderOpen from 'phosphor-svelte/lib/FolderOpen';
	import Globe from 'phosphor-svelte/lib/Globe';
	import House from 'phosphor-svelte/lib/House';
	import Package from 'phosphor-svelte/lib/Package';
	import SlidersHorizontal from 'phosphor-svelte/lib/SlidersHorizontal';
	import Terminal from 'phosphor-svelte/lib/Terminal';
	import UsersThree from 'phosphor-svelte/lib/UsersThree';
	import { onMount, type Component } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import BackupsTab from '../BackupsTab.svelte';
	import Dialog from '../Dialog.svelte';
	import FilesTab from '../FilesTab.svelte';
	import InstanceHeader from '../InstanceHeader.svelte';
	import InstanceNotices from '../InstanceNotices.svelte';
	import MetricsTab from '../MetricsTab.svelte';
	import { dismissRestartOp, isRestartProblem, restartState } from '#lib/minecraft/restartState.svelte.ts';
	import SchedulerTab from '../SchedulerTab.svelte';
	import { t, tSavedError, type MessageKey } from '#lib/i18n/index.ts';
	import { badgeText } from '#lib/minecraft/access.ts';
	import { accessAlerts, refreshPending } from '#lib/minecraft/accessAlerts.svelte.ts';
	import { MC_NAV_GROUPS, mcBarSections, mcSections, sectionFrom, type McSection } from '#lib/minecraft/nav.ts';
	import { can } from '#lib/stores.svelte.ts';
	import type { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { Instance, InstanceAction } from '#lib/types.ts';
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
		graficas: ChartLine,
		archivos: FolderOpen,
		copias: Archive,
		programador: ClockCountdown,
		red: Broadcast,
		ajustes: SlidersHorizontal
	};
	const allowed = $derived(mcSections(inst));
	const groups = $derived(MC_NAV_GROUPS.map((g) => g.filter((k) => allowed.includes(k))).filter((g) => g.length));
	const asked = $derived(page.url.searchParams.get('tab'));
	const section = $derived(sectionFrom(asked, allowed));
	// Una sección sin permiso pedida por la dirección lleva al resumen.
	$effect(() => {
		if (!asked || asked === section) return;
		const q = new URLSearchParams(page.url.searchParams.toString());
		q.set('tab', section);
		goto(`${page.url.pathname}?${q}`, { replace: true, reset: false });
	});
	const software = $derived(String(inst.variables.software ?? 'paper'));
	const version = $derived(String(inst.variables.mc_version ?? ''));
	const isMods = $derived(['fabric', 'quilt', 'forge', 'neoforge'].includes(software));
	const label = (k: McSection) => t(`mc.nav.${k}` as MessageKey);
	const href = (k: McSection) => `?tab=${k}`;

	const bar = $derived(mcBarSections(allowed));
	let more = $state(false);
	/** La sección en la que ya se está no navega (dejaría el foco perdido): solo se cierra la hoja. */
	function stay(e: MouseEvent, k: McSection) {
		if (k !== section) return;
		e.preventDefault();
		more = false;
	}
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

</script>

<InstanceHeader {inst} {a} {busy} {act} {ask} {restoringNow} noAddress={section === 'resumen'}>
	{#snippet meta()}<span class="mono dim">{software} {version}</span>{/snippet}
</InstanceHeader>

<div class="page mc">
	<aside class="rail">
		<nav aria-label={t('mc.nav.label')} class="side">
			{#each groups as group, gi (gi)}
				<ul class="grp">
					{#each group as k (k)}
						{@const Icon = ICONS[k]}
						<li>
							<a href={href(k)} class="row" aria-current={section === k ? 'page' : undefined} data-sveltekit-replacestate data-sveltekit-noscroll data-sveltekit-keepfocus>
								<Icon size={18} />
								<span>{label(k)}</span>
								{#if k === 'jugadores' && waiting > 0}<span class="badge mono" aria-hidden="true">{badgeText(waiting)}</span><span class="sr-only">{t('mc.net.reqCount', { n: waiting })}</span>{/if}
								<CaretRight size={14} class="arrow" />
							</a>
						</li>
					{/each}
				</ul>
			{/each}
		</nav>
	</aside>

	<section class="stage" aria-label={label(section)}>
		<InstanceNotices {inst} {restoringNow} noCrash={section === 'resumen'} />
		{#if restartProblem}
			<section class="note bad restartbad" role="alert">
				<div>
					<strong>{t(`mc.rs.problem.${restartProblem.phase === 'failed' ? 'failed' : 'canceled'}` as MessageKey)}</strong>
					<p>{tSavedError(restartProblem.error) || t('mc.rs.problem.noReason')}</p>
				</div>
				<button class="btn sm tall" onclick={() => dismissRestartOp(inst.id)}>{t('mc.rs.problem.dismiss')}</button>
			</section>
		{/if}
		<h2 class="sec">{label(section)}</h2>

		<!-- La consola sigue montada: no pierde el búfer ni la conexión al cambiar de sección, y mantiene vivas las métricas. -->
		<!-- También sin permiso de consola: por su conexión llegan el estado y los avisos. -->
		<div hidden={section !== 'consola'}><McConsole {inst} /></div>
		{#if section === 'resumen'}
			<McOverview {inst} />
		{:else if section === 'jugadores'}
			<McPlayers {inst} />
		{:else if section === 'contenido'}
			<McContent {inst} />
		{:else if section === 'mundos'}
			<McWorlds {inst} />
		{:else if section === 'graficas'}
			<MetricsTab instance={inst} titled={false} />
		{:else if section === 'archivos'}
			<FilesTab instance={inst} {watcher} />
		{:else if section === 'copias'}
			<BackupsTab instance={inst} {watcher} titled={false} />
		{:else if section === 'programador'}
			<SchedulerTab instance={inst} titled={false} />
		{:else if section === 'red'}
			<McNetwork {inst} />
		{:else if section === 'ajustes'}
			<McSettings {inst} />
		{/if}
	</section>
</div>

<RunConfirm />

<!-- En el móvil esta es la única barra inferior: la general se esconde y sus accesos van en «Más». -->
<nav class="mcbar" aria-label={t('mc.nav.label')}>
	<ul>
		{#each bar.primary as k (k)}
			{@const Icon = ICONS[k]}
			<li><a href={href(k)} aria-current={section === k ? 'page' : undefined} data-sveltekit-replacestate data-sveltekit-noscroll><Icon size={22} />{#if k === 'jugadores' && waiting > 0}<i class="dot" aria-hidden="true"></i><span class="sr-only">{t('mc.net.reqCount', { n: waiting })}</span>{/if}<span>{k === 'contenido' ? (isMods ? t('mc.nav.modsShort') : t('mc.nav.pluginsShort')) : label(k)}</span></a></li>
		{/each}
		<li>
			<button class="morebtn" aria-haspopup="dialog" aria-expanded={more} onclick={() => (more = true)} aria-current={bar.rest.includes(section) ? 'page' : undefined}>
				<DotsThree size={22} weight="bold" /><span>{t('mc.nav.more')}</span>
			</button>
		</li>
	</ul>
</nav>

<!-- <dialog> nativo: atrapa el foco, cierra con Esc o tocando fuera y devuelve el foco a «Más». -->
<Dialog bind:open={more} label={t('mc.nav.more')} align="bottom">
	<div class="sheet">
		<ul>
			{#each bar.rest as k (k)}
				{@const Icon = ICONS[k]}
				<li><a href={href(k)} aria-current={section === k ? 'page' : undefined} onclick={(e) => stay(e, k)} data-sveltekit-replacestate data-sveltekit-noscroll data-sveltekit-keepfocus><Icon size={20} />{label(k)}</a></li>
			{/each}
		</ul>
		<ul class="general">
			<li><a href="/"><SquaresFour size={20} />{t('nav.library')}</a></li>
			<li><a href="/hoy"><Sun size={20} />{t('nav.today')}</a></li>
		</ul>
		<button class="btn sm ghost" onclick={() => (more = false)}>{t('common.close')}</button>
	</div>
</Dialog>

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
		overscroll-behavior: none;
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
		background: color-mix(in srgb, var(--accent) 20%, var(--well));
		color: var(--text);
		box-shadow: inset 4px 0 0 var(--accent);
	}
	/* Globo de solicitudes esperando: ámbar apagado, mismo «ready» de la marca. */
	.badge {
		min-width: 20px;
		padding: 0 6px;
		border-radius: 10px;
		background: var(--card);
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
		margin-bottom: 16px;
	}
	.mcbar {
		display: none;
	}
	.sheet {
		display: grid;
		gap: 8px;
		padding: 8px 8px calc(8px + env(safe-area-inset-bottom));
	}
	.sheet a {
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 48px;
		padding: 0 12px;
		border-radius: var(--r-ctl);
		font-size: 14px;
		color: var(--text);
	}
	.sheet a:hover {
		background: var(--control);
		text-decoration: none;
	}
	.sheet a[aria-current='page'] {
		color: var(--accent-text);
		font-weight: 700;
	}
	.sheet .general {
		border-top: 1px solid var(--rule);
		padding-top: 8px;
	}
	@media (max-width: 900px) {
		.mc {
			grid-template-columns: minmax(0, 1fr);
			padding-bottom: 96px;
		}
		.rail {
			display: none;
		}
		.mcbar {
			display: block;
			position: fixed;
			inset: auto 0 0 0;
			z-index: var(--z-nav);
			background: var(--canvas);
			border-top: 1px solid var(--rule);
			padding-bottom: env(safe-area-inset-bottom);
		}
		.mcbar ul {
			display: grid;
			grid-auto-flow: column;
			grid-auto-columns: 1fr;
		}
		.mcbar a,
		.morebtn {
			position: relative;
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
		.mcbar a:hover {
			text-decoration: none;
		}
		.mcbar a[aria-current='page'],
		.morebtn[aria-current='page'] {
			color: var(--text);
			box-shadow: inset 0 2px 0 var(--accent);
		}
	}
	@media (max-width: 720px) {
		.mc {
			padding-bottom: 32px;
		}
		:global(body:has(nav.mcbar) nav.tabs) {
			display: none;
		}
	}
	/* Por encima de 720 px la cabecera ya lleva Inicio y Hoy. */
	@media (min-width: 721px) {
		.sheet .general {
			display: none;
		}
	}
</style>
