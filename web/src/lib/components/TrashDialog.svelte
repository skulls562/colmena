<script lang="ts">
	import { api } from '#lib/api.ts';
	import { formatBytes, relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { Perm } from '#lib/perms.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { TrashEntry } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import Dialog from './Dialog.svelte';

	let {
		open = $bindable(false),
		id,
		watcher,
		canRestore,
		canEmpty,
		onchanged
	}: { open: boolean; id: string; watcher: TaskWatcher | null; canRestore: Perm; canEmpty: Perm; onchanged: () => void } = $props();

	let list = $state<TrashEntry[] | null>(null);
	let error = $state<string | null>(null);
	let askEmpty = $state(false);
	let busy = $state<string | null>(null);

	async function load() {
		error = null;
		try {
			list = await api.listTrash(id);
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		if (open) {
			list = null;
			load();
		}
	});
	// Si se vacía desde otra pestaña o termina la tarea, se refresca.
	$effect(() => {
		if (!open || !watcher) return;
		return watcher.onFinished((task) => task.kind === 'file.empty_trash' && load());
	});

	async function restore(e: TrashEntry) {
		busy = e.id;
		try {
			await api.restoreTrash(id, e.id);
			toast(t('trash.restored', { name: e.path }));
			await load();
			onchanged();
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			busy = null;
		}
	}
	async function empty() {
		try {
			watcher?.apply(await api.emptyTrash(id));
			open = false;
		} catch (err) {
			toast(errorMessage(err), 'error');
		}
	}
</script>

<Dialog bind:open label={t('files.trash')} wide>
	<div class="box">
		<div class="top">
			<div>
				<h2>{t('files.trash')}</h2>
				<p class="muted">{t('trash.lead')}</p>
			</div>
			<button class="btn danger" disabled={!canEmpty.ok || !list?.length} title={canEmpty.reason} onclick={() => (askEmpty = true)}>{t('trash.empty')}</button>
		</div>
		{#if !canEmpty.ok}<p class="note" role="note">{canEmpty.reason}</p>{/if}
		{#if error}
			<p class="err" role="alert">{error}</p>
		{:else if !list}
			<div class="skeleton" style="height:120px" aria-busy="true"></div>
		{:else if !list.length}
			<p class="muted none">{t('trash.none')}</p>
		{:else}
			<table class="tbl">
				<thead>
					<tr><th>{t('files.name')}</th><th class="num">{t('files.size')}</th><th class="when">{t('trash.deleted')}</th><th><span class="sr-only">{t('files.actions')}</span></th></tr>
				</thead>
				<tbody>
					{#each list as e (e.id)}
						<tr>
							<td class="mono p">{e.path}</td>
							<td class="num mono muted">{e.type === 'dir' ? '' : formatBytes(e.size)}</td>
							<td class="when muted">{relativeTime(e.deleted_at)} · {e.deleted_by}</td>
							<td class="r"><button class="btn sm" disabled={!canRestore.ok || busy === e.id} title={canRestore.reason} onclick={() => restore(e)}>{t('trash.restore')}</button></td>
						</tr>
					{/each}
				</tbody>
			</table>
		{/if}
		<div class="foot"><button class="btn" onclick={() => (open = false)}>{t('common.close')}</button></div>
	</div>
</Dialog>

<ConfirmDialog bind:open={askEmpty} title={t('trash.emptyTitle')} body={t('trash.emptyBody')} confirmLabel={t('trash.emptyGo')} onconfirm={empty} />

<style>
	.box {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.top {
		display: flex;
		justify-content: space-between;
		gap: 12px;
		flex-wrap: wrap;
		align-items: flex-start;
	}
	.none {
		padding: 24px 0;
		text-align: center;
	}
	.p {
		overflow-wrap: anywhere;
		font-size: 13px;
	}
	.r {
		text-align: right;
	}
	.foot {
		display: flex;
		justify-content: flex-end;
	}
	@media (max-width: 640px) {
		.when {
			display: none;
		}
	}
</style>
