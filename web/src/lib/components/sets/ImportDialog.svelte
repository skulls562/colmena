<script lang="ts">
	// Vista previa de un perfil que llega en un archivo (propio de Colmena o .mrpack). Hasta «Crear perfil» no se guarda nada.
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { ApiError } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { SetImport } from '#lib/minecraft/types.ts';
	import { keyOf, toInput } from '#lib/sets.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import Bee from '../Bee.svelte';
	import Dialog from '../Dialog.svelte';
	import ModIcon from './ModIcon.svelte';

	let { file = $bindable() }: { file: File | null } = $props();

	let preview = $state<SetImport | null>(null);
	let name = $state('');
	let error = $state('');
	let busy = $state(false);

	$effect(() => {
		const chosen = file;
		preview = null;
		error = '';
		if (!chosen) return;
		const h = api.mcSetImport(chosen, () => {});
		let stale = false;
		h.promise.then(
			(p) => {
				if (stale) return;
				preview = p;
				name = p.name;
			},
			(e) => {
				if (!stale && !(e instanceof ApiError && e.code === 'aborted')) error = errorMessage(e);
			}
		);
		return () => {
			stale = true;
			h.abort();
		};
	});

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (!preview) return;
		busy = true;
		error = '';
		try {
			const s = await api.mcSetCreate({ name, software: preview.software, mc_version: preview.mc_version, items: preview.items.map(toInput) });
			file = null;
			await goto(`/perfiles/${s.id}`);
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<Dialog bind:open={() => !!file, (v) => !v && (file = null)} label={t('sets.importTitle')}>
	<form class="box" onsubmit={create}>
		<h2>{t('sets.importTitle')}</h2>
		{#if preview}
			<p class="muted"><span class="mono">{preview.software} {preview.mc_version}</span> · {t('sets.importCount', { n: preview.items.length })}</p>
			<div class="field">
				<label for="imp-name">{t('sets.name')}</label>
				<input id="imp-name" class="input" bind:value={name} maxlength="60" required autocomplete="off" />
			</div>
			{#if preview.items.length}
				<ul class="list" aria-label={t('sets.tabProfile')}>
					{#each preview.items as i (keyOf(i))}
						<li><ModIcon src={i.icon} size={32} /><span>{i.name}</span><span class="muted mono">{i.version}{i.enabled ? '' : ` · ${t('sets.off')}`}</span></li>
					{/each}
				</ul>
			{/if}
			{#if preview.left_out.length}
				<h3>{t('sets.importLeft', { n: preview.left_out.length })}</h3>
				<ul class="list">
					{#each preview.left_out as l, n (n)}<li><span>{l.name}</span><span class="muted">{t(`sets.left.${l.reason}`)}</span></li>{/each}
				</ul>
			{/if}
			{#if preview.format === 'mrpack'}<p class="muted">{t('sets.importPack')}</p>{/if}
		{:else if !error}
			<div class="wait" role="status"><Bee mode="fly" scale={3} /><span>{t('sets.importReading')}</span></div>
		{/if}
		{#if error}<p class="note bad" role="alert">{error}</p>{/if}
		<div class="row">
			<button type="button" class="btn" onclick={() => (file = null)}>{t('common.cancel')}</button>
			<button type="submit" class="btn primary" disabled={busy || !preview || !name.trim()}>{busy ? t('common.working') : t('sets.create')}</button>
		</div>
	</form>
</Dialog>

<style>
	.box {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 14px;
		padding: 22px;
	}
	.list {
		max-height: 30dvh;
		overflow-y: auto;
		overflow-wrap: anywhere;
	}
	li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
		padding: 4px 0;
	}
	.wait {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.row {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
	}
</style>
