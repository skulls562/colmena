<script lang="ts">
	import ArrowLeft from 'phosphor-svelte/lib/ArrowLeft';
	import { api, ApiError } from '#lib/api.ts';
	import { formatBytes } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { baseName } from '#lib/paths.ts';
	import type { Perm } from '#lib/perms.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { TextFile } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';

	let { id, path, write, onclose, onsaved }: { id: string; path: string; write: Perm; onclose: () => void; onsaved: () => void } = $props();

	let file = $state<TextFile | null>(null);
	let text = $state('');
	let error = $state<{ code: string; status: number; message: string } | null>(null);
	let saving = $state(false);
	let conflict = $state(false);
	let askLeave = $state(false);
	let seq = 0;

	const dirty = $derived(!!file && text !== file.content);
	// Un viewer ve los secretos tapados con ***; guardar así los borraría, así que solo lee.
	const readOnly = $derived(!write.ok || !!file?.redacted);

	async function load() {
		const mine = ++seq;
		file = null;
		error = null;
		conflict = false;
		try {
			const f = await api.readFile(id, path);
			if (mine !== seq) return;
			file = f;
			text = f.content;
		} catch (e) {
			if (mine === seq) error = { code: e instanceof ApiError ? e.code : '', status: e instanceof ApiError ? e.status : 0, message: errorMessage(e) };
		}
	}
	$effect(() => {
		void path;
		load();
	});

	async function save(force = false) {
		if (!file || readOnly || saving || !dirty) return;
		saving = true;
		try {
			const entry = await api.writeFile(id, { path, content: text, ...(force || !file.sha256 ? {} : { sha256: file.sha256 }) });
			file = { ...file, content: text, size: entry.size, modified_at: entry.modified_at, sha256: '' };
			// Releemos la huella nueva para que el siguiente guardado vuelva a proteger contra pisadas.
			const fresh = await api.readFile(id, path).catch(() => null);
			if (fresh) file = fresh;
			conflict = false;
			toast(t('files.saved', { name: baseName(path) }));
			onsaved();
		} catch (e) {
			if (e instanceof ApiError && e.status === 409) conflict = true;
			else toast(errorMessage(e), 'error');
		} finally {
			saving = false;
		}
	}

	function leave() {
		if (dirty) askLeave = true;
		else onclose();
	}
	function key(e: KeyboardEvent) {
		if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
			e.preventDefault();
			save();
		}
	}
</script>

<svelte:window onkeydown={key} onbeforeunload={(e) => dirty && e.preventDefault()} />

<div class="ed">
	<div class="bar">
		<button class="btn sm" onclick={leave}><ArrowLeft size={16} />{t('files.back')}</button>
		<h2 class="mono name">{path}</h2>
		<div class="end">
			{#if file}<span class="muted size mono">{formatBytes(file.size)}</span>{/if}
			<button class="btn primary" disabled={readOnly || !dirty || saving} onclick={() => save()} title={readOnly ? write.reason : t('files.saveHint')}>{saving ? t('common.saving') : t('files.save')}</button>
		</div>
	</div>

	{#if error}
		<div class="note bad" role="alert">
			<strong>{error.status === 403 ? t('files.secretTitle') : error.code === 'not_text' ? t('files.notText') : error.code === 'too_large' ? t('files.tooLarge') : t('files.openFail')}</strong>
			<p>{error.message}</p>
			{#if error.status === 403}<p class="muted">{t('files.secretBody')}</p>{/if}
			<div class="acts">
				{#if error.code === 'not_text' || error.code === 'too_large'}<button class="btn sm" onclick={() => api.download({ kind: 'file', id, path })}>{t('files.download')}</button>{/if}
				{#if error.status !== 403}<button class="btn sm" onclick={load}>{t('common.retry')}</button>{/if}
			</div>
		</div>
	{:else if !file}
		<div class="skeleton" style="height:360px" aria-busy="true"></div>
	{:else}
		{#if file.redacted}
			<p class="note warn" role="status">{t('files.redacted')}</p>
		{:else if !write.ok}
			<p class="note" role="status">{write.reason}</p>
		{/if}
		{#if conflict}
			<div class="note bad" role="alert">
				<strong>{t('files.conflictTitle')}</strong>
				<p>{t('files.conflictBody')}</p>
				<div class="acts">
					<button class="btn sm" onclick={load}>{t('files.reloadTheirs')}</button>
					<button class="btn sm danger" onclick={() => save(true)}>{t('files.overwriteTheirs')}</button>
				</div>
			</div>
		{/if}
		<label class="sr-only" for="ed-text">{t('files.editing', { name: baseName(path) })}</label>
		<textarea id="ed-text" class="input mono area" bind:value={text} readonly={readOnly} spellcheck="false" autocapitalize="off" wrap="off"></textarea>
		<p class="hint">{dirty ? t('settings.unsaved') : t('files.upToDate')} · {t('files.shortcut')}</p>
	{/if}
</div>

<ConfirmDialog bind:open={askLeave} title={t('files.leaveTitle')} body={t('files.leaveBody')} confirmLabel={t('files.leave')} onconfirm={onclose} />

<style>
	.ed {
		display: grid;
		gap: 12px;
	}
	.bar {
		display: flex;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.name {
		font-size: 14px;
		font-weight: 500;
		flex: 1 1 200px;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.end {
		display: flex;
		align-items: center;
		gap: 12px;
		margin-left: auto;
	}
	.size {
		font-size: 13px;
	}
	.area {
		min-height: min(60dvh, 560px);
		font-family: var(--mono);
		font-size: 13px;
		line-height: 1.55;
		white-space: pre;
		overflow: auto;
		overscroll-behavior: none;
		tab-size: 4;
		resize: vertical;
	}
	.acts {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		margin-top: 8px;
	}
	.note p {
		margin-top: 2px;
	}
</style>
