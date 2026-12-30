<!-- Refero 96a95e41-7c23-4cf7-85fd-2485e62dbe26 (Linear): fondo atenuado del <dialog>, en Dialog.svelte; botones .btn de Axiom 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 en app.css. Sin otro bloque copiado. -->
<script lang="ts">
	import Help from '../Help.svelte';
	import Copy from 'phosphor-svelte/lib/Copy';
	import DownloadSimple from 'phosphor-svelte/lib/DownloadSimple';
	import Trash from 'phosphor-svelte/lib/Trash';
	import UploadSimple from 'phosphor-svelte/lib/UploadSimple';
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.ts';
	import { focusHeading } from '#lib/focus.ts';
	import { formatBytes } from '#lib/format.ts';
	import { t, tSavedError, tWorldNote, tWorldProblem, type MessageKey } from '#lib/i18n/index.ts';
	import type { McChangedWorlds, McDatapack, McWorld, McWorldUploadHandle } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ComingSoon from '../ComingSoon.svelte';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import Dialog from '../Dialog.svelte';
	import EmptyState from '../EmptyState.svelte';

	let { inst }: { inst: Instance } = $props();
	let worlds = $state<McWorld[] | null>(null);
	let nextSeed = $state('');
	let seedDraft = $state('');
	let savingSeed = $state(false);
	let fallback = $state(false);
	let error = $state<string | null>(null);
	let lastNotes = $state<string[]>([]);
	let lastBackup = $state('');

	let reset = $state<{ open: boolean; world: string; seed: string; dropPacks: boolean }>({ open: false, world: '', seed: '', dropPacks: false });
	let dimReset = $state<{ open: boolean; world: string; dim: string }>({ open: false, world: '', dim: '' });
	let dpRemove = $state<{ open: boolean; world: string; pack: string }>({ open: false, world: '', pack: '' });

	let uploadActivate = $state(true);
	let uploadPct = $state<number | null>(null);
	let uploadHandle = $state<McWorldUploadHandle<McChangedWorlds> | null>(null);
	let uploadPending = $state<{ world: string; file: File } | null>(null);
	let replaceDialog = $state(false);
	/** Lo que dijo el servidor al avisar de que ya existe: nombra el mundo (o el datapack) que se sustituiría. */
	let replaceMsg = $state('');
	let dpReplaceMsg = $state('');

	let dpPct = $state<number | null>(null);
	let dpPending = $state<{ world: string; file: File } | null>(null);
	let dpReplaceDialog = $state(false);

	let worldFileInput: HTMLInputElement | undefined = $state();
	let dpFileInput: HTMLInputElement | undefined = $state();
	let dpTargetWorld = $state('');
	let uploadTargetWorld = $state('');

	function applyView(v: { worlds: McWorld[]; next_seed: string }) {
		worlds = v.worlds;
		nextSeed = v.next_seed;
		seedDraft = v.next_seed;
	}

	async function load() {
		try {
			applyView(await api.mcWorlds(inst.id));
			fallback = false;
			error = null;
		} catch (e) {
			const status = (e as { status?: number }).status;
			if (status === 404 || status === 501) {
				try {
					const ov = await api.mcOverview(inst.id);
					worlds = [{ name: ov.world.name, size_bytes: ov.world.size_bytes, seed: ov.world.seed, active: true, datapacks: [] }];
					fallback = true;
				} catch (e2) {
					error = errorMessage(e2);
				}
			} else error = errorMessage(e);
		}
	}
	onMount(load);

	function handleChanged(r: McChangedWorlds, msg: string) {
		applyView(r);
		lastBackup = r.backup;
		lastNotes = r.notes;
		toast(msg);
	}

	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast(t('mc.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}

	async function saveSeed(e: SubmitEvent) {
		e.preventDefault();
		if (savingSeed) return;
		savingSeed = true;
		try {
			const r = await api.mcWorldSeed(inst.id, seedDraft.trim());
			nextSeed = r.next_seed;
			seedDraft = r.next_seed;
			toast(t('mc.wd.nextSeedSaved'));
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			savingSeed = false;
		}
	}

	async function doReset() {
		try {
			const r = await api.mcWorldReset(inst.id, {
				name: reset.world,
				...(reset.seed.trim() ? { seed: reset.seed.trim() } : {}),
				...(reset.dropPacks ? { drop_datapacks: true } : {})
			});
			handleChanged(r, t('mc.wd.resetDone'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}

	async function doDimReset() {
		try {
			const r = await api.mcWorldReset(inst.id, { name: dimReset.world, dimension: dimReset.dim });
			handleChanged(r, t('mc.wd.resetDone'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}

	function pickWorldFile(worldName: string) {
		uploadTargetWorld = worldName;
		worldFileInput?.click();
	}

	async function startWorldUpload(file: File, replace: boolean, name?: string) {
		// El servidor avisa con un 409 que nombra el mundo, pero si responde antes de leer un archivo grande el navegador solo ve un corte de red:
		// con el mundo de destino ya conocido se pide la confirmación antes de enviar nada, con el mismo texto.
		const target = replace || fallback ? undefined : worlds?.find((w) => (name ? w.name === name : w.active) && w.exists !== false);
		if (target) {
			uploadPending = { world: name ?? '', file };
			replaceMsg = t('mc.wd.willReplace', { name: target.name });
			replaceDialog = true;
			return;
		}
		uploadPct = 0;
		const h = api.mcWorldUpload(
			inst.id,
			file,
			{ ...(name ? { name } : {}), replace, activate: uploadActivate },
			(p) => (uploadPct = p.total ? Math.round((p.loaded / p.total) * 100) : 0)
		);
		uploadHandle = h;
		try {
			const r = await h.promise;
			handleChanged(r, t('mc.wd.uploadDone'));
		} catch (e) {
			if (e instanceof ApiError && e.code === 'aborted') return;
			if (e instanceof ApiError && e.status === 409 && e.field === 'replace') {
				uploadPending = { world: name ?? '', file };
				replaceMsg = tSavedError(e.message);
				replaceDialog = true;
				return;
			}
			toast(errorMessage(e), 'error');
		} finally {
			uploadHandle = null;
			uploadPct = null;
		}
	}

	function onWorldFile(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		startWorldUpload(file, false, uploadTargetWorld || undefined);
	}

	function pickDatapack(worldName: string) {
		dpTargetWorld = worldName;
		dpFileInput?.click();
	}

	async function startDatapackUpload(world: string, file: File, replace: boolean) {
		dpPct = 0;
		try {
			const r = await api.mcDatapackAdd(inst.id, world, file, replace, (p) => (dpPct = p.total ? Math.round((p.loaded / p.total) * 100) : 0)).promise;
			toast(r.restart_required ? t('mc.wd.dpAddedRestart') : t('mc.wd.dpAdded'));
			await load();
		} catch (e) {
			if (e instanceof ApiError && e.status === 409 && e.field === 'replace') {
				dpPending = { world, file };
				dpReplaceMsg = tSavedError(e.message);
				dpReplaceDialog = true;
				return;
			}
			toast(errorMessage(e), 'error');
		} finally {
			dpPct = null;
		}
	}

	function onDpFile(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file || !dpTargetWorld) return;
		startDatapackUpload(dpTargetWorld, file, false);
	}

	async function doRemovePack() {
		try {
			await api.mcDatapackRemove(inst.id, dpRemove.world, dpRemove.pack);
			toast(t('mc.wd.dpRemoved'));
			await load();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}

	const dimLabel = (id: string) =>
		id === 'overworld' || id === 'nether' || id === 'end' ? t(`mc.wd.dim.${id}` as MessageKey) : id;
	const packsOf = (w: McWorld): McDatapack[] => w.packs ?? [];
	const stopped = $derived(inst.state === 'stopped' || inst.state === 'crashed');
	let resetTyped = $state('');
	const resetOk = $derived(reset.world !== '' && resetTyped.trim() === reset.world);
	$effect(() => {
		if (reset.open) resetTyped = '';
	});
</script>

<input bind:this={worldFileInput} type="file" accept=".zip,.tar.gz,.tgz,.tar.zst" hidden onchange={onWorldFile} />
<input bind:this={dpFileInput} type="file" accept=".zip" hidden onchange={onDpFile} />

{#if error}
	<EmptyState tone="error" title={t('mc.wd.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !worlds}
	<div class="skeleton" style="height:200px"></div>
{:else}
	<div class="wd">
		{#if fallback}<ComingSoon title={t('mc.wd.soonTitle')} body={t('mc.wd.soonBody')} />{/if}

		{#if lastBackup || lastNotes.length}
			<div class="note">
				{#if lastBackup}<p class="mono">{t('mc.wd.backupNote', { id: lastBackup })}</p>{/if}
				{#each lastNotes as n, i (i)}<p>{tWorldNote(n)}</p>{/each}
			</div>
		{/if}

		{#if !fallback}
			<form class="seedbox" onsubmit={saveSeed}>
				<div class="field">
					<div class="shead"><label for="next-seed">{t('mc.wd.nextSeed')}</label><Help topic={t('mc.wd.nextSeed')} text={t('mc.wd.nextSeedHelp')} /></div>
					<input id="next-seed" class="input mono" bind:value={seedDraft} placeholder={t('mc.wd.nextSeedPh')} autocomplete="off" spellcheck="false" disabled={!can.act(inst, 'files')} />
				</div>
				<button class="btn sm" type="submit" disabled={!can.act(inst, 'files') || savingSeed || seedDraft.trim() === nextSeed}>{t('mc.wd.nextSeedSave')}</button>
			</form>
		{/if}

		{#each worlds as w (w.name)}
			<section class="world">
				<div class="whead">
					<div>
						<h3>{w.name}</h3>
						<p class="muted small">
							{w.active ? t('mc.wd.active') : t('mc.wd.saved')}
							{#if w.exists === false} · {t('mc.wd.notCreated')}{/if}
							· <span class="mono">{formatBytes(w.size_bytes)}</span>
						</p>
						{#if w.problem}<p class="warnt">{tWorldProblem(w.problem)}</p>{/if}
					</div>
				</div>
				<dl>
					{#if w.mc_version}
						<div><dt>{t('mc.wd.mcVersion')}</dt><dd class="mono">{w.mc_version}</dd></div>
					{/if}
					<div>
						<dt>{t('mc.ov.seed')}</dt>
						<dd class="mono">{w.seed ?? '-'}{#if w.seed} <button class="btn sm icon ghost" aria-label={t('mc.ov.copySeed')} onclick={() => copy(w.seed!)}><Copy size={14} /></button>{/if}</dd>
					</div>
				</dl>

				{#if w.dimensions?.length}
					<div class="subsec">
						<h4>{t('mc.wd.dimensions')}</h4>
						<ul class="list">
							{#each w.dimensions as d (d.id)}
								<li>
									<span>{dimLabel(d.id)}</span>
									<span class="right">
										<span class="mono dim small">{formatBytes(d.size_bytes)}</span>
										{#if d.id !== 'overworld'}
											<button
												class="btn sm tall ghost danger-txt"
												disabled={fallback || !stopped || !can.owns(inst)}
												onclick={() => (dimReset = { open: true, world: w.name, dim: d.id })}
											>{t('mc.wd.dimReset')}</button>
										{/if}
									</span>
								</li>
							{/each}
						</ul>
					</div>
				{/if}

				<div class="subsec">
					<div class="subhead">
						<h4>{t('mc.wd.datapacks')}</h4>
						<button class="btn sm" disabled={fallback || !can.modifyOn(inst) || dpPct !== null} title={can.act(inst, 'files') && !can.modifyOn(inst) ? t('perm.needModify') : undefined} onclick={() => pickDatapack(w.name)}>
							<UploadSimple size={15} />{dpPct !== null ? `${dpPct}%` : t('mc.wd.addPackPick')}
						</button>
					</div>
					{#if packsOf(w).length}
						<ul class="list">
							{#each packsOf(w) as p (p.file)}
								<li>
									<div class="dpinfo">
										<strong class="mono">{p.file}</strong>
										{#if p.description}<span class="hint">{p.description}</span>{/if}
										{#if p.problem}<span class="warnt">{tWorldProblem(p.problem)}</span>{/if}
									</div>
									<span class="right">
										{#if p.enabled !== undefined}
											<span class="dim small">{p.enabled ? t('mc.wd.dpEnabled') : t('mc.wd.dpDisabled')}</span>
										{/if}
										<span class="mono dim small">{formatBytes(p.size_bytes)}</span>
										<button
											class="btn sm tall icon ghost danger-txt"
											aria-label={t('mc.wd.dpRemove')}
											disabled={fallback || !can.modifyOn(inst)}
											onclick={() => (dpRemove = { open: true, world: w.name, pack: p.file })}
										><Trash size={15} /></button>
									</span>
								</li>
							{/each}
						</ul>
					{:else if w.datapacks.length}
						<p class="small muted">{w.datapacks.join(', ')}</p>
					{:else}
						<p class="small dim">{fallback ? t('mc.wd.unknown') : t('mc.wd.noDatapacks')}</p>
					{/if}
				</div>

				<div class="acts">
					<div class="act">
						<div class="actinfo">
							<div class="shead"><strong>{t('mc.wd.upload')}</strong><Help topic={t('mc.wd.upload')} text={t('mc.wd.uploadHelp')} /></div>
							{#if !fallback}
								<div class="opts">
									<label class="check"><input type="checkbox" bind:checked={uploadActivate} /><span>{t('mc.wd.uploadActivate')}</span></label>
								</div>
							{/if}
							{#if uploadPct !== null}
								<div class="upprog">
									<div class="progress"><i style="width:{uploadPct}%"></i></div>
									<span class="mono small">{uploadPct}%</span>
									<button class="btn sm ghost" onclick={() => uploadHandle?.abort()}>{t('mc.wd.uploadCancel')}</button>
								</div>
							{/if}
						</div>
						<button class="btn sm" disabled={fallback || !stopped || !can.owns(inst) || uploadPct !== null} onclick={() => pickWorldFile(w.active ? '' : w.name)}>
							<UploadSimple size={15} />{fallback ? t('mc.wd.soon') : t('mc.wd.uploadPick')}
						</button>
					</div>

					<div class="act">
						<div class="shead"><strong>{t('mc.wd.download')}</strong><Help topic={t('mc.wd.download')} text={t('wd.downloadHot')} /></div>
						<button class="btn sm" disabled={fallback || !(stopped || inst.state === 'running') || !can.act(inst, 'files') || w.exists === false} onclick={() => api.mcWorldDownload(inst.id, w.name)}>
							<DownloadSimple size={15} />{fallback ? t('mc.wd.soon') : t('mc.wd.downloadBtn')}
						</button>
					</div>

					<div class="act danger">
						<div>
							<strong>{t('mc.wd.reset')}</strong>
							<p class="hint">{t('mc.wd.resetHelp')}</p>
							{#if !stopped && !fallback}<p class="warnt">{t('mc.wd.stopFirst')}</p>{/if}
						</div>
						<button class="btn sm tall danger" disabled={fallback || !stopped || !can.owns(inst)} onclick={() => (reset = { open: true, world: w.name, seed: '', dropPacks: false })}>
							{fallback ? t('mc.wd.soon') : t('mc.wd.resetBtn')}
						</button>
					</div>
				</div>
			</section>
		{/each}
	</div>
{/if}

<Dialog bind:open={reset.open} label={t('mc.wd.resetTitle', { name: reset.world })}>
	<form
		class="dlg"
		onsubmit={async (e) => {
			e.preventDefault();
			if (!resetOk) return;
			reset.open = false;
			await doReset();
		}}
	>
		<h2 {@attach focusHeading}>{t('mc.wd.resetTitle', { name: reset.world })}</h2>
		<p class="muted">{t('mc.wd.resetBody')}</p>
		<div class="field">
			<label for="reset-seed">{t('mc.wd.resetSeed')}</label>
			<input id="reset-seed" class="input mono" bind:value={reset.seed} placeholder={t('mc.wd.nextSeedPh')} autocomplete="off" />
		</div>
		<label class="check"><input type="checkbox" bind:checked={reset.dropPacks} /><span>{t('mc.wd.resetDropPacks')}</span></label>
		<div class="field">
			<label for="reset-confirm">{t('confirm.type', { name: reset.world })}</label>
			<input id="reset-confirm" class="input mono" bind:value={resetTyped} autocomplete="off" spellcheck="false" />
		</div>
		<div class="drow">
			<button type="button" class="btn" onclick={() => (reset.open = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn danger solid" disabled={!resetOk}>{t('mc.wd.resetBtn')}</button>
		</div>
	</form>
</Dialog>

<ConfirmDialog
	bind:open={dimReset.open}
	title={t('mc.wd.dimResetTitle', { dim: dimLabel(dimReset.dim), name: dimReset.world })}
	body={t('mc.wd.dimResetBody')}
	confirmLabel={t('mc.wd.dimReset')}
	onconfirm={doDimReset}
/>

<ConfirmDialog
	bind:open={dpRemove.open}
	title={t('mc.wd.dpRemoveTitle', { name: dpRemove.pack })}
	body={t('mc.wd.dpRemoveBody')}
	confirmLabel={t('mc.wd.dpRemove')}
	onconfirm={doRemovePack}
/>

<ConfirmDialog
	bind:open={replaceDialog}
	title={t('mc.wd.uploadReplaceTitle')}
	body={replaceMsg ? t('mc.wd.uploadReplaceNamed', { msg: replaceMsg }) : t('mc.wd.uploadReplaceConfirm')}
	confirmLabel={t('mc.wd.replaceGo')}
	onconfirm={() => {
		const p = uploadPending;
		uploadPending = null;
		if (p) startWorldUpload(p.file, true, p.world || undefined);
	}}
/>

<ConfirmDialog
	bind:open={dpReplaceDialog}
	title={t('mc.wd.addPack')}
	body={dpReplaceMsg ? t('mc.wd.dpReplaceNamed', { msg: dpReplaceMsg }) : t('mc.wd.dpReplace')}
	confirmLabel={t('mc.wd.addPackPick')}
	onconfirm={() => {
		const p = dpPending;
		dpPending = null;
		if (p) startDatapackUpload(p.world, p.file, true);
	}}
/>

<style>
	.wd {
		display: grid;
		gap: 20px;
		max-width: 760px;
	}
	.seedbox {
		display: flex;
		gap: 12px;
		align-items: flex-end;
		flex-wrap: wrap;
		padding: 14px 16px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
	}
	.seedbox .field {
		flex: 1 1 260px;
	}
	.world {
		display: grid;
		gap: 14px;
	}
	h3 {
		font-size: 18px;
	}
	h4 {
		font-size: 13px;
		font-weight: 500;
		color: var(--muted);
		margin: 0;
	}
	.small {
		font-size: 13px;
	}
	dl {
		margin: 0;
		display: grid;
		border-top: 1px solid var(--rule);
	}
	dl > div {
		display: flex;
		justify-content: space-between;
		gap: 16px;
		align-items: center;
		padding: 10px 0;
		border-bottom: 1px solid var(--rule);
		font-size: 14px;
	}
	dt {
		color: var(--dim);
	}
	dd {
		margin: 0;
		text-align: right;
		overflow-wrap: anywhere;
	}
	.subsec {
		display: grid;
		gap: 8px;
	}
	.subhead {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
	}
	.list {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.list li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		padding: 10px 14px;
		border-bottom: 1px solid var(--rule);
		font-size: 14px;
	}
	.list li:last-child {
		border-bottom: 0;
	}
	.dpinfo {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.dpinfo strong {
		font-weight: 500;
		font-size: 13px;
		overflow-wrap: anywhere;
	}
	.right {
		display: inline-flex;
		align-items: center;
		gap: 10px;
		flex: none;
	}
	.danger-txt {
		color: var(--bad-text);
	}
	.acts {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.act {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 16px;
		padding: 14px 16px;
		border-bottom: 1px solid var(--rule);
		flex-wrap: wrap;
	}
	.act:last-child {
		border-bottom: 0;
	}
	.actinfo {
		display: grid;
		gap: 6px;
		flex: 1 1 280px;
	}
	.opts {
		display: flex;
		gap: 16px;
		flex-wrap: wrap;
	}
	.upprog {
		display: flex;
		align-items: center;
		gap: 10px;
	}
	.upprog .progress {
		flex: 1;
	}
	.act strong {
		font-weight: 500;
		font-size: 14px;
	}
	.act.danger strong {
		color: var(--bad-text);
	}
	.warnt {
		font-size: 13px;
		color: var(--warn-text);
		margin-top: 2px;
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
		margin-top: 4px;
	}
</style>
