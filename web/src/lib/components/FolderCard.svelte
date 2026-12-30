<script lang="ts">
	// Dónde están los archivos de un servidor: verla, abrirla en el Explorador y moverla a otra (solo administrador).
	import FolderOpen from 'phosphor-svelte/lib/FolderOpen';
	import { api, ApiError } from '#lib/api.ts';
	import { folders, loadFolders } from '#lib/folders.svelte.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast, upsertInstance } from '#lib/stores.svelte.ts';
	import { isActive } from '#lib/tasks.ts';
	import type { Instance, Task } from '#lib/types.ts';
	import Dialog from './Dialog.svelte';
	import FolderField from './FolderField.svelte';
	import TaskStrip from './TaskStrip.svelte';

	const POLL_MS = 1000;
	let { instance }: { instance: Instance } = $props();

	let asking = $state(false);
	let dir = $state('');
	let error = $state('');
	let busy = $state(false);
	let task = $state<Task | null>(null);
	const moving = $derived(!!task && isActive(task));

	async function look() {
		const found = (await api.listTasks(instance.id)).find((x) => x.kind === 'instance.move' && (task ? x.id === task.id : isActive(x)));
		if (!found) return;
		const ended = task && isActive(task) && !isActive(found);
		task = found;
		if (!ended) return;
		upsertInstance(await api.getInstance(instance.id));
		if (found.status === 'done') toast(t('folder.moved', { name: instance.name }));
	}
	$effect(() => {
		if (!folders.now) loadFolders().catch(() => {}); // sin respuesta solo se ve la ruta
		look().catch(() => {});
	});
	$effect(() => {
		if (!moving) return;
		const timer = setInterval(() => look().catch(() => {}), POLL_MS); // un fallo de red se reintenta en la vuelta siguiente
		return () => clearInterval(timer);
	});

	async function show() {
		try {
			await api.openInstanceFolder(instance.id);
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	async function move(e: Event) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		error = '';
		try {
			task = await api.moveInstance(instance.id, dir.trim());
			asking = false;
		} catch (err) {
			error = err instanceof ApiError ? err.message : errorMessage(err);
		} finally {
			busy = false;
		}
	}
	async function cancel(x: Task) {
		try {
			await api.cancelTask(instance.id, x.id);
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
</script>

{#if instance.dir}
	<section class="card where" aria-labelledby="fc-h">
		<div class="txt">
			<h2 id="fc-h">{t('folder.label')}</h2>
			<p class="mono path">{instance.dir}</p>
			{#if folders.now?.supported && instance.state !== 'stopped'}<p class="hint">{t('folder.moveStop')}</p>{/if}
		</div>
		<div class="acts">
			{#if folders.now?.can_open}<button type="button" class="btn" onclick={show}><FolderOpen size={18} />{t('folder.open')}</button>{/if}
			{#if folders.now?.supported}
				<button
					type="button"
					class="btn"
					disabled={instance.state !== 'stopped' || moving}
					onclick={() => {
						dir = error = '';
						asking = true;
					}}>{t('folder.move')}</button
				>
			{/if}
		</div>
		{#if task}<div class="task"><TaskStrip access={instance.access} tasks={[task]} oncancel={cancel} ondismiss={() => (task = null)} /></div>{/if}
	</section>
{/if}

<Dialog bind:open={asking} label={t('folder.moveTitle', { name: instance.name })}>
	<form class="box" onsubmit={move} novalidate>
		<h2>{t('folder.moveTitle', { name: instance.name })}</h2>
		<p class="muted">{t('folder.moveLead')}</p>
		<FolderField id="fc-dir" bind:value={dir} label={t('folder.moveTo')} help={`${t('folder.moveToHelp')} ${t('folder.rules')}`} {error} />
		<div class="acts end">
			<button type="button" class="btn" onclick={() => (asking = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn primary" disabled={busy}>{t('folder.moveGo')}</button>
		</div>
	</form>
</Dialog>

<style>
	.where {
		max-width: 720px;
		margin-top: 16px;
		padding: 16px;
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		align-items: center;
		gap: 16px;
	}
	.txt {
		flex: 1 1 260px;
		min-width: 0;
	}
	.path {
		margin-top: 4px;
		font-size: 13px;
		overflow-wrap: anywhere;
		user-select: all;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.end {
		justify-content: flex-end;
	}
	.task {
		flex-basis: 100%;
	}
	.box {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
</style>
