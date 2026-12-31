<script lang="ts">
	import HardDrives from 'phosphor-svelte/lib/HardDrives';
	import Plus from 'phosphor-svelte/lib/Plus';
	import Block from '#lib/components/Block.svelte';
	import type { Icono } from '#lib/iconos.ts';
	import CloudNotice from '#lib/components/CloudNotice.svelte';
	import Hero from '#lib/hero/Hero.svelte';
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlass';
	import { onMount } from 'svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import InstanceCard from '#lib/components/InstanceCard.svelte';
	import InstanceRow from '#lib/components/InstanceRow.svelte';
	import MapView from '#lib/components/MapView.svelte';
	import SharesReview from '#lib/components/SharesReview.svelte';
	import Cover from '#lib/components/Cover.svelte';
	import ConfirmDialog from '#lib/components/ConfirmDialog.svelte';
	import Playbar from '#lib/components/Playbar.svelte';
	import PhoneGuide from '#lib/components/PhoneGuide.svelte';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { actionsFor, allTags, filterInstances, sortInstances, summarize } from '#lib/filters.ts';
	import { getLocale, t, type MessageKey } from '#lib/i18n/index.ts';
	import { can, instances, refreshInstances, runAction, session } from '#lib/stores.svelte.ts';
	import type { Instance, InstanceAction, InstanceState } from '#lib/types.ts';

	type View = 'tiles' | 'list' | 'map';
	let view = $state<View>('list');
	let showTags = $state(false);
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
	let confirm = $state<{ id: string; action: InstanceAction; open: boolean; n: number }>({ id: '', action: 'kill', open: false, n: 0 });
	// Forzar pide confirmación siempre; apagar, dormir y reiniciar, solo si hay gente dentro.
	function ask(i: Instance, x: InstanceAction) {
		if (x === 'kill' || (x !== 'start' && i.players > 0)) confirm = { id: i.id, action: x, open: true, n: i.players };
		else runAction(i.id, x);
	}
	// Jugadores, Copias y Archivos son de todos los servidores; el contenido, del que está elegido.
	const shortcuts = $derived<{ href: string; label: string; art: Icono }[]>([
		{ href: '/jugadores', label: t('tab.players'), art: 'cabeza' },
		{ href: '/copias', label: t('tab.backups'), art: 'cofre' },
		{ href: '/archivos', label: t('tab.files'), art: 'libro' },
		...(isMc && main ? [{ href: `/i/${main.id}?tab=contenido`, label: t('mc.nav.contenido'), art: 'mesa' as const }] : [])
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
	const filtering = $derived(query.trim() !== '' || tags.length > 0 || stateFilter !== 'all');

	function toggleTag(tg: string) {
		tags = tags.includes(tg) ? tags.filter((x) => x !== tg) : [...tags, tg];
	}
	function reset() {
		query = '';
		tags = [];
		stateFilter = 'all';
	}
	const states = $derived(
		([
			['running', t('lib.running', { n: sum.running }), sum.running],
			['busy', t('lib.busy', { n: sum.busy }), sum.busy],
			['crashed', t('lib.crashed', { n: sum.crashed }), sum.crashed],
			['stopped', t('lib.stopped', { n: sum.stopped }), sum.stopped]
		] as const).filter(([key, , n]) => n > 0 || stateFilter === key)
	);
</script>

<svelte:head><title>{t('nav.library')} · Colmena</title></svelte:head>

<!-- Composición de lanzador: escena de portada a todo el ancho, franja con selector, botón grande y
     dirección, y debajo accesos en tarjetas. -->
<Hero />

{#if main}
	<Playbar instance={main} stop={!!action?.stop} disabled={!can.act(main, 'power') || busy || (!action?.start && !action?.stop)} ontoggle={() => ask(main, action?.stop ? 'stop' : 'start')} onaction={(x) => ask(main, x)} {busy}>
		<div class="which">
			<span class="thumb"><Cover instance={main} /></span>
			<span class="pickbox">
				<select aria-label={t('nav.library')} value={main.id} onchange={(e) => (picked = e.currentTarget.value)}>
					{#each sortInstances(instances.list) as i (i.id)}<option value={i.id}>{i.name}</option>{/each}
				</select>
				<span class="tpl">{main.template_name}</span>
			</span>
		</div>
	</Playbar>
	<div class="shortcuts" class:four={shortcuts.length > 3} style="--cols:{shortcuts.length}">
		{#each shortcuts as c (c.href)}
			<a href={c.href}>
				<span class="pic" aria-hidden="true"><Block name={c.art} width={80} /></span>
				<span class="cap">{c.label}</span>
			</a>
		{/each}
	</div>
{/if}

<ConfirmDialog
	bind:open={confirm.open}
	title={t(`confirm.${confirm.action}.title` as MessageKey)}
	body={t(`confirm.${confirm.action}` as MessageKey, { n: confirm.n })}
	confirmLabel={t(`action.${confirm.action}` as MessageKey)}
	onconfirm={async () => void (await runAction(confirm.id, confirm.action))}
/>

<div class="page library">
	<div class="head">
		<h2>{t('nav.library')}</h2>
		{#if instances.loaded && instances.list.length}<span class="dim mono">{t('lib.players', { n: sum.players })}</span>{/if}
	</div>

	{#if session.user?.warning}
		<div class="notices" role="status">
			<!-- El texto llega del servidor, ya escrito (en español): se muestra tal cual y se marca su idioma para los lectores de pantalla. -->
			<p lang={getLocale() === 'es' ? undefined : 'es'}>{session.user.warning}</p>
		</div>
	{/if}
	{#if session.user?.review_shares || session.user?.review_accounts?.length}<SharesReview />{/if}
	{#if session.status === 'authed'}<CloudNotice />{/if}

	{#if instances.loaded && instances.list.length}
		<div class="toolbar">
			<div class="find">
				<MagnifyingGlass size={16} />
				<input class="input" type="search" bind:value={query} placeholder={t('lib.search')} aria-label={t('lib.search')} autocomplete="off" />
			</div>
			<select class="input state" bind:value={stateFilter} aria-label={t('lib.statusLine')}>
				<option value="all">{t('lib.allStates')}</option>
				{#each states as [key, label] (key)}<option value={key}>{label}</option>{/each}
			</select>
			{#if tagList.length}
				<button type="button" class="btn sm" aria-expanded={showTags} aria-controls="tags" onclick={() => (showTags = !showTags)}>{t('lib.tagsShort')}{tags.length ? ` (${tags.length})` : ''}</button>
			{/if}
			{#if filtering}<button type="button" class="btn sm ghost" onclick={reset}>{t('lib.clear')}</button>{/if}
			<div class="seg" role="group" aria-label={t('lib.view')}>
				{#each ['tiles', 'list', 'map'] as const as v}
					<button class="btn sm" class:on={view === v} aria-pressed={view === v} onclick={() => setView(v)}>{t(`lib.view.${v}`)}</button>
				{/each}
			</div>
			<PhoneGuide server={(isMc ? main : instances.list.find((i) => i.template === MC_TEMPLATE))?.id ?? ''} />
			{#if showTags && tagList.length}
				<div class="tags" id="tags" role="group" aria-label={t('lib.tags')}>
					{#each tagList as tg (tg)}
						<button class="chip" aria-pressed={tags.includes(tg)} onclick={() => toggleTag(tg)}>{tg}</button>
					{/each}
				</div>
			{/if}
		</div>
	{/if}

	<div class="body" aria-busy={instances.loading && !instances.loaded}>
		{#if !instances.loaded && !instances.error}
			<div class="skel">
				{#each [0, 1, 2] as i (i)}<div class="skeleton" style="height:84px"></div>{/each}
			</div>
		{:else if instances.error && !instances.list.length}
			<EmptyState tone="error" title={t('lib.errorTitle')} body={instances.error}>
				<button class="btn" onclick={refreshInstances}>{t('common.retry')}</button>
			</EmptyState>
		{:else if !instances.list.length}
			<EmptyState icon={HardDrives} title={t('lib.emptyTitle')} body={t('lib.emptyBody')}>
				<a class="btn primary" href="/nuevo"><Plus size={16} />{t('nav.new')}</a>
				<a class="btn" href="/cuenta?conectar=drive">{t('sync.emptyLib')}</a>
				<PhoneGuide />
			</EmptyState>
		{:else if !filtered.length}
			<EmptyState title={t('lib.noneTitle')} body={t('lib.noneBody')}>
				<button class="btn" onclick={reset}>{t('lib.clear')}</button>
			</EmptyState>
		{:else if view === 'map'}
			<MapView list={filtered} />
		{:else if view === 'list'}
			<div class="matrix">
				{#each filtered as i (i.id)}<InstanceRow instance={i} onaction={ask} />{/each}
			</div>
		{:else}
			<div class="tiles">
				{#each filtered as i, idx (i.id)}
					<div class="rise" style="--i:{Math.min(idx, 8)}"><InstanceCard instance={i} onaction={ask} /></div>
				{/each}
			</div>
		{/if}
	</div>
</div>

<style>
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
		text-overflow: ellipsis;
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
	/* Refero 5b6fe855-d622-4ed8-a989-5062996487dd – IFTTT: «Feature card» (arte arriba, título pesado debajo). */
	.shortcuts {
		display: grid;
		grid-template-columns: repeat(var(--cols), minmax(0, 1fr));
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
	.pic :global(canvas) {
		width: 68px;
	}
	.cap {
		display: block;
		padding: 10px 12px;
		font-family: var(--display);
		font-size: 23px;
		font-weight: 400;
		text-align: center;
	}
	@media (max-width: 760px) {
		.which {
			width: 100%;
		}
		.shortcuts {
			gap: 8px;
			padding: 12px 12px 0;
		}
		.pic {
			height: 70px;
		}
		.pic :global(canvas) {
			width: 44px;
		}
		.shortcuts.four {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
		.cap {
			padding: 8px 4px;
			font-size: 19px;
		}
	}
	/* La biblioteca: una columna del ancho de las tarjetas y una sola barra de controles que se reparte sin solaparse. */
	.library {
		max-width: 968px;
		container: library / inline-size;
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: 4px 12px;
		margin-bottom: 10px;
		font-size: 13px;
	}
	.notices {
		display: grid;
		gap: 4px;
		margin-bottom: 10px;
		padding: 8px 12px;
		font-size: 13px;
		color: var(--warn-text);
		border: 1px solid color-mix(in srgb, var(--warn-text) 30%, transparent);
		border-radius: var(--r-ctl);
		background: color-mix(in srgb, var(--warn-text) 5%, transparent);
	}
	.toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
		margin-bottom: 12px;
		padding: 10px;
		background: var(--head);
		border: 2px solid var(--line-dark);
		border-radius: var(--r-card);
	}
	.find {
		position: relative;
		/* Con menos, el texto de ayuda del buscador sale cortado: antes de eso baja de línea. */
		flex: 1 1 220px;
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
		width: 100%;
		padding-left: 40px;
	}
	.state {
		width: auto;
		flex: 0 1 auto;
	}
	.tags {
		display: flex;
		flex-basis: 100%;
		flex-wrap: wrap;
		gap: 6px;
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(340px, 100%), 1fr));
		gap: 16px;
	}
	.skel {
		display: grid;
		gap: 8px;
	}
</style>
