<script lang="ts">
	/** Activar, ver y dejar la sincronización de un servidor (pestaña Copias). */
	import { api } from '#lib/api.ts';
	import { formatBytes, relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { can, errorMessage, setSync, toast } from '#lib/stores.svelte.ts';
	import { syncs } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import SyncLine from './SyncLine.svelte';

	/** `syncable`: la nube de quien es dueño da las fechas que hacen falta (solo Google Drive). */
	let { instance, ready, syncable = true }: { instance: Instance; ready: boolean; syncable?: boolean } = $props();
	const s = $derived(syncs.map[instance.id]);
	const owns = $derived(can.owns(instance));
	let busy = $state(false);
	let error = $state('');
	let leaving = $state(false);

	async function change(on: boolean) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			setSync(instance.id, await (on ? api.enableSync(instance.id) : api.disableSync(instance.id)));
			toast(t(on ? 'sync.enabled' : 'sync.disabled'));
		} catch (e) {
			error = errorMessage(e);
		} finally {
			busy = false;
		}
	}
</script>

<section class="settings" aria-labelledby="bk-sync">
	<div class="top"><h2 id="bk-sync">{t('sync.title')}</h2><span class="comb-badge" data-hue="orchid">{t('sync.beta')}</span></div>
	{#if s}
		<SyncLine id={instance.id} />
		{#if s.phase && s.total > 0}
			<div class="run"><progress max={s.total} value={s.done} aria-label={t('sync.title')}></progress><span class="mono muted">{t('sync.progress', { done: formatBytes(s.done), total: formatBytes(s.total) })}</span></div>
		{/if}
		<p class="muted">
			{#if s.saved_at}{t('sync.savedAt', { when: relativeTime(s.saved_at) })}{/if}
			{#if s.checked_at}{t('sync.checkedAt', { when: relativeTime(s.checked_at) })}{/if}
		</p>
		{#if s.only_stopped}<p class="note">{t('sync.onlyStopped')}</p>{/if}
		{#if s.copies?.length}
			<h3>{t('sync.copies')}</h3>
			<p class="muted">{t('sync.copiesLead')}</p>
			<ul>{#each s.copies as c (c.instance)}<li><a href="/i/{c.instance}">{c.name}</a></li>{/each}</ul>
		{/if}
		{#if owns}<div><button type="button" class="btn" disabled={busy} onclick={() => (leaving = true)}>{t('sync.disable')}</button></div>{/if}
	{:else}
		<p>{t('sync.lead')}</p>
		<p class="muted">{t('sync.what')} {t('sync.backupToo')}</p>
		{#if !owns}
			<p class="note" role="note">{t('sync.ownerOnly')}</p>
		{:else if !syncable}
			<p class="note" role="note">{t('sync.onlyDrive')}</p>
		{:else if !ready}
			<p class="muted">{t('sync.needCloud')}</p>
			<div><a class="btn" href="/cuenta?conectar=drive">{t('sync.goCloud')}</a></div>
		{:else}
			<div><button type="button" class="btn primary" disabled={busy} onclick={() => change(true)}>{t('sync.enable')}</button></div>
		{/if}
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</section>
<ConfirmDialog bind:open={leaving} title={t('sync.disableTitle')} body={t('sync.disableBody')} confirmLabel={t('sync.disable')} onconfirm={() => change(false)} />

<style>
	.settings {
		display: grid;
		gap: 10px;
		margin-top: 28px;
	}
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 12px;
	}
	.run {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 10px;
		font-size: 13px;
	}
	progress {
		width: min(100%, 320px);
		accent-color: var(--accent);
	}
	p {
		margin: 0;
		max-width: 68ch;
	}
	h3 {
		font-size: 15px;
	}
	ul {
		margin: 0;
		padding-left: 18px;
		overflow-wrap: anywhere;
	}
</style>
