<script lang="ts">
	import { api } from '#lib/api.ts';
	import { formatBytes, formatDateTime } from '#lib/format.ts';
	import { t, tBackupName } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { Backup, Instance } from '#lib/types.ts';
	import Dialog from './Dialog.svelte';

	let { open = $bindable(false), instance, backup, watcher }: { open: boolean; instance: Instance; backup: Backup | null; watcher: TaskWatcher | null } = $props();

	let typed = $state('');
	let startAfter = $state(false);
	let busy = $state(false);
	let error = $state('');
	const ok = $derived(typed.trim() === instance.name);
	const running = $derived(instance.state === 'running' || instance.state === 'starting');

	$effect(() => {
		if (open) {
			typed = '';
			startAfter = instance.state === 'running';
			error = '';
		}
	});

	async function go(e: Event) {
		e.preventDefault();
		if (!ok || busy || !backup) return;
		busy = true;
		error = '';
		try {
			watcher?.apply(await api.restoreBackup(instance.id, backup.id, { start_after: startAfter }));
			open = false;
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<Dialog bind:open label={t('backups.restoreTitle')} wide>
	{#if backup}
		<form class="box" onsubmit={go}>
			<h2>{t('backups.restoreTitle')}</h2>
			<p class="muted">{t('backups.restoreWhat', { name: tBackupName(backup) || formatDateTime(backup.created_at), size: formatBytes(backup.size) })}</p>
			<ol class="steps">
				<li>{running ? t('backups.restoreStep1On') : t('backups.restoreStep1Off')}</li>
				<li>{t('backups.restoreStep2')}</li>
				<li>{t('backups.restoreStep3')}</li>
				<li>{t('backups.restoreStep4')}</li>
			</ol>
			<p class="note warn">{t('backups.restoreWarn')}</p>
			{#if backup.verified?.ok === false}<p class="note bad" role="alert">{t('backups.restoreUnverified')}</p>{/if}
			<label class="check"><input type="checkbox" bind:checked={startAfter} />{t('backups.startAfter')}</label>
			<div class="field">
				<label for="rs-name">{t('confirm.type', { name: instance.name })}</label>
				<input id="rs-name" class="input mono" bind:value={typed} autocomplete="off" spellcheck="false" />
			</div>
			{#if error}<p class="err" role="alert">{error}</p>{/if}
			<div class="row">
				<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
				<button type="submit" class="btn danger solid" disabled={!ok || busy}>{busy ? t('backups.restoring') : t(running ? 'backups.restoreGo' : 'backups.restoreGoOff')}</button>
			</div>
		</form>
	{/if}
</Dialog>

<style>
	.box {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.steps {
		margin: 0;
		padding-left: 20px;
		display: grid;
		gap: 6px;
		font-size: 14px;
		color: var(--muted);
	}
	.row {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
	}
</style>
