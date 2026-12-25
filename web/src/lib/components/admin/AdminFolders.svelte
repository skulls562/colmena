<script lang="ts">
	// Dónde nacen los servidores nuevos (solo administrador, y solo donde se puede elegir).
	import { api, ApiError } from '#lib/api.ts';
	import { folders, loadFolders } from '#lib/folders.svelte.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import EmptyState from '../EmptyState.svelte';
	import FolderField from '../FolderField.svelte';

	let dir = $state('');
	let failed = $state('');
	let error = $state('');
	let busy = $state(false);

	async function load() {
		failed = '';
		try {
			await loadFolders();
		} catch (e) {
			failed = errorMessage(e);
		}
	}
	$effect(() => {
		void load();
	});

	async function save(to: string) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			folders.now = await api.setServersFolder(to);
			dir = '';
			toast(t('folder.saved'));
		} catch (e) {
			if (e instanceof ApiError && e.field === 'dir') error = e.message;
			else toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}
</script>

{#if failed}
	<EmptyState tone="error" title={t('admin.errorTitle')} body={failed}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !folders.now}
	<div class="skeleton" style="height:200px" aria-busy="true"></div>
{:else}
	<form
		onsubmit={(e) => {
			e.preventDefault();
			save(dir.trim());
		}}
		novalidate
	>
		<h2>{t('folder.adminTitle')}</h2>
		<p class="muted">{folders.now.supported ? t('folder.adminLead') : t('folder.unsupported')}</p>
		<p class="now" role="status"><strong>{t('folder.current')}{folders.now.custom ? '' : ` (${t('folder.default')})`}</strong><span class="mono">{folders.now.dir}</span></p>
		{#if folders.now.supported}
			<FolderField id="af-dir" bind:value={dir} label={t('folder.new')} help={t('folder.rules')} {error} />
			<div class="actions">
				<button class="btn primary" type="submit" disabled={busy || !dir.trim()}>{t('folder.save')}</button>
				{#if folders.now.custom}<button class="btn" type="button" disabled={busy} onclick={() => save('')}>{t('folder.reset')}</button>{/if}
			</div>
		{/if}
	</form>
{/if}

<style>
	form {
		display: grid;
		gap: 14px;
		max-width: 720px;
	}
	.now {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 12px;
		padding: 10px 14px;
		border-left: 2px solid var(--ok);
		background: var(--well);
		overflow-wrap: anywhere;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 10px;
	}
</style>
