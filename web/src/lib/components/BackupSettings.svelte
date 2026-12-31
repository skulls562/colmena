<script lang="ts">
	import Help from './Help.svelte';
	import { api } from '#lib/api.ts';
	import { formatExclude, parseExclude, retentionVictims, settingsDiff, validateSettings } from '#lib/backups.ts';
	import { t } from '#lib/i18n/index.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Backup, BackupSettings } from '#lib/types.ts';

	let { id, settings, backups, onsaved }: { id: string; settings: BackupSettings; backups: Backup[]; onsaved: (s: BackupSettings) => void } = $props();

	// El padre remonta este componente al cambiar de instancia.
	/* svelte-ignore state_referenced_locally */
	let keep = $state(settings.keep);
	/* svelte-ignore state_referenced_locally */
	let minFree = $state(settings.min_free_mb);
	/* svelte-ignore state_referenced_locally */
	let dir = $state(settings.dir);
	/* svelte-ignore state_referenced_locally */
	let exclude = $state(formatExclude(settings.exclude));
	let saving = $state(false);
	let show = $state(false);
	let error = $state('');

	const next = $derived<BackupSettings>({ dir, keep: Number(keep), min_free_mb: Number(minFree), exclude: parseExclude(exclude) });
	const errs = $derived(validateSettings(next));
	const diff = $derived(settingsDiff(settings, next));
	const dirty = $derived(Object.keys(diff).length > 0);
	const victims = $derived(retentionVictims(backups, Number(keep)).length);

	async function save(e: Event) {
		e.preventDefault();
		show = true;
		if (Object.keys(errs).length || !dirty || saving) return;
		saving = true;
		error = '';
		try {
			const s = await api.putBackupSettings(id, diff);
			onsaved(s);
			toast(t('settings.saved'));
			show = false;
		} catch (err) {
			error = errorMessage(err);
		} finally {
			saving = false;
		}
	}
</script>

<form class="card form" onsubmit={save} novalidate aria-label={t('backups.settings')}>
	<div class="grid">
		<div class="field">
			<div class="shead"><label for="bk-keep">{t('backups.keep')}</label><Help topic={t('backups.keep')} text={t('backups.keepHelp')} /></div>
			<input id="bk-keep" class="input" type="number" min="0" inputmode="numeric" bind:value={keep} aria-invalid={show && errs.keep ? 'true' : undefined} aria-describedby={show && errs.keep ? 'bk-keep-h' : undefined} />
			{#if show && errs.keep}<p id="bk-keep-h" class="err">{t('backups.keepErr')}</p>{/if}
			{#if victims > 0}<p class="note warn">{t('backups.willDelete', { n: victims })}</p>{/if}
		</div>
		<div class="field">
			<div class="shead"><label for="bk-free">{t('backups.minFree')}</label><Help topic={t('backups.minFree')} text={t('backups.minFreeHelp')} /></div>
			<input id="bk-free" class="input" type="number" min="0" inputmode="numeric" bind:value={minFree} aria-invalid={show && errs.min_free ? 'true' : undefined} aria-describedby={show && errs.min_free ? 'bk-free-h' : undefined} />
			{#if show && errs.min_free}<p id="bk-free-h" class="err">{t('backups.minFreeErr')}</p>{/if}
		</div>
		{#if can.machine}<div class="field wide">
			<div class="shead"><label for="bk-dir">{t('backups.dir')}</label><Help topic={t('backups.dir')} text={t('backups.dirHelp')} /></div>
			<input id="bk-dir" class="input mono" bind:value={dir} placeholder={t('backups.dirPlaceholder')} autocomplete="off" spellcheck="false" aria-invalid={show && errs.dir ? 'true' : undefined} aria-describedby={show && errs.dir ? 'bk-dir-h' : undefined} />
			{#if show && errs.dir}<p id="bk-dir-h" class="err">{t('backups.dirErr')}</p>{/if}
		</div>{/if}
		<div class="field wide">
			<div class="shead"><label for="bk-ex">{t('backups.exclude')}</label><Help topic={t('backups.exclude')} text={t('backups.excludeHelp')} /></div>
			<textarea id="bk-ex" class="input mono" rows="4" bind:value={exclude} spellcheck="false" placeholder={t('backups.excludePh')} aria-invalid={show && errs.exclude ? 'true' : undefined} aria-describedby={show && errs.exclude ? 'bk-ex-h' : undefined}></textarea>
			{#if show && errs.exclude}<p id="bk-ex-h" class="err">{t('backups.excludeErr')}</p>{/if}
		</div>
	</div>
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	<div class="end">
		<span class="hint">{dirty ? t('settings.unsaved') : ''}</span>
		<button class="btn primary" type="submit" disabled={saving || !dirty}>{saving ? t('common.saving') : t('common.save')}</button>
	</div>
</form>

<style>
	.form {
		display: grid;
		gap: 16px;
		padding: 18px;
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 16px 20px;
	}
	.wide {
		grid-column: 1 / -1;
	}
	.end {
		display: flex;
		justify-content: flex-end;
		align-items: center;
		gap: 12px;
	}
	@media (max-width: 640px) {
		.grid {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
