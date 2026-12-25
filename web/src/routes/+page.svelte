<script lang="ts">
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlass';
	import Plus from 'phosphor-svelte/lib/Plus';
	import { onMount } from 'svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import InstanceCard from '#lib/components/InstanceCard.svelte';
	import InstanceRow from '#lib/components/InstanceRow.svelte';
	import MapView from '#lib/components/MapView.svelte';
	import Welcome from '#lib/components/Welcome.svelte';
	import Copy from 'phosphor-svelte/lib/Copy';
	import { api } from '#lib/api.ts';
	import StateLabel from '#lib/components/StateLabel.svelte';
	import { bloqueSrc, type Bloque } from '#lib/bloques.ts';
	import Cover from '#lib/components/Cover.svelte';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { actionsFor, allTags, filterInstances, sortInstances, summarize } from '#lib/filters.ts';
	import { getLocale, t } from '#lib/i18n/index.ts';
	import { can, instances, refreshInstances, runAction, session, toast } from '#lib/stores.svelte.ts';
	import type { InstanceState } from '#lib/types.ts';

	type View = 'tiles' | 'list' | 'map';
	let view = $state<View>('tiles');
	let query = $state('');
	let tags = $state<string[]>([]);
	let stateFilter = $state<InstanceState | 'all' | 'busy'>('all');

	onMount(() => {
		const v = localStorage.getItem('colmena.view');
		if (v === 'tiles' || v === 'list' || v === 'map') view = v;
	});
	function setView(v: View) {
		view = v;
		localStorage.setItem('colmena.view', v);
	}

	// La franja grande manda sobre un servidor: el elegido y, si no, el primero que se pueda encender. Se fija para que no salte al arrancarlo.
	let picked = $state('');
	$effect(() => {
		if (instances.list.some((i) => i.id === picked)) return;
		const list = sortInstances(instances.list);
		picked = (list.find((i) => i.state === 'stopped' && actionsFor(i).start) ?? list[0])?.id ?? '';
	});
	const main = $derived(instances.list.find((i) => i.id === picked));
	const action = $derived(main && actionsFor(main));
	const busy = $derived(main?.state === 'starting' || main?.state === 'stopping');
	const isMc = $derived(main?.template === MC_TEMPLATE);
	function toggle() {
		if (main) runAction(main.id, action?.stop ? 'stop' : 'start');
	}
	// Dirección para copiar: en Minecraft la dice el servidor; en otros juegos, el equipo y el puerto.
	let address = $state('');
	$effect(() => {
		const id = picked;
		const mc = isMc;
		const port = main?.port;
		address = !mc && port ? `${location.hostname}:${port}` : '';
		if (!id || !mc) return;
		api
			.mcOverview(id)
			.then((o) => id === picked && (address = o.address.java))
			.catch(() => {});
	});
	async function copy() {
		try {
			await navigator.clipboard.writeText(address);
			toast(t('mc.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
	const shortcuts = $derived<{ tab: string; label: string; art: Bloque }[]>([
		{ tab: 'jugadores', label: t('tab.players'), art: 'diamante' },
		{ tab: 'copias', label: t('tab.backups'), art: 'oro' },
		isMc ? { tab: 'contenido', label: t('mc.nav.contenido'), art: 'esmeralda' } : { tab: 'archivos', label: t('tab.files'), art: 'tronco' }
	]);

	const sum = $derived(summarize(instances.list));
	const tagList = $derived(allTags(instances.list));
	const filtered = $derived(
		sortInstances(
			filterInstances(instances.list, { query, tags, state: stateFilter === 'busy' ? 'all' : stateFilter }).filter(
				(i) => stateFilter !== 'busy' || i.state === 'starting' || i.state === 'stopping'
			)
		)
	);
	const live = $derived(filtered.filter((i) => i.state !== 'stopped'));
	const tiles = $derived(live.length ? live : filtered);
	const rest = $derived(live.length ? filtered.filter((i) => i.state === 'stopped') : []);
	const filtering = $derived(query.trim() !== '' || tags.length > 0 || stateFilter !== 'all');

	function toggleTag(tg: string) {
		tags = tags.includes(tg) ? tags.filter((x) => x !== tg) : [...tags, tg];
	}
	function reset() {
		query = '';
		tags = [];
		stateFilter = 'all';
	}
	const stats = $derived([
		{ key: 'running', n: sum.running, label: t('lib.running', { n: sum.running }) },
		{ key: 'busy', n: sum.busy, label: t('lib.busy', { n: sum.busy }) },
		{ key: 'crashed', n: sum.crashed, label: t('lib.crashed', { n: sum.crashed }) },
		{ key: 'stopped', n: sum.stopped, label: t('lib.stopped', { n: sum.stopped }) }
	] as const);
	const stateOf = { running: 'running', busy: 'starting', crashed: 'crashed', stopped: 'stopped' } as const;
</script>

<svelte:head><title>{t('nav.library')} · Colmena</title></svelte:head>

<!-- Composición de lanzador: paisaje de bloques (Kenney, CC0) a todo el ancho, franja con selector, botón grande y
     dirección, y debajo accesos en tarjetas. -->
<div class="art">
	<img src="/arte/paisaje.webp" alt="" width="918" height="408" />
	<h1>{t('nav.library')}</h1>
</div>

{#if main}
	<div class="playbar">
		<div class="which">
			<span class="thumb"><Cover instance={main} /></span>
			<span class="pickbox">
				<select aria-label={t('nav.library')} value={main.id} onchange={(e) => (picked = e.currentTarget.value)}>
					{#each sortInstances(instances.list) as i (i.id)}<option value={i.id}>{i.name}</option>{/each}
				</select>
				<span class="tpl">{main.template_name}</span>
			</span>
		</div>
		<button type="button" class="btn play" class:primary={!action?.stop} disabled={!can.operate || busy || (!action?.start && !action?.stop)} onclick={toggle}>
			{action?.stop ? t('lib.powerOff') : t('lib.powerOn')}
		</button>
		<div class="now">
			<StateLabel state={main.state} install={main.install.status} />
			{#if address}
				<span class="addr"><span class="mono">{address}</span><button type="button" class="btn sm ghost icon" onclick={copy} aria-label={t('common.copy')} title={t('common.copy')}><Copy size={18} /></button></span>
			{/if}
		</div>
	</div>
	<div class="shortcuts">
		{#each shortcuts as c (c.tab)}
			<a href="/i/{main.id}?tab={c.tab}">
				<span class="pic"><img src={bloqueSrc(c.art)} alt="" width="111" height="128" /></span>
				<span class="cap">{c.label}</span>
			</a>
		{/each}
	</div>
{/if}

<div class="page">
	<div class="head">
		<h2>{t('nav.library')}</h2>
		<div class="seg" role="group" aria-label={t('lib.view')}>
			{#each ['tiles', 'list', 'map'] as const as v}
				<button class="btn sm" class:on={view === v} aria-pressed={view === v} onclick={() => setView(v)}>{t(`lib.view.${v}`)}</button>
			{/each}
		</div>
	</div>
	{#if session.user?.warning}<!-- El texto llega del servidor, ya escrito (en español): se muestra tal cual y se marca su idioma para los lectores de pantalla. --><p class="warn-line" role="status" lang={getLocale() === 'es' ? undefined : 'es'}>{session.user.warning}</p>{/if}

	{#if session.user?.modify_inherited_users?.length}<p class="warn-line" role="status">{t('lib.modifyInherited', { names: session.user.modify_inherited_users.join(', ') })} <a href="/admin?seccion=usuarios">{t('lib.modifyInheritedLink')}</a></p>{/if}

	{#if instances.loaded && instances.list.length}
		<div class="status" role="group" aria-label={t('lib.statusLine')}>
			{#each stats as s (s.key)}
				{#if s.n > 0}
					<button class="chip stat" data-state={stateOf[s.key]} aria-pressed={stateFilter === s.key} onclick={() => (stateFilter = stateFilter === s.key ? 'all' : s.key)}>
						<span class="bar" aria-hidden="true"></span>{s.label}
					</button>
				{/if}
			{/each}
			<span class="mono dim players">{t('lib.players', { n: sum.players })}</span>
		</div>

		<div class="filters">
			<div class="find">
				<MagnifyingGlass size={16} />
				<input class="input" type="search" bind:value={query} placeholder={t('lib.search')} aria-label={t('lib.search')} autocomplete="off" />
			</div>
			{#if tagList.length}
				<div class="tags" role="group" aria-label={t('lib.tags')}>
					{#each tagList as tg (tg)}
						<button class="chip" aria-pressed={tags.includes(tg)} onclick={() => toggleTag(tg)}>{tg}</button>
					{/each}
				</div>
			{/if}
			{#if filtering}<button class="btn sm ghost" onclick={reset}>{t('lib.clear')}</button>{/if}
		</div>
	{/if}

	<div class="body" aria-busy={instances.loading && !instances.loaded}>
		{#if !instances.loaded && !instances.error}
			<div class="skel">
				{#each [0, 1, 2, 3] as i (i)}<div class="skeleton" style="aspect-ratio:16/11"></div>{/each}
			</div>
		{:else if instances.error && !instances.list.length}
			<EmptyState tone="error" title={t('lib.errorTitle')} body={instances.error}>
				<button class="btn" onclick={refreshInstances}>{t('common.retry')}</button>
			</EmptyState>
		{:else if !instances.list.length && can.admin}
			<Welcome />
		{:else if !instances.list.length}
			<EmptyState title={t('lib.emptyTitle')} body={t('lib.emptyBody')}>
				<a class="btn primary" href="/nuevo"><Plus size={16} />{t('nav.new')}</a>
			</EmptyState>
		{:else if !filtered.length}
			<EmptyState title={t('lib.noneTitle')} body={t('lib.noneBody')}>
				<button class="btn" onclick={reset}>{t('lib.clear')}</button>
			</EmptyState>
		{:else if view === 'map'}
			<MapView list={filtered} />
		{:else if view === 'list'}
			<div class="matrix list">
				{#each filtered as i (i.id)}<InstanceRow instance={i} />{/each}
			</div>
		{:else}
			<div class="tiles">
				{#each tiles as i, idx (i.id)}
					<div class="cell rise" style="--i:{Math.min(idx, 8)}" class:feat={idx === 0 && tiles.length >= 3}>
						<InstanceCard instance={i} featured={idx === 0 && tiles.length >= 3} />
					</div>
				{/each}
			</div>
			{#if rest.length}
				<h2 class="sub">{t('lib.restTitle')}</h2>
				<div class="matrix list">
					{#each rest as i (i.id)}<InstanceRow instance={i} />{/each}
				</div>
			{/if}
		{/if}
	</div>
</div>

<style>
	/* El mismo aviso que InstanceNotices. */
	.warn-line {
		margin: 0 0 14px;
		padding: 8px 12px;
		font-size: 13px;
		color: var(--warn-text);
		border: 1px solid color-mix(in srgb, var(--warn-text) 30%, transparent);
		border-radius: var(--r-ctl);
		background: color-mix(in srgb, var(--warn-text) 5%, transparent);
	}
	.art {
		position: relative;
		height: clamp(170px, 34vh, 340px);
		overflow: hidden;
		background: #7fdff7;
	}
	.art img {
		width: 100%;
		height: 100%;
		object-fit: cover;
		object-position: 50% 62%;
	}
	/* Velo superior: el título centrado se lee sobre cualquier parte del paisaje. */
	.art::after {
		content: '';
		position: absolute;
		inset: 0;
		background: linear-gradient(rgb(8 10 9 / 0.75) 0%, transparent 55%);
	}
	.art h1 {
		position: absolute;
		z-index: 1;
		inset: 14px 16px auto;
		text-align: center;
		color: #fff;
		text-shadow: 0 4px 0 rgb(0 0 0 / 0.55);
		text-transform: uppercase;
	}
	.playbar {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
		align-items: center;
		gap: 16px;
		padding: 12px 20px 14px;
		background: var(--head);
		border-top: 3px solid var(--edge);
		border-bottom: 2px solid var(--line-dark);
	}
	.which {
		display: flex;
		align-items: center;
		gap: 12px;
		width: min(100%, 300px);
		padding: 6px 12px;
		border: 2px solid var(--accent-fill);
		background: var(--card);
	}
	.thumb {
		flex: none;
		width: 56px;
		height: 42px;
		border: 2px solid var(--line-dark);
	}
	.pickbox {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.pickbox select {
		width: 100%;
		min-height: 28px;
		border: 0;
		background: var(--card);
		color: var(--text);
		font-weight: 800;
		cursor: pointer;
	}
	.pickbox select:focus-visible {
		outline: 2px solid var(--accent);
	}
	.tpl {
		padding-left: 4px;
		font-size: 12px;
		color: var(--dim);
	}
	/* El botón monta sobre el paisaje, como el de un lanzador. */
	.play {
		position: relative;
		z-index: 1;
		min-width: 280px;
		min-height: 70px;
		margin-top: -34px;
		font-size: 40px;
		letter-spacing: 0.05em;
		text-transform: uppercase;
		border-width: 3px;
	}
	.now {
		justify-self: end;
		display: grid;
		justify-items: end;
		gap: 2px;
		min-width: 0;
	}
	.addr {
		display: flex;
		align-items: center;
		gap: 4px;
		font-size: 14px;
		overflow-wrap: anywhere;
	}
	/* Refero 5b6fe855-d622-4ed8-a989-5062996487dd – IFTTT: «Feature card» (arte arriba, título pesado debajo). */
	.shortcuts {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 20px;
		max-width: 920px;
		margin: 0 auto;
		padding: 24px 24px 0;
	}
	.shortcuts a {
		border: 2px solid var(--edge);
		background: var(--card);
		color: var(--text);
		text-decoration: none;
	}
	.shortcuts a:hover {
		border-color: var(--accent);
		text-decoration: none;
	}
	.pic {
		display: grid;
		place-items: center;
		height: 110px;
		background: var(--well);
	}
	.pic img {
		width: 68px;
		height: auto;
	}
	.cap {
		display: block;
		padding: 10px 12px;
		font-family: var(--display);
		font-size: 23px;
		font-weight: 400;
		text-align: center;
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		margin-bottom: 14px;
	}
	@media (max-width: 760px) {
		.art {
			height: 180px;
		}
		.playbar {
			grid-template-columns: minmax(0, 1fr);
			justify-items: stretch;
			gap: 10px;
			padding: 0 12px 12px;
		}
		.play {
			grid-row: 1;
			width: 100%;
			min-width: 0;
		}
		.which {
			width: 100%;
		}
		.now {
			justify-self: stretch;
			display: flex;
			flex-wrap: wrap;
			justify-content: space-between;
			align-items: center;
		}
		.shortcuts {
			gap: 8px;
			padding: 12px 12px 0;
		}
		.pic {
			height: 70px;
		}
		.pic img {
			width: 44px;
		}
		.cap {
			padding: 8px 4px;
			font-size: 19px;
		}
	}
	.status {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 6px;
		margin-bottom: 14px;
	}
	/* Chip de vidrio (OpenSea 61804dea-d56d-48b8-9e18-e4d14da6bb36) con la barra de estado de Colmena a la izquierda. */
	.stat {
		gap: 8px;
		padding: 0 12px 0 10px;
		font-size: 13px;
	}
	.stat .bar {
		width: 10px;
		height: 10px;
		border-radius: 2px;
		background: var(--state);
	}
	.players {
		margin-left: auto;
		font-size: 13px;
	}
	.filters {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		align-items: center;
		margin-bottom: 18px;
	}
	.find {
		position: relative;
		flex: 0 1 320px;
		min-width: 200px;
		color: var(--dim);
	}
	.find :global(svg) {
		position: absolute;
		left: 14px;
		top: 50%;
		transform: translateY(-50%);
		pointer-events: none;
	}
	.find .input {
		padding-left: 40px;
	}
	.tags {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(280px, 100%), 1fr));
		gap: 18px;
	}
	@media (min-width: 900px) {
		.cell.feat {
			grid-column: span 2;
		}
	}
	.sub {
		margin: 28px 0 10px;
		color: var(--muted);
	}
	.list {
		overflow: hidden;
	}
	.skel {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(280px, 100%), 1fr));
		gap: 14px;
	}
</style>
