<script lang="ts">
	// Editor de un perfil: la tienda a un lado, el perfil al otro. Cada cambio se ve al momento y se guarda en cola.
	import ArrowLeft from 'phosphor-svelte/lib/ArrowLeft';
	import DownloadSimple from 'phosphor-svelte/lib/DownloadSimple';
	import PencilSimple from 'phosphor-svelte/lib/PencilSimple';
	import RocketLaunch from 'phosphor-svelte/lib/RocketLaunch';
	import Trash from 'phosphor-svelte/lib/Trash';
	import { onDestroy } from 'svelte';
	import { fly } from 'svelte/transition';
	import { prefersReducedMotion } from 'svelte/motion';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import Bee from '#lib/components/Bee.svelte';
	import ConfirmDialog from '#lib/components/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import ApplyDialog from '#lib/components/sets/ApplyDialog.svelte';
	import ModIcon from '#lib/components/sets/ModIcon.svelte';
	import ProfilePane from '#lib/components/sets/ProfilePane.svelte';
	import StorePane from '#lib/components/sets/StorePane.svelte';
	import { Drag } from '#lib/drag.svelte.ts';
	import { t, tContentReason } from '#lib/i18n/index.ts';
	import type { ModSet, SetItem } from '#lib/minecraft/types.ts';
	import { insertAt, keyOf, moveTo, Saver, toInput, without } from '#lib/sets.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';

	const MAX_ITEMS = 300;
	const id = $derived(page.params.id ?? '');
	let set = $state<ModSet | null>(null);
	let items = $state<SetItem[]>([]);
	/** Lo añadido que el servidor todavía no ha confirmado: su abeja revolotea al lado. */
	let pending = $state(new Set<string>());
	let loadError = $state('');
	let saving = $state(false);
	let saver: Saver<SetItem[], ModSet> | undefined;

	function adopt(s: ModSet) {
		set = s;
		items = s.items;
		pending = new Set();
		saving = false;
		saver = new Saver<SetItem[], ModSet>(
			s.rev,
			(list, rev) => api.mcSetPatch(s.id, { rev, items: list.map(toInput) }),
			(saved) => {
				if (saved.id !== id) return;
				set = saved;
				items = saved.items;
				pending = new Set();
				saving = false;
			},
			(e) => {
				toast(tContentReason(errorMessage(e)), 'error');
				void load(s.id);
			}
		);
	}
	async function load(wanted: string) {
		loadError = '';
		try {
			const s = await api.mcSet(wanted);
			if (wanted === id) adopt(s);
		} catch (e) {
			loadError = errorMessage(e);
		}
	}
	$effect(() => {
		if (id) void load(id);
	});

	function change(next: SetItem[]) {
		if (next === items) return;
		items = next;
		saving = true;
		saver?.push(next);
	}
	function add(item: SetItem, index = items.length) {
		if (items.length >= MAX_ITEMS) return toast(t('sets.full', { max: MAX_ITEMS }), 'error');
		const next = insertAt(items, item, index);
		if (next !== items) pending = new Set(pending).add(keyOf(item));
		change(next);
	}

	const drag = new Drag((outcome, item, index) => {
		if (outcome === 'add') add(item, index);
		else change(outcome === 'move' ? moveTo(items, keyOf(item), index) : without(items, keyOf(item)));
	});
	onDestroy(() => drag.cancel());
	const have = $derived(new Set(items.map(keyOf)));
	const ghost = $derived(drag.current);
	const ms = $derived(prefersReducedMotion.current ? 0 : 200);

	/** En estrechas solo se ve una columna; al arrastrar aparece abajo dónde soltar. */
	let pane = $state<'store' | 'profile'>('store');
	let applying = $state(false);
	let removing = $state(false);
	let renaming = $state(false);
	let newName = $state('');

	async function rename(e: SubmitEvent) {
		e.preventDefault();
		if (!set) return;
		try {
			adopt(await api.mcSetPatch(set.id, { rev: set.rev, name: newName }));
			renaming = false;
		} catch (err) {
			toast(errorMessage(err), 'error');
		}
	}
	async function destroy() {
		try {
			await api.mcSetDelete(id);
			toast(t('sets.deleted'));
			await goto('/perfiles');
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
</script>

<svelte:head><title>{set?.name ?? t('tab.profiles')} · Colmena</title></svelte:head>

<div class="page editor" class:dragging={!!ghost}>
	<a class="arrow-link back" href="/perfiles"><ArrowLeft size={16} />{t('sets.back')}</a>
	{#if loadError}
		<EmptyState tone="error" title={t('sets.listError')} body={loadError}><button class="btn" onclick={() => load(id)}>{t('common.retry')}</button></EmptyState>
	{:else if !set || set.id !== id}
		<div class="skeleton" style="height:240px" aria-busy="true"></div>
	{:else}
		<header>
			<div class="title">
				{#if renaming}
					<form onsubmit={rename}>
						<!-- svelte-ignore a11y_autofocus -->
						<input class="input" bind:value={newName} maxlength="60" required aria-label={t('sets.name')} autofocus onkeydown={(e) => e.key === 'Escape' && (renaming = false)} />
						<button type="submit" class="btn primary" disabled={!newName.trim()}>{t('common.save')}</button>
						<button type="button" class="btn ghost" onclick={() => (renaming = false)}>{t('common.cancel')}</button>
					</form>
				{:else}
					<h1>{set.name}</h1>
				{/if}
				<p class="muted mono">{set.software} {set.mc_version}</p>
			</div>
			<div class="acts">
				<button type="button" class="btn ghost" disabled={saving} onclick={() => ((newName = set!.name), (renaming = true))}><PencilSimple size={18} />{t('sets.rename')}</button>
				{#if saving}
					<button type="button" class="btn ghost" disabled><DownloadSimple size={18} />{t('sets.export')}</button>
				{:else}
					<a class="btn ghost" href="/api/minecraft/sets/{encodeURIComponent(set.id)}/export" download><DownloadSimple size={18} />{t('sets.export')}</a>
				{/if}
				<button type="button" class="btn ghost danger" onclick={() => (removing = true)}><Trash size={18} />{t('sets.delete')}</button>
				<button type="button" class="btn primary" disabled={saving || !items.length} onclick={() => (applying = true)}><RocketLaunch size={18} />{t('sets.apply')}</button>
			</div>
		</header>

		<div class="seg tabs2" role="group" aria-label={set.name}>
			<button type="button" class="btn" class:on={pane === 'store'} aria-pressed={pane === 'store'} onclick={() => (pane = 'store')}>{t('sets.tabStore')}</button>
			<button type="button" class="btn" class:on={pane === 'profile'} aria-pressed={pane === 'profile'} onclick={() => (pane = 'profile')}>{t('sets.tabProfile')} <span class="mono">{items.length}</span></button>
		</div>

		<div class="cols" data-pane={pane}>
			<section class="left" aria-label={t('sets.tabStore')}>
				<h2>{t('sets.tabStore')}</h2>
				<StorePane {set} {have} full={items.length >= MAX_ITEMS} {drag} onadd={add} />
			</section>
			<section class="right" class:over={ghost?.zone === 'profile'} aria-label={t('sets.tabProfile')} data-drop="profile">
				<div class="band">
					<h2>{t('sets.tabProfile')}</h2>
					<span class="mono">{items.length}</span>
					{#if saving}<span class="save" role="status">{t('sets.saving')}</span>{/if}
				</div>
				<div class="body" data-scroll>
					<ProfilePane {items} {pending} {drag} onchange={change} />
				</div>
			</section>
		</div>
	{/if}
</div>

{#if ghost}
	<div class="dock" data-drop={ghost.from === 'store' ? 'profile' : 'store'} class:hot={ghost.zone === (ghost.from === 'store' ? 'profile' : 'store')} transition:fly={{ y: ms ? 60 : 0, duration: ms }}>
		<Bee mode="rest" />
		<strong>{t(ghost.from === 'store' ? 'sets.dropAdd' : 'sets.dropRemove')}</strong>
	</div>
	<div class="flying" style:translate={`${ghost.x}px ${ghost.y}px`} aria-hidden="true">
		<span class="porter"><Bee mode="fly" scale={3} /></span>
		<ModIcon src={ghost.item.icon} size={56} />
	</div>
{/if}

{#if set}
	<ApplyDialog {set} bind:open={applying} />
	<ConfirmDialog bind:open={removing} title={t('sets.deleteTitle', { name: set.name })} body={t('sets.deleteBody')} confirmLabel={t('sets.delete')} onconfirm={destroy} />
{/if}

<style>
	.editor {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-content: start;
		gap: 16px;
	}
	.editor.dragging {
		cursor: grabbing;
		user-select: none;
	}
	.back {
		justify-self: start;
	}
	header {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		align-items: flex-end;
		gap: 12px;
	}
	.title {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	form,
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	form .input {
		width: min(100%, 320px);
	}
	.cols {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(340px, 440px);
		gap: 28px;
		align-items: start;
	}
	.left {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 10px;
		min-width: 0;
	}
	.right {
		position: sticky;
		top: 88px;
		display: grid;
		grid-template-rows: auto minmax(0, 1fr);
		max-height: calc(100dvh - 108px);
		border: 2px solid var(--line-dark);
		border-radius: var(--r-card);
		background: var(--side);
		transition:
			border-color var(--t),
			transform 0.15s ease-out;
	}
	.right.over {
		border-color: var(--accent);
	}
	/* Refero 1383e2df-8a27-4b20-868e-40286effd350 (Playdate): lámina de color entera para la cabecera. */
	.band {
		display: flex;
		align-items: baseline;
		gap: 10px;
		padding: 10px 16px;
		border-radius: 6px 6px 0 0;
		background: var(--accent-fill);
		color: var(--on-accent);
	}
	.save {
		margin-left: auto;
		font-size: 13px;
	}
	.body {
		min-height: 260px;
		padding: 10px;
		overflow-y: auto;
		overscroll-behavior: contain;
	}
	.tabs2 {
		display: none;
	}
	/* Debajo de la barra de cabecera; se suelta encima de cualquier cosa. */
	.dock {
		position: fixed;
		z-index: var(--z-toast);
		left: 50%;
		bottom: calc(16px + var(--bottom-nav-h, 0px) + env(safe-area-inset-bottom));
		translate: -50% 0;
		display: none;
		align-items: center;
		justify-content: center;
		gap: 12px;
		width: min(420px, calc(100vw - 24px));
		min-height: 84px;
		border: 3px dashed var(--accent);
		border-radius: var(--r-card);
		background: var(--card);
		box-shadow: 0 12px 40px rgb(0 0 0 / 0.5);
		transition: transform 0.15s ease-out;
	}
	.dock.hot {
		border-style: solid;
		background: var(--accent-fill);
		color: var(--on-accent);
		transform: scale(1.05);
	}
	.flying {
		position: fixed;
		z-index: 90;
		top: -28px;
		left: -28px;
		pointer-events: none;
	}
	.flying > :global(.mi) {
		rotate: -6deg;
		box-shadow: 0 10px 24px rgb(0 0 0 / 0.5);
	}
	/* La abeja lo lleva: va encima, agarrándolo. */
	.porter {
		position: absolute;
		top: -34px;
		left: 4px;
	}
	@media (prefers-reduced-motion: no-preference) {
		.porter {
			animation: bob 0.6s ease-in-out infinite alternate;
		}
		@keyframes bob {
			to {
				translate: 0 -5px;
			}
		}
	}
	@media (max-width: 900px) {
		.tabs2 {
			display: flex;
			justify-self: stretch;
		}
		.tabs2 .btn {
			flex: 1;
		}
		.cols {
			grid-template-columns: minmax(0, 1fr);
		}
		.cols h2 {
			position: absolute;
			width: 1px;
			height: 1px;
			overflow: hidden;
			clip: rect(0 0 0 0);
		}
		.cols[data-pane='store'] .right,
		.cols[data-pane='profile'] .left {
			display: none;
		}
		.right {
			position: static;
			max-height: none;
		}
		.band h2 {
			position: static;
			width: auto;
			height: auto;
			clip: auto;
		}
		.body {
			overflow: visible;
		}
		.dock {
			display: flex;
		}
	}
</style>
