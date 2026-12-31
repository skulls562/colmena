<script lang="ts">
	import Help from './Help.svelte';
	import Check from 'phosphor-svelte/lib/Check';
	import PushPin from 'phosphor-svelte/lib/PushPin';
	import Warning from 'phosphor-svelte/lib/Warning';
	import { api } from '#lib/api.ts';
	import { isNoSpaceText, nextBackupEstimate, sortBackups, totalSize, verifyState } from '#lib/backups.ts';
	import { formatBytes, formatDateTime, formatMb, relativeTime } from '#lib/format.ts';
	import { t, tBackupName, tBackupWarning, tSavedError, type MessageKey } from '#lib/i18n/index.ts';
	import { deny, need } from '#lib/perms.ts';
	import { can, errorMessage, session, templates, toast } from '#lib/stores.svelte.ts';
	import { isBackupTask, restoring, visibleTasks } from '#lib/tasks.ts';
	import type { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { Backup, BackupSettings, CloudCopy, Instance, Task } from '#lib/types.ts';
	import BackupSettingsForm from './BackupSettings.svelte';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import EmptyState from './EmptyState.svelte';
	import FormDialog from './FormDialog.svelte';
	import Menu, { type MenuItem } from './Menu.svelte';
	import RestoreDialog from './RestoreDialog.svelte';
	import LoanCard from './LoanCard.svelte';
	import SyncCard from './SyncCard.svelte';
	import TaskStrip from './TaskStrip.svelte';

	let { instance, watcher, titled = true }: { instance: Instance; watcher: TaskWatcher | null; titled?: boolean } = $props();
	const id = $derived(instance.id);
	const owns = $derived(can.owns(instance));

	let list = $state<Backup[] | null>(null);
	let settings = $state<BackupSettings | null>(null);
	let error = $state<string | null>(null);
	let hidden = $state<Set<string>>(new Set());
	let seq = 0;
	let cloud = $state<{ ready: boolean; sync: boolean; backups: CloudCopy[] } | null>(null);
	let cloudError = $state('');

	const rows = $derived(sortBackups(list ?? []));
	const tasks = $derived(watcher ? visibleTasks(watcher.list, isBackupTask, hidden) : []);
	const busyTask = $derived(!!watcher?.active.length);
	const lockedByRestore = $derived(!!watcher && restoring(watcher.list));
	const createPerm = $derived(lockedByRestore ? deny(t('backups.restoringNow')) : busyTask ? deny(t('backups.otherTask')) : can.on(instance, 'backups', 'operator'));
	const lastFailedNoSpace = $derived(rows.find((b) => b.status === 'failed' && isNoSpaceText(b.error)) ?? null);
	const failedTask = $derived(tasks.find((x) => x.status === 'failed' && isNoSpaceText(x.error)) ?? null);

	async function load() {
		const mine = ++seq;
		error = null;
		try {
			const [l, s] = await Promise.all([api.listBackups(id), owns ? api.getBackupSettings(id).catch(() => null) : Promise.resolve(null)]);
			if (mine !== seq) return;
			list = l;
			settings = s;
		} catch (e) {
			if (mine === seq) error = errorMessage(e);
		}
	}
	// Aparte: preguntar a la nube tarda, y la lista de aquí no tiene que esperarla.
	async function loadCloud() {
		const mine = id;
		cloudError = '';
		try {
			const c = await api.listCloud(mine);
			if (mine === id) cloud = c;
		} catch (e) {
			if (mine === id) cloudError = errorMessage(e);
		}
	}
	$effect(() => {
		void id;
		list = cloud = null;
		load();
		loadCloud();
	});
	$effect(() => {
		if (!watcher) return;
		return watcher.onFinished((task) => {
			if (!isBackupTask(task.kind)) return;
			if (task.status === 'done') toast(t('task.finished', { what: t(`task.${task.kind}` as MessageKey) }));
			else if (task.status === 'failed') toast(tSavedError(task) || t('task.status.failed'), 'error');
			load();
			if (task.kind === 'backup_upload' && task.status === 'done') loadCloud();
		});
	});

	/* ---------- Acciones ---------- */
	let create = $state(false);
	async function doCreate(v: Record<string, string | number | boolean>) {
		const task = await api.createBackup(id, { ...(String(v.name).trim() ? { name: String(v.name).trim() } : {}), pinned: !!v.pinned });
		watcher?.apply(task);
		await load();
	}

	let restoreFor = $state<Backup | null>(null);
	let restoreOpen = $state(false);
	let deleteFor = $state<Backup | null>(null);
	let deleteOpen = $state(false);

	async function simple(fn: () => Promise<unknown>) {
		try {
			await fn();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	function menuFor(b: Backup): MenuItem[] {
		const op = can.on(instance, 'backups', 'operator');
		// Una copia lleva dentro el servidor entero: bajarla pide además Archivos.
		const down = op.ok ? can.on(instance, 'files') : op;
		const ad = need(instance.access, 'owner');
		const ready = b.status === 'ready';
		const lock = lockedByRestore ? deny(t('backups.restoringNow')) : busyTask ? deny(t('backups.otherTask')) : op;
		return [
			{ key: 'pin', label: b.pinned ? t('backups.unpin') : t('backups.pin'), disabled: !op.ok || (b.pinned && !ad.ok), reason: !op.ok ? op.reason : t('backups.unpinAdmin') },
			{ key: 'verify', label: t('backups.verify'), disabled: !ready || !lock.ok, reason: !ready ? t('backups.notReady') : lock.reason },
			{ key: 'upload', label: t('cloud.upload'), disabled: !ready || !cloud?.ready || !lock.ok, reason: !ready ? t('backups.notReady') : !cloud?.ready ? t(owns ? 'cloud.uploadOff' : 'cloud.uploadOffShared') : lock.reason },
			{ key: 'download', label: t('files.download'), disabled: !ready || !down.ok, reason: !ready ? t('backups.notReady') : down.reason },
			{ key: 'restore', label: t('backups.restore'), disabled: !ready || !ad.ok || lockedByRestore || busyTask, reason: !ready ? t('backups.notReady') : !ad.ok ? ad.reason : lockedByRestore ? t('backups.restoringNow') : t('backups.otherTask'), separator: true },
			{ key: 'delete', label: t('backups.delete'), disabled: !ad.ok || b.status === 'running', reason: !ad.ok ? ad.reason : t('backups.notReady'), danger: true }
		];
	}
	function pick(b: Backup, key: string) {
		if (key === 'pin') simple(async () => ((await api.patchBackup(id, b.id, { pinned: !b.pinned })), load()));
		else if (key === 'verify') simple(async () => watcher?.apply(await api.verifyBackup(id, b.id)));
		else if (key === 'upload') simple(async () => watcher?.apply(await api.uploadBackup(id, b.id)));
		else if (key === 'download') api.download({ kind: 'backup', id, backup: b.id });
		else if (key === 'restore') ((restoreFor = b), (restoreOpen = true));
		else if (key === 'delete') ((deleteFor = b), (deleteOpen = true));
	}
	async function cancel(task: Task) {
		await simple(() => api.cancelTask(id, task.id));
	}
	const title = (b: Backup) => tBackupName(b) || t('backups.unnamed', { date: formatDateTime(b.created_at) });
	const reasonText = (b: Backup) => t(`backups.reason.${b.reason}` as MessageKey);
	const estimate = $derived(nextBackupEstimate(rows));
	const tpl = $derived(templates.list.find((x) => x.id === instance.template));
</script>

<div class="head">
	<div class="shead" class:push={!titled}>
		<h2 class:sr-only={!titled}>{t('tab.backups')}</h2>
			<Help topic={t('tab.backups')}>
				<p>{t('backups.lead')}</p>
				{#if instance.state === 'running'}<p>{tpl?.saves_before_backup ? t('backups.hotNote') : t('backups.hotNoteNo')}</p>{/if}
			</Help>
		</div>
	<button class="btn primary" disabled={!createPerm.ok} title={createPerm.reason} onclick={() => (create = true)}>{t('backups.create')}</button>
</div>

{#if !createPerm.ok}<p class="note perm" role="note">{createPerm.reason}</p>{/if}
{#if instance.state === 'running' && !tpl?.saves_before_backup}<p class="note perm" role="note">{t('backups.hotNoteNo')}</p>{/if}

<TaskStrip {tasks} access={instance.access} oncancel={cancel} ondismiss={(x) => (hidden = new Set([...hidden, x.id]))} />

{#if lastFailedNoSpace || failedTask}
	<p class="note bad perm" role="alert"><strong>{t('backups.noSpaceTitle')}</strong> {t('backups.noSpaceBody')}</p>
{/if}

{#if error}
	<EmptyState tone="error" title={t('backups.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !list}
	<div class="skeleton" style="height:240px" aria-busy="true"></div>
{:else if !rows.length}
	<EmptyState title={t('backups.emptyTitle')} body={t('backups.emptyBody')}>
		{#if createPerm.ok}<button class="btn primary" onclick={() => (create = true)}>{t('backups.create')}</button>{/if}
	</EmptyState>
{:else}
	<div class="card">
		<table class="tbl backups">
			<caption class="sr-only">{t('backups.caption')}</caption>
			<thead><tr><th>{t('backups.col.copy')}</th><th class="num">{t('files.size')}</th><th class="ver">{t('backups.col.verified')}</th><th><span class="sr-only">{t('files.actions')}</span></th></tr></thead>
			<tbody>
				{#each rows as b (b.id)}
					{@const vs = verifyState(b)}
					<tr>
						<td>
							<div class="nm">
								{#if b.pinned}<span class="pin" title={t('backups.pinned')}><PushPin size={14} weight="fill" /><span class="sr-only">{t('backups.pinned')}</span></span>{/if}
								<strong>{title(b)}</strong>
							</div>
							<div class="sub muted">
								{reasonText(b)} · <span title={formatDateTime(b.created_at)}>{relativeTime(b.created_at)}</span>{#if b.user}&nbsp;·&nbsp;{b.user}{/if}{#if b.hot}&nbsp;·&nbsp;{t('backups.hot')}{/if}
							</div>
							{#if b.status === 'running'}<div class="sub">{t('backups.running')}</div>{/if}
							{#if b.status === 'failed'}<div class="sub err">{tSavedError(b) || t('backups.failed')}</div>{/if}
							{#if b.warnings.length}
								<details class="warns">
									<summary><Warning size={14} /> {t('backups.nWarnings', { n: b.warnings.length })}</summary>
									<ul>{#each b.warnings as w, i (i)}<li class="mono">{tBackupWarning(w, b.warning_codes?.[i])}</li>{/each}</ul>
								</details>
							{/if}
						</td>
						<td class="num mono muted">{b.size ? formatBytes(b.size) : ''}</td>
						<td class="ver">
							<span class="vs" data-v={vs}>
								{#if vs === 'ok'}<Check size={14} weight="bold" />{:else if vs === 'failed'}<Warning size={14} />{/if}
								{t(`backups.verify.${vs}` as MessageKey)}
							</span>
							{#if vs === 'failed' && b.verified?.error}<div class="sub err">{tSavedError(b.verified)}</div>{/if}
							{#if vs !== 'never' && b.verified}<div class="sub muted">{relativeTime(b.verified.at)}</div>{/if}
						</td>
						<td class="act"><Menu items={menuFor(b)} label={t('backups.actionsFor', { name: title(b) })} onpick={(k) => pick(b, k)} /></td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	<p class="space muted">
		{t('backups.summary', { n: rows.length, size: formatBytes(totalSize(rows)) })}
		{#if estimate}· {t('backups.estimate', { size: formatBytes(estimate) })}{/if}
		{#if settings}· {t('backups.keepsFree', { size: formatMb(settings.min_free_mb) })}{/if}
	</p>
{/if}

{#if cloudError || cloud?.ready}
	<section class="settings" aria-labelledby="bk-cloud">
		<h2 id="bk-cloud">{t('cloud.list')}</h2>
		{#if cloudError}
			<p class="note bad" role="alert">{cloudError}</p>
			<div><button type="button" class="btn" onclick={loadCloud}>{t('common.retry')}</button></div>
		{:else if !cloud?.backups.length}
			<p class="muted">{t('cloud.note')}</p>
		{:else}
			<ul class="clouds">
				{#each cloud.backups as c (c.id)}
					<li>
						<span>{formatDateTime(c.created_at)} <span class="muted mono">{formatBytes(c.size)}</span></span>
						<button type="button" class="btn sm" disabled={!need(instance.access, 'owner').ok || busyTask} title={need(instance.access, 'owner').ok ? '' : need(instance.access, 'owner').reason} onclick={() => simple(async () => watcher?.apply(await api.fetchCloud(id, c.id)))}>{t('cloud.fetch')}</button>
					</li>
				{/each}
			</ul>
		{/if}
	</section>
{/if}

<SyncCard {instance} ready={!!cloud?.ready} syncable={cloud?.sync ?? true} />
<LoanCard {instance} {watcher} />

<section class="settings" aria-labelledby="bk-set">
	<h2 id="bk-set">{t('backups.settings')}</h2>
	{#if !owns}
		<p class="note" role="note">{t('backups.settingsAdmin')}</p>
	{:else if settings}
		{#key id}<BackupSettingsForm {id} {settings} backups={rows} onsaved={(s) => (settings = s)} />{/key}
	{:else}
		<div class="skeleton" style="height:160px" aria-busy="true"></div>
	{/if}
</section>

<FormDialog
	bind:open={create}
	title={t('backups.create')}
	lead={instance.state === 'running' ? t('backups.createLeadHot') : t('backups.createLead')}
	fields={[
		{ key: 'name', label: t('backups.name'), optional: true, placeholder: t('backups.namePh'), hint: t('backups.nameHelp') },
		{ key: 'pinned', label: t('backups.pinThis'), type: 'checkbox', value: false, hint: t('backups.pinHelp') }
	]}
	submitLabel={t('backups.create')}
	busyLabel={t('backups.creating')}
	validate={(v) => (String(v.name).length > 80 ? { name: t('var.err.maxLen', { n: 80 }) } : {})}
	onsubmit={doCreate}
/>
<RestoreDialog bind:open={restoreOpen} {instance} backup={restoreFor} {watcher} />
<ConfirmDialog
	bind:open={deleteOpen}
	title={t('backups.deleteTitle')}
	body={t('backups.deleteBody', { name: deleteFor ? title(deleteFor) : '' })}
	confirmLabel={t('backups.delete')}
	onconfirm={() => simple(async () => deleteFor && (await api.deleteBackup(id, deleteFor.id), toast(t('backups.deleted')), await load()))}
/>

<style>
	.head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 12px 24px;
		flex-wrap: wrap;
		margin-bottom: 12px;
	}
	.perm {
		margin-bottom: 12px;
	}
	.perm:empty {
		display: none;
	}
	.nm {
		display: flex;
		align-items: center;
		gap: 6px;
	}
	.nm strong {
		font-weight: 500;
	}
	.pin {
		display: inline-flex;
		color: var(--accent-text);
	}
	.sub {
		font-size: 13px;
		margin-top: 2px;
	}
	.warns {
		margin-top: 4px;
		font-size: 13px;
		color: var(--warn-text);
	}
	.warns summary {
		cursor: pointer;
		display: inline-flex;
		align-items: center;
		gap: 4px;
		min-height: 28px;
	}
	.warns ul {
		margin: 4px 0 0;
		display: grid;
		gap: 2px;
		color: var(--muted);
		font-size: 12px;
	}
	.vs {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		font-size: 13px;
		color: var(--muted);
	}
	.vs[data-v='ok'] {
		color: var(--ok-text);
	}
	.vs[data-v='failed'] {
		color: var(--bad-text);
	}
	.act {
		width: 52px;
		text-align: right;
	}
	.backups td {
		vertical-align: top;
		padding-top: 10px;
		padding-bottom: 10px;
	}
	.space {
		margin-top: 10px;
		font-size: 13px;
	}
	.settings {
		margin-top: 32px;
		display: grid;
		gap: 12px;
	}
	.clouds {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 8px;
	}
	.clouds li {
		display: flex;
		flex-wrap: wrap;
		gap: 8px 16px;
		align-items: center;
		justify-content: space-between;
	}
	@media (max-width: 640px) {
		.ver {
			display: none;
		}
	}
</style>
