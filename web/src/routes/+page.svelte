<script lang="ts">
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlass';
	import Plus from 'phosphor-svelte/lib/Plus';
	import { onMount } from 'svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import InstanceCard from '#lib/components/InstanceCard.svelte';
	import InstanceRow from '#lib/components/InstanceRow.svelte';
	import MapView from '#lib/components/MapView.svelte';
	import Welcome from '#lib/components/Welcome.svelte';
	import { allTags, filterInstances, sortInstances, summarize } from '#lib/filters.ts';
	import { getLocale, t } from '#lib/i18n/index.ts';
	import { can, instances, refreshInstances, session } from '#lib/stores.svelte.ts';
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

<div class="page">
	<div class="head">
		<h1>{t('nav.library')}</h1>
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
		border: 1px solid rgba(232, 153, 111, 0.3);
		border-radius: var(--r-ctl);
		background: rgba(232, 153, 111, 0.05);
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		flex-wrap: wrap;
		margin-bottom: 14px;
	}
	.seg {
		display: flex;
	}
	.seg .btn {
		background: transparent;
		color: var(--muted);
		border-radius: 0;
		min-height: var(--ctl-h);
	}
	.seg .btn:first-child {
		border-radius: var(--r-ctl) 0 0 var(--r-ctl);
	}
	.seg .btn:last-child {
		border-radius: 0 var(--r-ctl) var(--r-ctl) 0;
	}
	.seg .btn.on {
		background: var(--control);
		color: var(--text);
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
		width: 3px;
		height: 14px;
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
		left: 11px;
		top: 50%;
		transform: translateY(-50%);
		pointer-events: none;
	}
	.find .input {
		padding-left: 34px;
	}
	.tags {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(270px, 1fr));
		gap: 14px;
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
		grid-template-columns: repeat(auto-fill, minmax(270px, 1fr));
		gap: 14px;
	}
</style>
