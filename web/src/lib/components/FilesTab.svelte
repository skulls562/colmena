<script lang="ts">
	import Archive from 'phosphor-svelte/lib/Archive';
	import CaretDown from 'phosphor-svelte/lib/CaretDown';
	import CaretUp from 'phosphor-svelte/lib/CaretUp';
	import FileIcon from 'phosphor-svelte/lib/File';
	import FileText from 'phosphor-svelte/lib/FileText';
	import FolderSimple from 'phosphor-svelte/lib/FolderSimple';
	import FolderPlus from 'phosphor-svelte/lib/FolderPlus';
	import LockSimple from 'phosphor-svelte/lib/LockSimple';
	import LinkSimple from 'phosphor-svelte/lib/LinkSimple';
	import Trash from 'phosphor-svelte/lib/Trash';
	import UploadSimple from 'phosphor-svelte/lib/UploadSimple';
	import CloudArrowDown from 'phosphor-svelte/lib/CloudArrowDown';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '#lib/api.ts';
	import { checkUpload, fileKind, filePerms, isArchive, mayHoldSecrets, sortEntries, suggestArchive, textVerdict, uploadConflicts, type Sort, type SortKey } from '#lib/files.ts';
	import { formatBytes, formatDateTime, relativeTime } from '#lib/format.ts';
	import { t, tSavedError, type MessageKey } from '#lib/i18n/index.ts';
	import { baseName, copyName, crumbs, join, normalize, parent, ROOT, validName, validPath } from '#lib/paths.ts';
	import { deny, hasRole, type Perm } from '#lib/perms.ts';
	import { can, errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import { restoring, visibleTasks } from '#lib/tasks.ts';
	import type { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { FileEntry, Instance, Listing, Task, UploadHandle } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import Dialog from './Dialog.svelte';
	import EmptyState from './EmptyState.svelte';
	import FileEditor from './FileEditor.svelte';
	import FormDialog, { type FormField, type FormValues } from './FormDialog.svelte';
	import Menu, { type MenuItem } from './Menu.svelte';
	import TaskStrip from './TaskStrip.svelte';
	import TrashDialog from './TrashDialog.svelte';

	let { instance, watcher }: { instance: Instance; watcher: TaskWatcher | null } = $props();
	const id = $derived(instance.id);

	const dir = $derived(normalize(page.url.searchParams.get('dir') ?? ROOT));
	const editing = $derived(page.url.searchParams.get('edit'));
	const role = $derived(session.user?.role);
	/** Quien solo puede mirar no ve archivos que pueden tener claves (el servidor responde 403): se atenúan. */
	const viewer = $derived(!!role && !hasRole(role, 'operator'));
	const lockedByRestore = $derived(!!watcher && restoring(watcher.list));
	const fp = $derived(filePerms(role, instance.secrets_set.length > 0, can.modifyOn(instance)));
	const write = $derived<Perm>(lockedByRestore ? deny(t('files.restoring')) : fp.write);

	let listing = $state<Listing | null>(null);
	let error = $state<string | null>(null);
	let loading = $state(false);
	let sort = $state<Sort>({ key: 'name', desc: false });
	let selected = $state<string[]>([]);
	let hidden = $state<Set<string>>(new Set());
	let seq = 0;

	const rows = $derived(sortEntries(listing?.entries ?? [], sort));
	const picked = $derived(rows.filter((r) => selected.includes(r.path)));
	const tasks = $derived(watcher ? visibleTasks(watcher.list, (k) => k.startsWith('file.'), hidden) : []);

	function navigate(patch: Record<string, string | null>) {
		const q = new URLSearchParams(page.url.searchParams.toString());
		q.set('tab', 'archivos');
		for (const [k, v] of Object.entries(patch)) {
			if (v === null || (k === 'dir' && v === ROOT)) q.delete(k);
			else q.set(k, v);
		}
		goto(`${page.url.pathname}?${q}`, { reset: false });
	}
	const setDir = (p: string) => navigate({ dir: p, edit: null });

	async function load() {
		const mine = ++seq;
		loading = true;
		error = null;
		try {
			const l = await api.listFiles(id, dir);
			if (mine !== seq) return;
			listing = l;
			selected = selected.filter((p) => l.entries.some((e) => e.path === p));
		} catch (e) {
			if (mine === seq) error = errorMessage(e);
		} finally {
			if (mine === seq) loading = false;
		}
	}
	$effect(() => {
		void dir;
		void id;
		selected = [];
		load();
	});
	// Al terminar una tarea de archivos, la carpeta puede haber cambiado.
	$effect(() => {
		if (!watcher) return;
		return watcher.onFinished((task) => {
			if (!task.kind.startsWith('file.') && task.kind !== 'backup_restore') return;
			if (task.status === 'done') toast(t('task.finished', { what: t(`task.${task.kind}` as MessageKey) }));
			else if (task.status === 'failed') toast(tSavedError(task) || t('task.status.failed'), 'error');
			load();
		});
	});

	/* ---------- Orden y selección ---------- */
	function sortBy(key: SortKey) {
		sort = sort.key === key ? { key, desc: !sort.desc } : { key, desc: key !== 'name' };
	}
	const ariaSort = (key: SortKey) => (sort.key === key ? (sort.desc ? 'descending' : 'ascending') : 'none');
	const allSelected = $derived(rows.length > 0 && picked.length === rows.length);
	function toggleAll() {
		selected = allSelected ? [] : rows.map((r) => r.path);
	}
	function toggle(p: string) {
		selected = selected.includes(p) ? selected.filter((x) => x !== p) : [...selected, p];
	}

	/* ---------- Subir ---------- */
	interface Upload {
		uid: number;
		label: string;
		loaded: number;
		total: number;
		state: 'sending' | 'done' | 'error';
		error: string;
		handle: UploadHandle | null;
	}
	let uploads = $state<Upload[]>([]);
	let uidSeq = 0;
	let picker: HTMLInputElement | undefined = $state();
	let dragging = $state(false);
	let dragDepth = 0;
	let replaceAsk = $state<{ files: File[]; names: string[] } | null>(null);
	let replaceOpen = $state(false);

	function offer(files: File[]) {
		if (!files.length) return;
		if (!write.ok) return toast(write.reason, 'error');
		const problem = checkUpload(files);
		if (problem) return toast(t(problem === 'many' ? 'files.uploadMany' : 'files.uploadBig'), 'error');
		const clash = uploadConflicts(files, listing?.entries ?? []);
		if (clash.length) {
			replaceAsk = { files, names: clash };
			replaceOpen = true;
		} else send(files, false);
	}
	function send(files: File[], overwrite: boolean) {
		const u: Upload = $state({ uid: ++uidSeq, label: files.length === 1 ? files[0].name : t('files.nFiles', { n: files.length }), loaded: 0, total: files.reduce((s, f) => s + f.size, 0), state: 'sending', error: '', handle: null });
		uploads = [...uploads, u];
		const target = dir;
		u.handle = api.upload(id, target, files, overwrite, (p) => {
			u.loaded = p.loaded;
			if (p.total) u.total = p.total;
		});
		u.handle.promise
			.then(() => {
				u.state = 'done';
				u.loaded = u.total;
				toast(t('files.uploaded', { name: u.label }));
				load();
				setTimeout(() => (uploads = uploads.filter((x) => x.uid !== u.uid)), 5000);
			})
			.catch((e) => {
				if (e instanceof ApiError && e.code === 'aborted') uploads = uploads.filter((x) => x.uid !== u.uid);
				else {
					u.state = 'error';
					u.error = errorMessage(e);
				}
			});
	}
	function onDrop(e: DragEvent) {
		e.preventDefault();
		dragging = false;
		dragDepth = 0;
		const files: File[] = [];
		let folders = 0;
		for (const it of [...(e.dataTransfer?.items ?? [])]) {
			if (it.kind !== 'file') continue;
			if (it.webkitGetAsEntry?.()?.isDirectory) folders++;
			else {
				const f = it.getAsFile();
				if (f) files.push(f);
			}
		}
		if (folders) toast(t('files.foldersNote'), 'error');
		offer(files);
	}
	const hasFiles = (e: DragEvent) => [...(e.dataTransfer?.types ?? [])].includes('Files');

	/* ---------- Acciones por fila ---------- */
	let form = $state<{ open: boolean; title: string; lead: string; fields: FormField[]; submit: string; validate?: (v: FormValues) => Record<string, string | undefined>; run: (v: FormValues) => Promise<void> }>({
		open: false,
		title: '',
		lead: '',
		fields: [],
		submit: '',
		run: async () => {}
	});
	function ask(title: string, lead: string, fields: FormField[], submit: string, run: (v: FormValues) => Promise<void>, validate?: (v: FormValues) => Record<string, string | undefined>) {
		form = { open: true, title, lead, fields, submit, run, validate };
	}
	const nameMsg = (e: ReturnType<typeof validName>) => (e ? t(`files.err.${e}`) : '');
	const pathMsg = (v: string, k: string) => {
		const e = validPath(v);
		return e ? { [k]: nameMsg(e) } : {};
	};

	function newFolder() {
		ask(t('files.newFolder'), t('files.inFolder', { dir: dir === ROOT ? t('files.root') : dir }), [{ key: 'name', label: t('files.name'), placeholder: 'mapas', mono: true }], t('files.create'), async (v) => {
			await api.mkdir(id, join(dir, String(v.name).trim()));
			toast(t('files.folderMade'));
			await load();
		}, (v) => (validName(String(v.name).trim()) ? { name: nameMsg(validName(String(v.name).trim())) } : {}));
	}
	function rename(e: FileEntry) {
		ask(t('files.rename'), t('files.renameLead'), [
			{ key: 'to', label: t('files.newPath'), value: e.path, mono: true, hint: t('files.newPathHint') },
			...(e.type === 'file' ? [{ key: 'overwrite', label: t('files.replaceExisting'), type: 'checkbox' as const, value: false, hint: t('files.replaceHint') }] : [])
		], t('files.rename'), async (v) => {
			await api.moveFile(id, { from: e.path, to: normalize(String(v.to)), overwrite: !!v.overwrite });
			await load();
		}, (v) => pathMsg(String(v.to), 'to'));
	}
	function copy(e: FileEntry) {
		const taken = new Set((listing?.entries ?? []).map((x) => x.name));
		ask(t('files.copy'), t('files.copyLead'), [{ key: 'to', label: t('files.copyTo'), value: join(parent(e.path), copyName(e.name, taken)), mono: true }], t('files.copy'), async (v) => {
			const task = await api.copyFile(id, { from: e.path, to: normalize(String(v.to)) });
			watcher?.apply(task);
		}, (v) => pathMsg(String(v.to), 'to'));
	}
	function compress(list: FileEntry[]) {
		ask(t('files.compress'), t('files.compressLead', { n: list.length }), [{ key: 'to', label: t('files.archiveName'), value: suggestArchive(dir, list.map((e) => e.name)), mono: true, hint: t('files.archiveHint') }], t('files.compress'), async (v) => {
			const task = await api.compress(id, { paths: list.map((e) => e.path), to: normalize(String(v.to)) });
			watcher?.apply(task);
			selected = [];
		}, (v) => {
			const p = pathMsg(String(v.to), 'to');
			return Object.keys(p).length ? p : /\.(zip|tar\.gz|tar\.zst)$/i.test(String(v.to)) ? {} : { to: t('files.archiveExt') };
		});
	}
	function extract(e: FileEntry) {
		ask(t('files.extract'), t('files.extractLead', { name: e.name }), [
			{ key: 'to', label: t('files.extractTo'), value: parent(e.path) === ROOT ? '' : parent(e.path), mono: true, optional: true, hint: t('files.extractHint') },
			{ key: 'overwrite', label: t('files.replaceExisting'), type: 'checkbox', value: false, hint: t('files.extractOverwriteHint') }
		], t('files.extract'), async (v) => {
			const to = String(v.to).trim();
			const task = await api.extract(id, { path: e.path, ...(to ? { to: normalize(to) } : {}), overwrite: !!v.overwrite });
			watcher?.apply(task);
		}, (v) => (String(v.to).trim() ? pathMsg(String(v.to), 'to') : {}));
	}
	function fetchUrl() {
		ask(t('files.fetch'), t('files.fetchLead'), [
			{ key: 'url', label: t('files.url'), placeholder: 'https://', mono: true, inputmode: 'url' },
			{ key: 'to', label: t('files.fetchTo'), mono: true, optional: true, placeholder: `${dir === ROOT ? '' : `${dir}/`}archivo.jar`, hint: t('files.fetchToHint') },
			{ key: 'sha256', label: t('files.sha'), mono: true, optional: true, hint: t('files.shaHint') },
			{ key: 'overwrite', label: t('files.replaceExisting'), type: 'checkbox', value: false },
			{ key: 'allow_private', label: t('files.allowPrivate'), type: 'checkbox', value: false, disabled: !fp.fetchPrivate.ok, reason: fp.fetchPrivate.ok ? t('files.allowPrivateHint') : fp.fetchPrivate.reason }
		], t('files.fetchGo'), async (v) => {
			const url = String(v.url).trim();
			const guess = baseName(new URL(url).pathname) || 'descarga';
			const to = String(v.to).trim() ? normalize(String(v.to)) : join(dir, guess);
			const task = await api.fetchUrl(id, { url, to, ...(String(v.sha256).trim() ? { sha256: String(v.sha256).trim() } : {}), overwrite: !!v.overwrite, ...(v.allow_private ? { allow_private: true } : {}) });
			watcher?.apply(task);
		}, (v) => {
			try {
				const u = new URL(String(v.url).trim());
				if (!/^https?:$/.test(u.protocol)) throw new Error();
			} catch {
				return { url: t('files.urlInvalid') };
			}
			if (String(v.sha256).trim() && !/^[a-f0-9]{64}$/i.test(String(v.sha256).trim())) return { sha256: t('files.shaInvalid') };
			return String(v.to).trim() ? pathMsg(String(v.to), 'to') : {};
		});
	}

	let trashAsk = $state<FileEntry[]>([]);
	let trashOpen = $state(false);
	function wantTrash(list: FileEntry[]) {
		trashAsk = list;
		trashOpen = true;
	}
	async function doTrash() {
		const list = trashAsk;
		let failed = 0;
		for (const e of list) {
			try {
				await api.trashFile(id, e.path);
			} catch (err) {
				failed++;
				toast(`${e.name}: ${errorMessage(err)}`, 'error');
			}
		}
		if (list.length > failed) toast(t('files.trashed', { n: list.length - failed }));
		selected = [];
		await load();
	}

	let large = $state<FileEntry | null>(null);
	let largeOpen = $state(false);
	function openEntry(e: FileEntry) {
		if (e.type === 'dir') return setDir(e.path);
		const v = textVerdict(e);
		if (v === 'binary' || v === 'toobig') {
			large = e;
			largeOpen = true;
		} else if (v === 'large') {
			large = e;
			largeOpen = true;
		} else navigate({ edit: e.path });
	}
	const largeVerdict = $derived(large ? textVerdict(large) : 'ok');

	function menuFor(e: FileEntry): MenuItem[] {
		const w = write;
		const items: MenuItem[] = [];
		if (e.type === 'file') items.push({ key: 'open', label: textVerdict(e) === 'binary' ? t('files.details') : w.ok ? t('files.open') : t('files.openRO') });
		items.push({ key: 'download', label: e.type === 'dir' ? t('files.downloadZip') : t('files.download'), disabled: !fp.download.ok, reason: fp.download.reason });
		items.push({ key: 'rename', label: t('files.renameMove'), disabled: !w.ok, reason: w.reason, separator: true });
		items.push({ key: 'copy', label: t('files.copy'), disabled: !w.ok, reason: w.reason });
		items.push({ key: 'compress', label: t('files.compress'), disabled: !w.ok, reason: w.reason });
		if (e.type === 'file' && isArchive(e.name)) items.push({ key: 'extract', label: t('files.extract'), disabled: !w.ok, reason: w.reason });
		items.push({ key: 'trash', label: t('files.toTrash'), disabled: !w.ok, reason: w.reason, danger: true, separator: true });
		return items;
	}
	function pick(e: FileEntry, key: string) {
		if (key === 'open') openEntry(e);
		else if (key === 'download') api.download({ kind: 'file', id, path: e.path });
		else if (key === 'rename') rename(e);
		else if (key === 'copy') copy(e);
		else if (key === 'compress') compress([e]);
		else if (key === 'extract') extract(e);
		else if (key === 'trash') wantTrash([e]);
	}

	let trashDialog = $state(false);
	async function cancel(task: Task) {
		try {
			await api.cancelTask(id, task.id);
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}

	const iconFor = (e: FileEntry) => ({ folder: FolderSimple, link: LinkSimple, archive: Archive, text: FileText, binary: FileIcon, other: FileIcon })[fileKind(e)];
</script>

{#if editing}
	<FileEditor {id} path={editing} {write} onclose={() => navigate({ edit: null })} onsaved={load} />
{:else}
	<div class="head">
		<nav class="crumbs" aria-label={t('files.path')}>
			<ol>
				{#each crumbs(dir) as c, i (c.path)}
					<li>
						{#if i === crumbs(dir).length - 1}
							<span aria-current="page">{c.name || t('files.root')}</span>
						{:else}
							<button class="link" onclick={() => setDir(c.path)}>{c.name || t('files.root')}</button><span class="sep" aria-hidden="true">/</span>
						{/if}
					</li>
				{/each}
			</ol>
		</nav>
		<div class="tools" role="group" aria-label={t('files.tools')}>
			<input bind:this={picker} class="sr-only" type="file" multiple tabindex="-1" aria-hidden="true" onchange={(e) => { offer([...(e.currentTarget.files ?? [])]); e.currentTarget.value = ''; }} />
			<button class="btn sm" disabled={!write.ok} title={write.reason} onclick={() => picker?.click()}><UploadSimple size={16} />{t('files.upload')}</button>
			<button class="btn sm" disabled={!write.ok} title={write.reason} onclick={newFolder}><FolderPlus size={16} />{t('files.newFolder')}</button>
			<button class="btn sm" disabled={!fp.fetch.ok || lockedByRestore} title={lockedByRestore ? write.reason : fp.fetch.reason} onclick={fetchUrl}><CloudArrowDown size={16} />{t('files.fetch')}</button>
			<button class="btn sm" onclick={() => (trashDialog = true)}><Trash size={16} />{t('files.trash')}</button>
		</div>
	</div>

	{#if !write.ok}<p class="note perm" role="note">{write.reason}</p>{/if}
	{#if !viewer && !fp.write.ok}<p class="note perm" role="note">{fp.write.reason}</p>{/if}
	{#if instance.secrets_set.length && !fp.download.ok}<p class="note perm" role="note">{fp.download.reason}</p>{/if}

	<TaskStrip {tasks} oncancel={cancel} ondismiss={(t) => (hidden = new Set([...hidden, t.id]))} />

	{#if uploads.length}
		<ul class="uploads" aria-label={t('files.uploads')}>
			{#each uploads as u (u.uid)}
				<li class="up" data-state={u.state}>
					<div class="uh">
						<span class="un">{u.label}</span>
						<span class="muted us mono">{u.state === 'sending' ? `${u.total ? Math.round((u.loaded / u.total) * 100) : 0}% · ${formatBytes(u.loaded)} / ${formatBytes(u.total)}` : u.state === 'done' ? t('files.uploadDone') : ''}</span>
						{#if u.state === 'sending'}<button class="btn sm" onclick={() => u.handle?.abort()}>{t('common.cancel')}</button>
						{:else}<button class="btn sm ghost" onclick={() => (uploads = uploads.filter((x) => x.uid !== u.uid))}>{t('common.close')}</button>{/if}
					</div>
					{#if u.state === 'sending'}<div class="progress" role="progressbar" aria-label={u.label} aria-valuemin="0" aria-valuemax="100" aria-valuenow={u.total ? Math.round((u.loaded / u.total) * 100) : 0}><i style="width:{u.total ? (u.loaded / u.total) * 100 : 0}%"></i></div>{/if}
					{#if u.state === 'error'}<p class="err" role="alert">{u.error}</p>{/if}
				</li>
			{/each}
		</ul>
	{/if}

	{#if picked.length}
		<div class="sel" role="region" aria-label={t('files.selection')}>
			<strong>{t('files.nSelected', { n: picked.length })}</strong>
			<button class="btn sm" disabled={!write.ok} title={write.reason} onclick={() => compress(picked)}>{t('files.compress')}</button>
			<button class="btn sm danger" disabled={!write.ok} title={write.reason} onclick={() => wantTrash(picked)}>{t('files.toTrash')}</button>
			<button class="btn sm ghost" onclick={() => (selected = [])}>{t('files.clearSel')}</button>
		</div>
	{/if}

	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		class="zone card"
		class:drag={dragging}
		aria-busy={loading}
		ondragenter={(e) => { if (hasFiles(e)) { e.preventDefault(); dragDepth++; dragging = true; } }}
		ondragover={(e) => { if (hasFiles(e)) { e.preventDefault(); if (e.dataTransfer) e.dataTransfer.dropEffect = write.ok ? 'copy' : 'none'; } }}
		ondragleave={() => { if (--dragDepth <= 0) { dragging = false; dragDepth = 0; } }}
		ondrop={onDrop}
	>
		{#if dragging}
			<div class="drop" aria-hidden="true"><strong>{write.ok ? t('files.dropHere', { dir: dir === ROOT ? t('files.root') : dir }) : write.reason}</strong></div>
		{/if}
		{#if error}
			<EmptyState tone="error" title={t('files.errorTitle')} body={error}>
				{#if dir !== ROOT}<button class="btn" onclick={() => setDir(ROOT)}>{t('files.goRoot')}</button>{/if}
				<button class="btn" onclick={load}>{t('common.retry')}</button>
			</EmptyState>
		{:else if !listing}
			<div class="skeleton" style="height:260px" aria-hidden="true"></div>
		{:else if !rows.length}
			<div class="empty">
				<p><strong>{t('files.emptyTitle')}</strong></p>
				<p class="muted">{write.ok ? t('files.emptyBody') : t('files.emptyBodyRO')}</p>
				{#if dir !== ROOT}<button class="btn sm" onclick={() => setDir(parent(dir))}>{t('files.up')}</button>{/if}
			</div>
		{:else}
			<table class="tbl files">
				<caption class="sr-only">{t('files.caption', { dir: dir === ROOT ? t('files.root') : dir })}</caption>
				<thead>
					<tr>
						<th class="chk"><input type="checkbox" checked={allSelected} indeterminate={picked.length > 0 && !allSelected} aria-label={t('files.selectAll')} onchange={toggleAll} /></th>
						{#each [['name', 'files.name'], ['size', 'files.size'], ['modified', 'files.modified']] as [k, label] (k)}
							<th class={k === 'size' ? 'num' : k === 'modified' ? 'mod' : ''} aria-sort={ariaSort(k as SortKey)}>
								<button class="th" onclick={() => sortBy(k as SortKey)}>{t(label as never)}{#if sort.key === k}{#if sort.desc}<CaretDown size={12} />{:else}<CaretUp size={12} />{/if}{/if}</button>
							</th>
						{/each}
						<th class="act"><span class="sr-only">{t('files.actions')}</span></th>
					</tr>
				</thead>
				<tbody>
					{#if dir !== ROOT}
						<tr class="upper"><td></td><td colspan="4"><button class="link name" onclick={() => setDir(parent(dir))}><FolderSimple size={18} />..</button></td></tr>
					{/if}
					{#each rows as e (e.path)}
						{@const Icon = iconFor(e)}
						{@const hush = viewer && mayHoldSecrets(e)}
						<tr class:sel={selected.includes(e.path)} class:hush>
							<td class="chk"><input type="checkbox" checked={selected.includes(e.path)} aria-label={t('files.select', { name: e.name })} onchange={() => toggle(e.path)} /></td>
							<td>
								<button class="link name" onclick={() => openEntry(e)} title={hush ? t('files.secretHint') : e.path}><Icon size={18} weight={e.type === 'dir' ? 'fill' : 'regular'} /><span>{e.name}</span>{#if hush}<LockSimple size={14} aria-hidden="true" /><span class="sr-only">{t('files.secretHint')}</span>{/if}</button>
							</td>
							<td class="num mono muted">{e.type === 'dir' ? '' : formatBytes(e.size)}</td>
							<td class="mod muted" title={formatDateTime(e.modified_at)}>{relativeTime(e.modified_at)}</td>
							<td class="act"><Menu items={menuFor(e)} label={t('files.actionsFor', { name: e.name })} onpick={(k) => pick(e, k)} /></td>
						</tr>
					{/each}
				</tbody>
			</table>
			{#if listing.truncated}<p class="note warn trunc">{t('files.truncated')}</p>{/if}
		{/if}
	</div>
	<p class="hint dropnote">{write.ok ? t('files.dropHint') : ''}</p>
{/if}

<FormDialog bind:open={form.open} title={form.title} lead={form.lead} fields={form.fields} submitLabel={form.submit} validate={form.validate} onsubmit={form.run} />

<ConfirmDialog
	bind:open={trashOpen}
	title={t('files.trashTitle', { n: trashAsk.length })}
	body={trashAsk.length === 1 ? t('files.trashBodyOne', { name: trashAsk[0]?.name ?? '' }) : t('files.trashBodyMany', { n: trashAsk.length })}
	confirmLabel={t('files.toTrash')}
	onconfirm={doTrash}
/>

<Dialog bind:open={replaceOpen} label={t('files.replaceTitle')}>
	<div class="dlg">
		<h2>{t('files.replaceTitle')}</h2>
		<p class="muted">{t('files.replaceBody')}</p>
		<ul class="names mono">{#each replaceAsk?.names ?? [] as n (n)}<li>{n}</li>{/each}</ul>
		<div class="drow">
			<button class="btn" onclick={() => (replaceOpen = false)}>{t('common.cancel')}</button>
			<button class="btn danger solid" onclick={() => { replaceOpen = false; if (replaceAsk) send(replaceAsk.files, true); }}>{t('files.replaceGo')}</button>
		</div>
	</div>
</Dialog>

<Dialog bind:open={largeOpen} label={large?.name ?? ''}>
	{#if large}
		<div class="dlg">
			<h2>{large.name}</h2>
			<p class="muted">{largeVerdict === 'binary' ? t('files.binaryBody', { size: formatBytes(large.size) }) : largeVerdict === 'toobig' ? t('files.tooBigBody', { size: formatBytes(large.size) }) : t('files.largeBody', { size: formatBytes(large.size) })}</p>
			<div class="drow">
				<button class="btn" onclick={() => (largeOpen = false)}>{t('common.close')}</button>
				<button class="btn" disabled={!fp.download.ok} title={fp.download.reason} onclick={() => { largeOpen = false; if (large) api.download({ kind: 'file', id, path: large.path }); }}>{t('files.download')}</button>
				{#if largeVerdict === 'large'}<button class="btn primary" onclick={() => { largeOpen = false; if (large) navigate({ edit: large.path }); }}>{t('files.openAnyway')}</button>{/if}
			</div>
		</div>
	{/if}
</Dialog>

<TrashDialog bind:open={trashDialog} {id} {watcher} canRestore={write} canEmpty={lockedByRestore ? deny(t('files.restoring')) : fp.emptyTrash} onchanged={load} />

<style>
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px 16px;
		flex-wrap: wrap;
		margin-bottom: 12px;
	}
	.crumbs ol {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px;
		font-family: var(--mono);
		font-size: 14px;
	}
	.crumbs li {
		display: inline-flex;
		align-items: center;
		gap: 2px;
	}
	.sep {
		color: var(--dim);
		padding: 0 2px;
	}
	.crumbs [aria-current] {
		color: var(--text);
		font-weight: 500;
	}
	.link {
		background: none;
		border: 0;
		padding: 0 4px;
		min-height: 32px;
		color: var(--accent-text);
		cursor: pointer;
		font: inherit;
		border-radius: var(--r-ctl);
	}
	.link:hover {
		text-decoration: underline;
	}
	.tools {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
	}
	.perm {
		margin-bottom: 10px;
	}
	.uploads {
		display: grid;
		gap: 8px;
		margin-bottom: 12px;
	}
	.up {
		display: grid;
		gap: 8px;
		padding: 10px 12px;
		border: 1px solid var(--rule);
		border-left: 3px solid var(--accent);
		border-radius: var(--r-ctl);
		background: var(--card);
	}
	.up[data-state='done'] {
		border-left-color: var(--ok);
	}
	.up[data-state='error'] {
		border-left-color: var(--bad);
	}
	.uh {
		display: flex;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.un {
		font-weight: 500;
		font-size: 14px;
		overflow-wrap: anywhere;
	}
	.us {
		font-size: 13px;
		flex: 1 1 140px;
	}
	.sel {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
		padding: 8px 12px;
		margin-bottom: 8px;
		border: 1px solid var(--edge);
		border-radius: var(--r-ctl);
		background: var(--control);
		font-size: 14px;
	}
	.sel strong {
		font-weight: 500;
		margin-right: 4px;
	}
	.zone {
		position: relative;
		overflow: visible;
	}
	.zone.drag {
		outline: 2px dashed var(--accent);
		outline-offset: -2px;
	}
	.drop {
		position: absolute;
		inset: 0;
		z-index: 5;
		display: grid;
		place-items: center;
		text-align: center;
		padding: 16px;
		background: color-mix(in srgb, var(--canvas) 86%, transparent);
		border-radius: var(--r-card);
		color: var(--accent-text);
		pointer-events: none;
	}
	.empty {
		display: grid;
		justify-items: center;
		gap: 6px;
		text-align: center;
		padding: 40px 16px;
	}
	.files .chk {
		width: 44px;
		padding-right: 0;
	}
	.files .act {
		width: 52px;
		text-align: right;
	}
	.files .mod {
		white-space: nowrap;
	}
	.th {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		background: none;
		border: 0;
		padding: 4px 0;
		min-height: 32px;
		color: inherit;
		font: inherit;
		cursor: pointer;
	}
	.th:hover {
		color: var(--text);
	}
	th.num .th {
		justify-content: flex-end;
		width: 100%;
	}
	.name {
		display: inline-flex;
		align-items: center;
		gap: 10px;
		min-height: 40px;
		padding: 0;
		color: var(--text);
		text-align: left;
		overflow-wrap: anywhere;
	}
	.name span {
		min-width: 0;
	}
	tr.hush .name {
		color: var(--muted);
	}
	tr.sel td {
		background: color-mix(in srgb, var(--accent) 7%, transparent);
	}
	tbody tr:hover td {
		background: color-mix(in srgb, var(--text) 2%, transparent);
	}
	.trunc {
		margin: 8px;
	}
	.dropnote {
		margin-top: 8px;
	}
	.dropnote:empty {
		display: none;
	}
	.dlg {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.drow {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
		flex-wrap: wrap;
	}
	.names {
		max-height: 160px;
		overflow: auto;
		overscroll-behavior: none;
		padding: 8px 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		background: var(--well);
		font-size: 13px;
	}
	@media (max-width: 640px) {
		.mod {
			display: none;
		}
		.tools .btn {
			flex: 1 1 calc(50% - 6px);
		}
	}
</style>
