<script lang="ts">
	// Explorador de carpetas del equipo donde está Colmena (solo administrador). Solo enseña carpetas; no crea ni cambia nada.
	import ArrowUp from 'phosphor-svelte/lib/ArrowUp';
	import Folder from 'phosphor-svelte/lib/Folder';
	import HardDrive from 'phosphor-svelte/lib/HardDrive';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { FolderList } from '#lib/types.ts';
	import Dialog from './Dialog.svelte';

	let { open = $bindable(false), onpick }: { open: boolean; onpick: (dir: string) => void } = $props();

	let list = $state<FolderList | null>(null);
	let error = $state('');
	let sub = $state('');
	let asked = 0;

	async function go(path: string) {
		const mine = ++asked;
		error = '';
		try {
			const next = await api.browseFolders(path);
			if (mine === asked) list = next;
		} catch (e) {
			if (mine === asked) error = errorMessage(e);
		}
	}
	$effect(() => {
		if (!open) return;
		sub = '';
		list = null;
		void go('');
	});

	const badSub = $derived(/[\\/:*?"<>|]/.test(sub));
	const chosen = $derived(list?.path ? (sub.trim() ? `${list.path.replace(/\\$/, '')}\\${sub.trim()}` : list.path) : '');

	function use(e: Event) {
		e.preventDefault();
		e.stopPropagation(); // va dentro de otro formulario, que no se envía por elegir una carpeta
		if (!chosen || badSub) return;
		onpick(chosen);
		open = false;
	}
</script>

<Dialog bind:open label={t('folder.pick')}>
	<form class="box" onsubmit={use} novalidate>
		<h2>{t('folder.pick')}</h2>
		<div class="at">
			<button type="button" class="btn sm" disabled={!list?.path} onclick={() => go(list?.parent ?? '')}><ArrowUp size={16} />{t('folder.up')}</button>
			<span class="mono path" aria-live="polite">{list?.path || t('folder.drives')}</span>
		</div>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		<div class="list" aria-busy={!list}>
			{#if list}
				<ul>
					{#each list.folders as f (f.path)}
						<li><button type="button" class="item" onclick={() => go(f.path)}>{#if list.path}<Folder size={18} weight="fill" />{:else}<HardDrive size={18} />{/if}<span>{f.name}</span></button></li>
					{:else}
						<li class="muted none">{t('folder.none')}</li>
					{/each}
				</ul>
			{/if}
		</div>
		{#if list?.path}
			<div class="field">
				<label for="fp-sub">{t('folder.sub')}</label>
				<input id="fp-sub" class="input" bind:value={sub} autocomplete="off" spellcheck="false" maxlength="60" aria-invalid={badSub ? 'true' : undefined} aria-describedby="fp-out" />
			</div>
		{/if}
		<p id="fp-out" class={badSub ? 'err' : 'hint mono path'} aria-live="polite">{badSub ? t('folder.subInvalid') : chosen}</p>
		<div class="row">
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn primary" disabled={!chosen || badSub}>{t('folder.use')}</button>
		</div>
	</form>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 12px;
		padding: 22px;
	}
	.at {
		display: flex;
		align-items: center;
		gap: 10px;
	}
	.path {
		overflow-wrap: anywhere;
		font-size: 13px;
	}
	.list {
		height: 240px;
		overflow: auto;
		overscroll-behavior: none;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		background: var(--well);
	}
	.item {
		display: flex;
		align-items: center;
		gap: 10px;
		width: 100%;
		min-height: 44px;
		padding: 6px 12px;
		text-align: left;
		color: var(--text);
		background: none;
		border: 0;
		border-bottom: 1px solid var(--rule);
		cursor: pointer;
	}
	.item:hover {
		background: var(--control);
	}
	.item:focus-visible {
		outline-offset: -3px;
	}
	.none {
		padding: 14px 12px;
	}
	.row {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
	}
</style>
