<script lang="ts">
	import { onDestroy } from 'svelte';
	import { api } from '#lib/api.ts';
	import { getLocale, t } from '#lib/i18n/index.ts';
	import type { McItem } from '#lib/minecraft/types.ts';

	/** Buscador de objetos de la versión del servidor. El valor es siempre el id; uno escrito a mano (mods) también vale. */
	let { instance, id, value, pick }: { instance: string; id: string; value: string; pick: (v: string) => void } = $props();

	const SHOWN = 40;
	let items = $state<McItem[]>([]);
	let status = $state<'loading' | 'ready' | 'unavailable'>('loading');
	let query = $state('');
	let timer: ReturnType<typeof setTimeout> | undefined;
	let alive = true;

	async function load() {
		try {
			const r = await api.mcItems(instance);
			if (!alive) return;
			status = r.state;
			items = r.items;
		} catch {
			status = 'unavailable';
		}
		if (alive && status === 'loading') timer = setTimeout(load, 2000);
	}
	load();
	onDestroy(() => {
		alive = false;
		clearTimeout(timer);
	});

	const fold = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
	const q = $derived(fold(query.trim()));
	const found = $derived(q ? items.filter((i) => fold(`${i.es} ${i.en} ${i.id}`).includes(q)) : items);
	const manual = $derived(query.trim().toLowerCase());
	const manualOk = $derived(/^([a-z0-9_.-]+:)?[a-z0-9_./-]+$/.test(manual) && !found.some((i) => i.id === manual || i.id === `minecraft:${manual}`));
	const name = (i: McItem) => (getLocale() === 'en' ? i.en : i.es);
	const chosen = $derived(items.find((i) => i.id === value));
	// Al vaciarse el formulario tras ejecutar, se vacía también la búsqueda.
	$effect(() => {
		if (!value) query = '';
	});
</script>

<input {id} class="input" type="search" bind:value={query} placeholder={t('item.search')} autocomplete="off" autocapitalize="off" spellcheck="false" />
{#if value}<p class="hint">{t('item.chosen')}: <strong>{chosen ? name(chosen) : value}</strong> <span class="mono">{value}</span></p>{/if}
{#if status === 'loading'}<p class="hint" role="status">{t('item.loading')}</p>{:else if status === 'unavailable'}<p class="hint">{t('item.unavailable')}</p>{/if}
<ul class="list" role="listbox" aria-labelledby={id}>
	{#if manualOk}
		<li><button type="button" role="option" aria-selected={value === manual} onclick={() => pick(manual)}>{t('item.manual', { id: manual })}</button></li>
	{/if}
	{#each found.slice(0, SHOWN) as i (i.id)}
		<li><button type="button" role="option" aria-selected={value === i.id} onclick={() => pick(i.id)}><span>{name(i)}</span><span class="mono dim">{i.id}</span></button></li>
	{/each}
	{#if found.length > SHOWN}<li class="hint note-li">{t('item.more', { n: found.length - SHOWN })}</li>{/if}
	{#if q && !found.length && !manualOk && status === 'ready'}<li class="hint note-li">{t('item.none')}</li>{/if}
</ul>

<style>
	.list {
		height: 132px;
		overflow-y: auto;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		background: var(--well);
	}
	button {
		display: flex;
		justify-content: space-between;
		gap: 10px;
		width: 100%;
		min-height: 34px;
		padding: 4px 10px;
		border: 0;
		background: transparent;
		text-align: left;
		font-size: 14px;
		cursor: pointer;
	}
	button:hover {
		background: var(--control);
	}
	button[aria-selected='true'] {
		background: var(--tint);
		box-shadow: inset 3px 0 0 var(--accent);
	}
	button .mono {
		font-size: 12px;
		overflow-wrap: anywhere;
	}
	.note-li {
		padding: 6px 10px;
	}
	.hint {
		margin: 0;
	}
</style>
