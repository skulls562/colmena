<script lang="ts">
	import UploadSimple from 'phosphor-svelte/lib/UploadSimple';
	import { onDestroy } from 'svelte';
	import { api } from '#lib/api.ts';
	import { ApiError } from '#lib/errors.ts';
	import { t, tContentReason } from '#lib/i18n/index.ts';
	import { checkContentFiles, uploadQuestion, type UploadContentOptions } from '#lib/minecraft/upload.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from '../ConfirmDialog.svelte';

	let { inst, onuploaded }: { inst: Instance; onuploaded: () => void | Promise<void> } = $props();

	const allowed = $derived(can.modifyOn(inst));
	/** `null`: no se está enviando nada. Con 100, el servidor está instalando. */
	let pct = $state<number | null>(null);
	let error = $state<string | null>(null);
	let dragging = $state(false);
	let picker: HTMLInputElement | undefined = $state();
	let handle: { abort(): void } | null = null;
	let ask = $state<{ open: boolean; kind: 'replace' | 'force'; message: string; files: File[]; opts: UploadContentOptions }>({ open: false, kind: 'replace', message: '', files: [], opts: {} });

	async function send(files: File[], opts: UploadContentOptions = {}) {
		if (!allowed || pct !== null) return;
		const problem = checkContentFiles(files);
		error = problem ? t(`mc.ct.up.${problem}`) : null;
		if (problem) return;
		pct = 0;
		try {
			const h = api.mcContentUpload(inst.id, files, opts, (p) => (pct = p.total ? Math.round((p.loaded / p.total) * 100) : 0));
			handle = h;
			const r = await h.promise;
			toast(t('mc.ct.up.done', { n: r.installed.length }));
			for (const w of r.warnings ?? []) toast(tContentReason(w));
			if (r.restart_required) toast(t('mc.ct.restartNote'));
			await onuploaded();
		} catch (e) {
			const kind = uploadQuestion(e);
			if (kind) ask = { open: true, kind, message: tContentReason(errorMessage(e)), files, opts };
			else if (!(e instanceof ApiError && e.code === 'aborted')) error = errorMessage(e);
		} finally {
			handle = null;
			pct = null;
		}
	}
	function drop(e: DragEvent) {
		e.preventDefault();
		dragging = false;
		send([...(e.dataTransfer?.files ?? [])]);
	}
	function over(e: DragEvent) {
		if (!e.dataTransfer?.types.includes('Files')) return;
		e.preventDefault();
		dragging = allowed;
		e.dataTransfer.dropEffect = allowed ? 'copy' : 'none';
	}
	onDestroy(() => handle?.abort());
</script>

<!-- svelte-ignore a11y_no_static_element_interactions (el botón de dentro hace lo mismo con el teclado) -->
<div class="up" class:drag={dragging} ondragover={over} ondragleave={() => (dragging = false)} ondrop={drop}>
	<input
		bind:this={picker}
		type="file"
		multiple
		accept=".jar,.zip"
		hidden
		onchange={(e) => {
			const files = [...(e.currentTarget.files ?? [])];
			e.currentTarget.value = '';
			send(files);
		}}
	/>
	{#if pct === null}
		<button class="btn" disabled={!allowed} onclick={() => picker?.click()}><UploadSimple size={16} />{t('mc.ct.up.button')}</button>
		<span class="muted">{t('mc.ct.up.hint')}</span>
	{:else}
		<div class="progress" role="progressbar" aria-label={t('mc.ct.up.button')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={pct}><i style="width:{pct}%"></i></div>
		<span class="mono" role="status">{pct < 100 ? `${pct}%` : t('mc.ct.installing')}</span>
		{#if pct < 100}<button class="btn sm ghost" onclick={() => handle?.abort()}>{t('common.cancel')}</button>{/if}
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</div>

<ConfirmDialog
	bind:open={ask.open}
	title={t(`mc.ct.up.${ask.kind}Title`)}
	body={ask.message}
	confirmLabel={t(`mc.ct.up.${ask.kind}Yes`)}
	onconfirm={() => {
		// Sin esperar: el diálogo se cierra antes de que el reenvío pueda volver a preguntar.
		void send(ask.files, { ...ask.opts, [ask.kind]: true });
	}}
/>

<style>
	.up {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 12px;
		padding: 14px 16px;
		border: 1px dashed var(--edge);
		border-radius: var(--r-tile);
		background: var(--well);
		font-size: 13.5px;
	}
	.up.drag {
		border-color: var(--accent);
		background: var(--card);
	}
	.progress {
		flex: 1;
		min-width: 140px;
	}
	.err {
		flex-basis: 100%;
		color: var(--bad-text);
	}
</style>
