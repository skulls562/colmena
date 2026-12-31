<!-- Refero 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 (Axiom): .card «Raised card», .btn de consola y las curvas --ease, todo de app.css. Sin otro bloque copiado. -->
<script lang="ts">
	import Help from '../Help.svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { isPlanChanged, isRateLimited, rateWait } from '#lib/errors.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, tUpdateChange, tUpdateError, tUpdateNote, tUpdateRevertNote, tUpdateRisk, tUpdateTitle, type MessageKey } from '#lib/i18n/index.ts';
	import { revertConfirmation } from '#lib/minecraft/guards.ts';
	import { createFollower, hasUpdateInFlight, updateOutcome } from '#lib/minecraft/taskFollow.ts';
	import type { McUpdateEntry, McUpdatePreview, McUpdateRequest, McUpdatesView, McVersion } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance, Task } from '#lib/types.ts';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';
	import McTaskLive from './McTaskLive.svelte';

	let { inst }: { inst: Instance } = $props();

	let view = $state<McUpdatesView | null>(null);
	let versions = $state<McVersion[]>([]);
	let error = $state<string | null>(null);

	let targetVersion = $state('');
	let removeStuck = $state(false);
	let previewing = $state(false);
	let preview = $state<McUpdatePreview | null>(null);
	let previewReq = $state<McUpdateRequest | null>(null);
	let accepted = $state<Record<string, boolean>>({});
	let autoRevert = $state(true);
	let applying = $state(false);
	let reverting = $state<{ open: boolean; entry: McUpdateEntry | null }>({ open: false, entry: null });
	let active = $state<Task[]>([]);

	// Mientras haya una actualización o una marcha atrás en curso se sigue su tarea y, al acabar, se recarga el historial con el resultado.
	const follower = createFollower({
		list: () => api.listTasks(inst.id),
		onActive: (a) => (active = a),
		onFinished: () => load()
	});
	onDestroy(follower.stop);

	const software = $derived(view?.current?.software || String(inst.variables.software ?? 'paper'));
	const stableVersions = $derived(versions.filter((v) => v.stable));
	const blocked = $derived(!!preview?.risks.some((r) => r.level === 'blocked'));
	const confirmRisks = $derived((preview?.risks ?? []).filter((r) => r.level === 'confirm'));
	const allAccepted = $derived(confirmRisks.every((r) => accepted[r.id]));
	const revertAsk = $derived(
		reverting.entry
			? revertConfirmation(
					{ ...reverting.entry, title: tUpdateTitle(reverting.entry), revert_note: tUpdateRevertNote(reverting.entry) },
					inst.name,
					t('mc.up.revertBody')
				)
			: { head: '', body: t('mc.up.revertBody'), requireText: '' }
	);

	let versionsError = $state<string | null>(null);

	async function load() {
		try {
			const r = await api.mcUpdates(inst.id);
			announceOutcomes(view?.updates ?? [], r.updates);
			view = r;
			if (hasUpdateInFlight(r.updates)) follower.poke();
			error = null;
			const sw = r.current?.software || String(inst.variables.software ?? 'paper');
			api
				.mcVersions(sw)
				.then((vs) => {
					versionsError = null;
					versions = vs.versions;
					if (!targetVersion) targetVersion = r.current?.mc_version || vs.versions.find((x) => x.stable)?.id || '';
				})
				.catch((e) => (versionsError = errorMessage(e)));
		} catch (e) {
			error = errorMessage(e);
		}
	}
	onMount(load);

	/** Dice el resultado de lo que acaba de salir de «en marcha»: incluido el caso de que Colmena volviera atrás sola. */
	function announceOutcomes(before: McUpdateEntry[], after: McUpdateEntry[]) {
		for (const u of after) {
			const o = updateOutcome(before.find((b) => b.id === u.id), u);
			if (o) toast(t(`mc.up.out.${o}` as MessageKey), o === 'failed' || o === 'auto_reverted' ? 'error' : 'info');
		}
	}

	async function askPreview(req: McUpdateRequest) {
		previewing = true;
		accepted = {};
		try {
			preview = await api.mcUpdatePreview(inst.id, req);
			previewReq = req;
		} catch (e) {
			toast(isRateLimited(e) ? t('rate.action', { n: rateWait(e) }) : errorMessage(e), 'error');
		} finally {
			previewing = false;
		}
	}

	async function start() {
		if (!previewReq || !preview || applying || blocked || !allAccepted) return;
		applying = true;
		const req = previewReq;
		try {
			await api.mcUpdateStart(inst.id, {
				...req,
				// El sello de la vista previa (contenido y modpacks): el servidor comprueba que el plan no cambió.
				...(preview.confirm ? { confirm: preview.confirm } : {}),
				auto_revert: autoRevert,
				accept: confirmRisks.map((r) => r.id)
			});
			toast(t('mc.up.started'));
			preview = null;
			previewReq = null;
			follower.poke();
			await load();
		} catch (e) {
			if (isPlanChanged(e)) {
				// No se aplicó nada: se vuelve a pedir la vista previa y la persona decide otra vez.
				toast(t('seal.changed'), 'error');
				await askPreview(req);
			} else toast(isRateLimited(e) ? t('rate.action', { n: rateWait(e) }) : errorMessage(e), 'error');
		} finally {
			applying = false;
		}
	}

	async function doRevert() {
		const entry = reverting.entry;
		if (!entry) return;
		try {
			await api.mcUpdateRevert(inst.id, entry.id);
			toast(t('mc.up.reverted'));
			follower.poke();
			await load();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
</script>

{#if error}
	<EmptyState tone="error" title={t('mc.up.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !view}
	<div class="skeleton" style="height:200px"></div>
{:else}
	<div class="up">
		<div class="shead"><h3>{t('mc.set.updates')}</h3><Help topic={t('mc.set.updates')} text={t('mc.up.lead')} /></div>
		{#if !can.owns(inst)}<p class="note">{t('mc.up.adminOnly')}</p>{/if}

		<McTaskLive tasks={active} />

		{#if view.current}
			<div class="card cur">
				<span class="dim small">{t('mc.up.current')}</span>
				<strong class="mono">{view.current.software} {view.current.mc_version} <span class="dim">{view.current.build}</span></strong>
			</div>
		{/if}

		<div class="grid2">
			<section class="card box">
				<div class="shead"><h3>{t('mc.up.contentTitle')}</h3><Help topic={t('mc.up.contentTitle')} text={t('mc.up.contentHelp')} /></div>
				{#if can.act(inst, 'files') && !can.modifyOn(inst)}<p class="note" role="note">{t('perm.needModify')}</p>{/if}
				<button class="btn sm" disabled={!can.modifyOn(inst) || previewing} onclick={() => askPreview({ kind: 'content' })}>
					{t('mc.up.previewBtn')}
				</button>
			</section>

			<section class="card box">
				<h3>{t('mc.up.serverTitle')}</h3>
				<div class="field">
					<label for="up-ver">{t('mc.up.targetVersion')}</label>
					<select id="up-ver" class="input mono" bind:value={targetVersion} disabled={!can.owns(inst)}>
						{#each stableVersions as v (v.id)}
							<option value={v.id}>{v.id} (Java {v.java_major})</option>
						{/each}
					</select>
				</div>
				{#if versionsError}<p class="note bad" role="alert">{t('mc.fail.versions')} {versionsError} <button class="btn sm" onclick={load}>{t('common.retry')}</button></p>{/if}
				<label class="check"><input type="checkbox" bind:checked={removeStuck} disabled={!can.owns(inst)} /><span>{t('mc.up.removeStuck')}</span></label>
				<button
					class="btn sm"
					disabled={!can.owns(inst) || !targetVersion || previewing}
					onclick={() => askPreview({ kind: 'server', mc_version: targetVersion, remove_incompatible: removeStuck })}
				>
					{t('mc.up.previewBtn')}
				</button>
			</section>
		</div>

		{#if preview}
			{@const pvTitle = tUpdateTitle(preview)}
			<section class="card pv" aria-label={pvTitle} aria-live="polite">
				<div class="pvhead">
					<h3>{pvTitle}</h3>
					<button class="btn sm tall ghost" onclick={() => (preview = null)}>{t('mc.rec.closePreview')}</button>
				</div>
				{#if preview.changes.length}
					<div>
						<h4 class="sub">{t('mc.up.changes')}</h4>
						<ul class="chg">
							{#each preview.changes as c, i (i)}
								{@const ch = tUpdateChange(c)}
								<li>
									<strong>{ch.name}</strong>
									<span class="mono dim small">{c.from ? `${c.from} → ` : ''}{c.to ?? c.action}</span>
								</li>
							{/each}
						</ul>
					</div>
				{/if}
				{#each preview.notes as n, i (i)}<p class="hint">{tUpdateNote(n, preview.note_codes?.[i])}</p>{/each}
				{#each preview.risks as risk (risk.id)}
					{@const rk = tUpdateRisk(risk)}
					<div class="note {risk.level === 'blocked' ? 'bad' : risk.level === 'confirm' ? 'warn' : ''}">
						<strong>{rk.title}</strong>
						<p>{rk.detail}</p>
						{#if risk.items.length}<p class="mono small">{risk.items.join(', ')}</p>{/if}
						{#if risk.level === 'confirm'}
							<label class="check rchk"><input type="checkbox" bind:checked={accepted[risk.id]} /><span>{t('mc.rec.riskAccept')}</span></label>
						{/if}
					</div>
				{/each}
				<label class="check"><input type="checkbox" bind:checked={autoRevert} /><span>{t('mc.up.autoRevert')}</span></label>
				{#if blocked}<p class="err">{t('mc.rec.blocked')}</p>{/if}
				<div class="pvacts">
					<button class="btn primary" disabled={applying || blocked || !allAccepted} onclick={start}>{t('mc.up.applyBtn')}</button>
				</div>
			</section>
		{/if}

		<section class="hist">
			<h3 class="hh">{t('mc.up.history')}</h3>
			{#if !view.updates.length}
				<p class="dim small">{t('mc.up.noHistory')}</p>
			{:else}
				<ul class="rows">
					{#each view.updates as u (u.id)}
						{@const uTitle = tUpdateTitle(u)}
						{@const uErr = tUpdateError(u)}
						{@const uRevert = tUpdateRevertNote(u)}
						<li>
							<div class="uinfo">
								<strong>{uTitle}</strong>
								<span class="dim small">
									{t(`mc.up.st.${u.status}` as MessageKey)} · {relativeTime(u.created_at)} · {u.user}
									{#if u.check}
										· {u.check.ok ? t('mc.up.checkOk', { s: u.check.seconds }) : t('mc.up.checkFail', { s: u.check.seconds })}
									{/if}
								</span>
								{#if uErr}<span class="err small">{uErr}</span>{/if}
								{#if uRevert}<span class="hint">{uRevert}</span>{/if}
							</div>
							{#if u.revertible && can.owns(inst)}
								<button class="btn sm tall danger" onclick={() => (reverting = { open: true, entry: u })}>{t('mc.up.revert')}</button>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</section>
	</div>

	<ConfirmDialog
		bind:open={reverting.open}
		title={t('mc.up.revertTitle', { title: reverting.entry ? tUpdateTitle(reverting.entry) : '' })}
		body={revertAsk.body}
		requireText={revertAsk.requireText}
		confirmLabel={t('mc.up.revert')}
		onconfirm={doRevert}
	/>
{/if}

<style>
	.up {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		overflow-wrap: anywhere;
		gap: 16px;
		max-width: 820px;
	}
	.cur {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		padding: 12px 16px;
		flex-wrap: wrap;
	}
	.grid2 {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
		gap: 12px;
	}
	.box,
	.pv {
		display: grid;
		gap: 10px;
		padding: 16px;
		align-content: start;
	}
	h3 {
		font-size: 15px;
		margin: 0;
	}
	.hh {
		margin-bottom: 8px;
		color: var(--muted);
	}
	.sub {
		font-size: 13px;
		color: var(--muted);
		margin: 0 0 6px;
	}
	.small {
		font-size: 13px;
	}
	.pvhead {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
	}
	.chg,
	.rows {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		max-height: min(50vh, 480px);
		overflow-y: auto;
	}
	.chg li,
	.rows li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		padding: 10px 14px;
		border-bottom: 1px solid var(--rule);
		font-size: 13px;
		flex-wrap: wrap;
	}
	.chg li:last-child,
	.rows li:last-child {
		border-bottom: 0;
	}
	.uinfo {
		display: grid;
		min-width: 0;
		gap: 2px;
	}
	.uinfo strong {
		font-weight: 500;
	}
	.rchk {
		margin-top: 8px;
	}
	.pvacts {
		display: flex;
		justify-content: flex-end;
	}
</style>
