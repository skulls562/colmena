<script lang="ts">
	// La tienda del editor de perfiles: filas con el icono grande, «Añadir» y arrastre hacia el perfil.
	// Refero 78166eaf-8959-4270-8267-f5c02d6ad1bc (Visual Electric, «Mods»): panel de filas con icono, nombre, autor y dos
	// líneas de descripción, buscador redondeado arriba; reconstruido de la imagen con los tokens de Colmena.
	import Check from 'phosphor-svelte/lib/Check';
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlass';
	import Plus from 'phosphor-svelte/lib/Plus';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { fly } from 'svelte/transition';
	import { prefersReducedMotion } from 'svelte/motion';
	import { api } from '#lib/api.ts';
	import { Cooldown } from '#lib/cooldown.svelte.ts';
	import type { Drag } from '#lib/drag.svelte.ts';
	import { isRateLimited, rateWait } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.ts';
	import { searchLoader } from '#lib/minecraft/compat.ts';
	import { CURSEFORGE_SETTINGS_PATH } from '#lib/minecraft/curseforge.ts';
	import type { ContentHit, ContentSource, ContentSourceId, ModSet, SetItem } from '#lib/minecraft/types.ts';
	import { keyOf } from '#lib/sets.ts';
	import { can, errorMessage } from '#lib/stores.svelte.ts';
	import Bee from '../Bee.svelte';
	import EmptyState from '../EmptyState.svelte';
	import RateLimitNote from '../RateLimitNote.svelte';
	import ModIcon from './ModIcon.svelte';

	let { set, have, full, drag, onadd }: { set: ModSet; have: Set<string>; full: boolean; drag: Drag; onadd: (item: SetItem) => void } = $props();

	const ORDER: ContentSourceId[] = ['curseforge', 'modrinth', 'hangar'];
	let sources = $state<ContentSource[]>([]);
	let source = $state<ContentSourceId>('modrinth');
	let query = $state('');
	let hits = $state<ContentHit[]>([]);
	let total = $state(0);
	let pageNo = $state(1);
	let searching = $state(true);
	let error = $state<string | null>(null);
	let keyMissing = $state(false);
	let limited = $state(false);
	let retryTick = $state(0);
	const wait = new Cooldown(() => {});
	const TYPING_PAUSE_MS = 450;

	const src = $derived(sources.find((s) => s.id === source));

	onMount(() => {
		api.mcContentSources().then(
			(all) => (sources = all.filter((s) => s.kinds?.includes(set.kind) ?? s.id !== 'hangar').sort((a, b) => ORDER.indexOf(a.id) - ORDER.indexOf(b.id))),
			() => {}
		);
	});
	onDestroy(() => wait.stop());

	// Cambiar lo que se busca vuelve a la primera página.
	$effect(() => {
		void query;
		void source;
		untrack(() => (pageNo = 1));
	});

	let seq = 0;
	$effect(() => {
		const q = query;
		const s = source;
		const n = pageNo;
		const { kind, mc_version, software } = untrack(() => set);
		retryTick;
		const mine = ++seq;
		if (wait.left > 0) return;
		const timer = setTimeout(
			async () => {
				searching = true;
				error = null;
				keyMissing = false;
				try {
					const r = await api.mcContentSearch({ source: s, q, kind, mc_version, loader: searchLoader(software), page: n });
					if (mine !== seq) return;
					hits = n > 1 ? [...hits, ...r.hits.filter((h) => !hits.some((x) => x.id === h.id))] : r.hits;
					total = r.total;
					limited = false;
				} catch (e) {
					if (mine !== seq) return;
					hits = [];
					total = 0;
					if ((e as { code?: string }).code === 'key_missing') keyMissing = true;
					else if (isRateLimited(e)) {
						limited = true;
						wait.start(rateWait(e));
					} else error = errorMessage(e);
				} finally {
					if (mine === seq) searching = false;
				}
			},
			untrack(() => (q && n === 1 ? TYPING_PAUSE_MS : 0))
		);
		return () => clearTimeout(timer);
	});

	const asItem = (h: ContentHit): SetItem => ({ source: h.source, id: h.id, slug: '', name: h.name, enabled: true, version_id: '', version: '', icon: h.icon ?? '' });
	const fmt = (n: number) => (n >= 1e6 ? `${(n / 1e6).toFixed(1).replace('.', ',')} M` : n >= 1e3 ? `${Math.round(n / 1e3)} k` : String(n));
	const move = $derived(prefersReducedMotion.current ? 0 : 10);
</script>

<div class="store" data-drop="store">
	<div class="seg" role="group" aria-label={t('sets.sources')}>
		{#each sources.length ? sources : [{ id: 'modrinth' as const, name: 'Modrinth' }] as s (s.id)}
			<button type="button" class="btn sm" class:on={source === s.id} aria-pressed={source === s.id} onclick={() => (source = s.id)}>{s.name}</button>
		{/each}
	</div>
	<div class="sbox">
		<MagnifyingGlass size={18} />
		<input class="input" type="search" bind:value={query} aria-label={t('mc.ct.search')} placeholder={set.kind === 'plugin' ? t('mc.ct.searchPluginPh') : t('mc.ct.searchModPh')} autocomplete="off" />
	</div>
	<p class="hint">{t('sets.dragHint')}</p>

	{#if keyMissing || (src?.needs_key && !src.key_set)}
		<div class="note warn" role="status"><strong>{t('mc.ct.cfTitle')}</strong> {t('mc.ct.cfBody')} {#if can.machine}<a href={CURSEFORGE_SETTINGS_PATH}>{t('mc.ct.cfAdd')}</a>{:else}{t('mc.ct.cfAskAdmin')}{/if}</div>
	{:else if limited}
		<RateLimitNote left={wait.left} total={wait.total} onretry={() => ((limited = false), retryTick++)} />
	{:else if error}
		<EmptyState tone="error" title={t('mc.ct.searchError')} body={error}><button class="btn" onclick={() => retryTick++}>{t('common.retry')}</button></EmptyState>
	{:else if searching && !hits.length}
		<div class="wait" role="status"><Bee mode="fly" scale={3} variant="striped" /><span>{t('common.loading')}</span></div>
	{:else if !hits.length}
		<div class="wait"><Bee mode="rest" scale={3} variant="bumble" /><strong>{t('mc.ct.noResults')}</strong></div>
	{:else}
		<ul aria-busy={searching}>
			{#each hits as h, n (`${h.source}:${h.id}`)}
				{@const item = asItem(h)}
				{@const inside = have.has(keyOf(item))}
				<li class:inside in:fly={{ y: move, duration: 180, delay: Math.min(n % 20, 8) * 25 }} onpointerdown={(e) => !inside && !full && drag.start(e, 'store', item)}>
					<span class="grab" data-drag={inside || full ? undefined : ''}><ModIcon src={item.icon} size={56} /></span>
					<div class="txt">
						<h3>{h.name}</h3>
						<p class="dim small">{t('mc.ct.by', { author: h.author })} · <span class="mono">{fmt(h.downloads)}</span> {t('mc.ct.downloads')}</p>
						<p class="sum">{h.summary}</p>
					</div>
					{#if inside}
						<span class="have"><Check size={16} weight="bold" />{t('sets.added')}</span>
					{:else}
						<button type="button" class="btn sm primary add" disabled={full} aria-label={t('sets.addName', { name: h.name })} onclick={() => onadd(item)}><Plus size={16} />{t('sets.add')}</button>
					{/if}
				</li>
			{/each}
		</ul>
		{#if hits.length < total}
			<button type="button" class="btn" disabled={searching} onclick={() => pageNo++}>{t('sets.more')}</button>
		{/if}
	{/if}
</div>

<style>
	.store {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-content: start;
		gap: 10px;
		min-width: 0;
	}
	.seg {
		justify-self: start;
	}
	.sbox {
		position: relative;
		display: grid;
	}
	.sbox :global(svg) {
		position: absolute;
		left: 14px;
		top: 50%;
		transform: translateY(-50%);
		color: var(--dim);
	}
	.sbox .input {
		min-height: 48px;
		padding-left: 42px;
		border-radius: 24px;
	}
	.wait {
		display: grid;
		justify-items: center;
		gap: 8px;
		padding: 40px 12px;
		color: var(--muted);
	}
	li {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto;
		align-items: center;
		gap: 14px;
		padding: 12px 8px;
		border-bottom: 1px solid var(--rule);
		cursor: grab;
		transition: background-color var(--t);
	}
	li:hover {
		background: var(--card);
	}
	li.inside {
		cursor: default;
	}
	li.inside .txt,
	li.inside .grab {
		opacity: 0.55;
	}
	.grab {
		display: block;
		transition: transform 0.15s ease-out;
	}
	.grab[data-drag] {
		touch-action: none;
	}
	li:hover .grab[data-drag] {
		transform: rotate(-4deg) scale(1.08);
	}
	h3 {
		overflow-wrap: anywhere;
	}
	.small {
		font-size: 12.5px;
	}
	.sum {
		display: -webkit-box;
		overflow: hidden;
		-webkit-box-orient: vertical;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		font-size: 13.5px;
		color: var(--muted);
	}
	.have {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		font-size: 13px;
		color: var(--ok-text);
	}
	@media (max-width: 480px) {
		li {
			grid-template-columns: auto minmax(0, 1fr);
		}
		.add,
		.have {
			grid-column: 2;
			justify-self: start;
		}
	}
</style>
