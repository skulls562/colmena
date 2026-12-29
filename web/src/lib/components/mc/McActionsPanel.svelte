<script lang="ts">
	import ArrowDown from 'phosphor-svelte/lib/ArrowDown';
	import ArrowUp from 'phosphor-svelte/lib/ArrowUp';
	import CaretDown from 'phosphor-svelte/lib/CaretDown';
	import Eye from 'phosphor-svelte/lib/Eye';
	import EyeSlash from 'phosphor-svelte/lib/EyeSlash';
	import PushPin from 'phosphor-svelte/lib/PushPin';
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { GROUPS, layout, move, togglePin, toggleHidden } from '#lib/minecraft/actions.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import type { McActionDef, McActionGroup, McActionPrefs, McPlayers } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ActionForm from './ActionForm.svelte';

	/** El panel de acciones de la consola: el catálogo REAL del servidor, con cuándo se puede cada una y su orden guardado. */
	let { inst }: { inst: Instance } = $props();

	let actions = $state<McActionDef[] | null>(null);
	let prefs = $state<McActionPrefs>({ order: [], pinned: [], hidden: [] });
	let players = $state<McPlayers | null>(null);
	let soon = $state(false);
	let error = $state<string | null>(null);
	let group = $state<McActionGroup>('players');
	let open = $state<string | null>(null);
	let editing = $state(false);

	async function load() {
		try {
			const r = await api.mcActions(inst.id);
			actions = r.actions;
			prefs = r.prefs;
			error = null;
		} catch (e) {
			if (isSoon(e)) soon = true;
			else error = errorMessage(e);
		}
	}
	async function loadPlayers() {
		try {
			players = await api.mcPlayers(inst.id);
		} catch {
			players = null;
		}
	}
	onMount(() => {
		if (can.sees(inst, 'players')) loadPlayers();
	});
	// El catálogo dice qué se puede según el estado del servidor: se vuelve a pedir cuando cambia.
	$effect(() => {
		inst.state;
		load();
	});

	const view = $derived(actions ? layout(actions, prefs, group) : { pinned: [], rest: [], hidden: [] });
	const pinnedAll = $derived(actions ? layout(actions, prefs).pinned : []);
	const rows = $derived(editing ? [...view.pinned, ...view.rest] : view.rest);
	// Si todas las de la lista fallan por lo mismo (servidor apagado), se dice una vez y no en cada fila.
	const shown = $derived([...pinnedAll, ...view.rest]);
	const common = $derived.by(() => {
		const why = new Set(shown.map((a) => (a.available ? '' : (a.why_not ?? '?'))));
		return why.size === 1 && !why.has('') ? [...why][0] : '';
	});

	async function save(next: McActionPrefs) {
		const before = prefs;
		prefs = next;
		try {
			prefs = await api.mcActionPrefs(inst.id, next);
		} catch (e) {
			prefs = before;
			toast(errorMessage(e), 'error');
		}
	}
	const toggle = (id: string) => (open = open === id ? null : id);
	const glabel = (g: McActionGroup) => t(`mc.group.${g}` as MessageKey);
	const groupCount = (g: McActionGroup) => (actions ?? []).filter((a) => a.group === g && !prefs.hidden.includes(a.id)).length;
	const visibleGroups = $derived(GROUPS.filter((g) => groupCount(g) > 0 || (actions ?? []).some((a) => a.group === g && prefs.hidden.includes(a.id))));
</script>

{#snippet row(a: McActionDef, pinned: boolean)}
	<li class="act" class:off={!a.available} data-id={a.id}>
		{#if editing}
			<div class="ahead edit">
				<span class="albl"><strong>{a.title}</strong></span>
				<span class="tools">
					<button class="btn sm icon ghost" onclick={() => save(move(prefs, actions ?? [], a.id, -1))} aria-label={t('mc.act.up', { name: a.title })} title={t('mc.act.upShort')}><ArrowUp size={16} /></button>
					<button class="btn sm icon ghost" onclick={() => save(move(prefs, actions ?? [], a.id, 1))} aria-label={t('mc.act.down', { name: a.title })} title={t('mc.act.downShort')}><ArrowDown size={16} /></button>
					<button class="btn sm icon ghost" aria-pressed={pinned} onclick={() => save(togglePin(prefs, a.id))} aria-label={pinned ? t('mc.act.unpin', { name: a.title }) : t('mc.act.pin', { name: a.title })} title={pinned ? t('mc.act.unpinShort') : t('mc.act.pinShort')}><PushPin size={16} weight={pinned ? 'fill' : 'regular'} /></button>
					<button class="btn sm icon ghost" onclick={() => save(toggleHidden(prefs, a.id))} aria-label={t('mc.act.hide', { name: a.title })} title={t('mc.act.hideShort')}><EyeSlash size={16} /></button>
				</span>
			</div>
		{:else}
			<button class="ahead tog" aria-expanded={open === a.id} aria-controls="mcact-{a.id}" onclick={() => toggle(a.id)}>
				<span class="albl">
					<strong>{a.title}</strong>
					{#if !a.available && !common}<span class="small dim">{a.why_not}</span>{:else if a.danger}<span class="warnt">{t('mc.console.askFirst')}</span>{/if}
				</span>
				<span class="tail">
					{#if a.admin_only}<span class="tagc">{t('mc.act.adminTag')}</span>{/if}
					<CaretDown size={16} class="car" />
				</span>
			</button>
			{#if open === a.id}
				<div class="body" id="mcact-{a.id}"><ActionForm {inst} action={a} {players} compact ran={() => { load(); if (can.sees(inst, 'players')) loadPlayers(); }} /></div>
			{/if}
		{/if}
	</li>
{/snippet}

<aside class="acts" aria-label={t('mc.console.actions')}>
	{#if soon}
		<p class="note">{t('mc.console.actionsSoon')}</p>
	{:else if error && !actions}
		<p class="err" role="alert">{error}</p>
		<button class="btn sm" onclick={load}>{t('common.retry')}</button>
	{:else if !actions}
		<div class="skeleton" style="height:220px"></div>
	{:else}
		{#if pinnedAll.length && !editing}
			<section aria-label={t('mc.act.pinned')}>
				<h3>{t('mc.act.pinned')}</h3>
				<ul class="list">{#each pinnedAll as a (a.id)}{@render row(a, true)}{/each}</ul>
			</section>
		{/if}

		<div class="gbar">
			<div class="ghead">
				<h3>{t('mc.console.actions')}</h3>
				{#if can.act(inst, 'players')}
					<button class="btn sm ghost" aria-pressed={editing} onclick={() => { editing = !editing; open = null; }}>{editing ? t('mc.act.done') : t('mc.act.arrange')}</button>
				{/if}
			</div>
			<div class="seg full" role="tablist" aria-label={t('mc.console.groups')}>
				{#each visibleGroups as g (g)}
					<button class="btn sm" class:on={group === g} role="tab" aria-selected={group === g} onclick={() => { group = g; open = null; }}>{glabel(g)}</button>
				{/each}
			</div>
		</div>

		{#if editing}<p class="hint">{t('mc.act.arrangeHelp')}</p>{/if}
		{#if common && !editing}<p class="note">{common}</p>{/if}
		{#if !can.act(inst, 'view')}<p class="note">{t('console.viewerOnly')}</p>{/if}

		{#if rows.length || (editing && view.pinned.length)}
			<ul class="list">
				{#if editing}{#each view.pinned as a (a.id)}{@render row(a, true)}{/each}{/if}
				{#each view.rest as a (a.id)}{@render row(a, false)}{/each}
			</ul>
		{:else if !view.hidden.length}
			<p class="muted small">{t('mc.act.none')}</p>
		{/if}

		{#if view.hidden.length}
			<details class="hid">
				<summary>{t('mc.act.hidden', { n: view.hidden.length })}</summary>
				<ul class="list">
					{#each view.hidden as a (a.id)}
						<li class="act"><div class="ahead edit"><span class="albl"><strong>{a.title}</strong></span>{#if can.act(inst, 'players')}<button class="btn sm" onclick={() => save(toggleHidden(prefs, a.id))}><Eye size={16} />{t('mc.act.show')}</button>{/if}</div></li>
					{/each}
				</ul>
			</details>
		{/if}
	{/if}
</aside>

<style>
	.acts {
		display: grid;
		gap: 12px;
		min-width: 0;
		align-content: start;
	}
	h3 {
		font-size: 13px;
		font-weight: 500;
		color: var(--muted);
		margin: 0 0 6px;
	}
	.gbar {
		display: grid;
		gap: 8px;
		justify-items: stretch;
	}
	.seg.full {
		display: grid;
		grid-auto-flow: column;
		grid-auto-columns: 1fr;
	}
	.ghead {
		display: flex;
		justify-content: space-between;
		align-items: center;
	}
	.ghead h3 {
		margin: 0;
	}
	.list {
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.act {
		border-bottom: 1px solid var(--rule);
	}
	.act:last-child {
		border-bottom: 0;
	}
	.ahead {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 8px;
		width: 100%;
		min-height: 52px;
		padding: 8px 14px;
		font-size: 14px;
		border: 0;
		background: none;
		color: var(--text);
		text-align: left;
	}
	.ahead.tog {
		cursor: pointer;
		transition: background var(--t);
	}
	.ahead.tog:hover {
		background: color-mix(in srgb, var(--text) 2.5%, transparent);
	}
	.act.off .albl strong {
		color: var(--muted);
		font-weight: 400;
	}
	.albl {
		display: grid;
		gap: 1px;
		min-width: 0;
	}
	.albl strong {
		font-weight: 500;
	}
	.small {
		font-size: 12px;
		line-height: 1.3;
	}
	.warnt {
		font-size: 12px;
		line-height: 1.2;
		color: var(--warn-text);
	}
	.tail {
		display: flex;
		align-items: center;
		gap: 8px;
		color: var(--dim);
	}
	.tail :global(.car) {
		transition: transform var(--t);
	}
	.tog[aria-expanded='true'] .tail :global(.car) {
		transform: rotate(180deg);
	}
	.tagc {
		font-size: 11px;
		padding: 0 6px;
		border: 1px solid var(--rule);
		border-radius: 9px;
		color: var(--muted);
	}
	.body {
		padding: 2px 14px 14px;
	}
	.tools {
		display: flex;
		gap: 0;
		flex: none;
	}
	.hid summary {
		cursor: pointer;
		min-height: var(--ctl-h);
		display: flex;
		align-items: center;
		font-size: 13px;
		color: var(--muted);
	}
	.hid .list {
		margin-top: 6px;
	}
</style>
