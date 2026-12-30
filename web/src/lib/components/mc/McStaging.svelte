<!-- Refero 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 (Axiom): .card «Raised card», .btn de consola y las curvas --ease, todo de app.css. Sin otro bloque copiado. -->
<script lang="ts">
	import Help from '../Help.svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { getLocale, t, tSavedError, tStagingWarning, tUpdateRisk, tUpdateTitle, type MessageKey } from '#lib/i18n/index.ts';
	import { parseStagingPort } from '#lib/minecraft/guards.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import { createFollower, finalOutcome } from '#lib/minecraft/taskFollow.ts';
	import type { McStagingCopy, McStagingView, McUpdatePreview } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance, Task } from '#lib/types.ts';
	import ComingSoon from '../ComingSoon.svelte';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';
	import McTaskLive from './McTaskLive.svelte';

	let { inst }: { inst: Instance } = $props();

	let view = $state<McStagingView | null>(null);
	let soon = $state(false);
	let error = $state<string | null>(null);

	let name = $state('');
	let port = $state('');
	let network = $state(false);
	let creating = $state(false);

	let promoteCopy = $state<McStagingCopy | null>(null);
	let includeWorld = $state(false);
	let preview = $state<McUpdatePreview | null>(null);
	let accepted = $state<Record<string, boolean>>({});
	let autoRevert = $state(true);
	let promoting = $state(false);
	let discarding = $state<{ open: boolean; copy: McStagingCopy | null }>({ open: false, copy: null });
	let asking = $state(false);
	let askSeq = 0;
	let active = $state<Task[]>([]);
	/** La actualización que lanzó la última promoción: al acabar la tarea se lee su ficha para decir cómo terminó. */
	let promotedUpdate = '';

	const follower = createFollower({
		list: () => api.listTasks(inst.id),
		onActive: (a) => (active = a),
		onFinished: (task) => finished(task)
	});
	onDestroy(follower.stop);

	async function finished(task: Task) {
		await load();
		if (promotedUpdate) {
			const id = promotedUpdate;
			promotedUpdate = '';
			try {
				const o = finalOutcome(await api.mcUpdateGet(inst.id, id));
				if (o) toast(t(`mc.up.out.${o}` as MessageKey), o === 'failed' || o === 'auto_reverted' ? 'error' : 'info');
				return;
			} catch {
				// Sin la ficha, vale el resultado de la tarea.
			}
		}
		if (task.status === 'failed') toast(tSavedError(task) || t('mc.up.out.failed'), 'error');
	}

	const portCheck = $derived(parseStagingPort(port));

	const full = $derived(view ? view.copies.length >= view.max : false);
	const blocked = $derived(!!preview?.risks.some((r) => r.level === 'blocked'));
	const confirmRisks = $derived((preview?.risks ?? []).filter((r) => r.level === 'confirm'));
	const allAccepted = $derived(confirmRisks.every((r) => accepted[r.id]));

	async function load() {
		try {
			view = await api.mcStagingList(inst.id);
			if (view.copies.some((c) => c.state === 'creating')) follower.poke();
			if (!name) name = `${inst.name} (${getLocale() === 'en' ? 'staging' : 'pruebas'})`;
			soon = false;
			error = null;
		} catch (e) {
			if (isSoon(e)) soon = true;
			else error = errorMessage(e);
		}
	}
	onMount(load);

	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (creating || full || !name.trim() || !portCheck.ok) return;
		creating = true;
		try {
			await api.mcStagingCreate(inst.id, {
				name: name.trim(),
				...(portCheck.port ? { port: portCheck.port } : {}),
				network
			});
			toast(t('mc.st.created'));
			port = '';
			follower.poke();
			await load();
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			creating = false;
		}
	}

	/** Pide la vista previa de promover. La copia no se da por elegida hasta que llega la respuesta, y si falla no queda nada a medias. */
	async function askPromote(c: McStagingCopy) {
		const mine = ++askSeq;
		const same = promoteCopy?.id === c.id; // cambiar «incluir el mundo» refresca la misma copia sin que se cierre el panel
		if (!same) {
			promoteCopy = null;
			preview = null;
		}
		accepted = {};
		asking = true;
		try {
			const p = await api.mcStagingPromotePreview(inst.id, c.id, { world: includeWorld });
			if (mine !== askSeq) return;
			promoteCopy = c;
			preview = p;
		} catch (err) {
			if (mine !== askSeq) return;
			promoteCopy = null;
			preview = null;
			toast(errorMessage(err), 'error');
		} finally {
			if (mine === askSeq) asking = false;
		}
	}

	async function doPromote() {
		if (!promoteCopy || !preview || promoting || asking || blocked || !allAccepted) return;
		promoting = true;
		try {
			const started = await api.mcStagingPromote(inst.id, promoteCopy.id, {
				world: includeWorld,
				auto_revert: autoRevert,
				accept: confirmRisks.map((r) => r.id)
			});
			promotedUpdate = started.update?.id ?? '';
			toast(t('mc.st.promoted'));
			promoteCopy = null;
			preview = null;
			follower.poke();
			await load();
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			promoting = false;
		}
	}

	async function doDiscard() {
		const c = discarding.copy;
		if (!c) return;
		try {
			await api.mcStagingDiscard(inst.id, c.id);
			toast(t('mc.st.discarded'));
			if (promoteCopy?.id === c.id) {
				askSeq++;
				promoteCopy = null;
				preview = null;
			}
			await load();
		} catch (err) {
			toast(errorMessage(err), 'error');
		}
	}
</script>

{#if soon}
	<ComingSoon title={t('mc.st.soonTitle')} body={t('mc.st.soonBody')} />
{:else if error}
	<EmptyState tone="error" title={t('mc.st.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !view}
	<div class="skeleton" style="height:180px"></div>
{:else if view.copy_of}
	<div class="note">
		<strong>{t('mc.st.isCopy')}</strong>
		<p><a href="/i/{view.copy_of}">{t('mc.st.openOriginal')}</a></p>
	</div>
{:else}
	<div class="st">
		<div class="shead"><h3>{t('mc.set.staging')}</h3><Help topic={t('mc.set.staging')} text={t('mc.st.lead')} /></div>
		{#if !can.owns(inst)}<p class="note">{t('mc.st.adminOnly')}</p>{/if}

		<McTaskLive tasks={active} />

		<form class="card box" onsubmit={create}>
			<h3>{t('mc.st.newTitle', { used: view.copies.length, max: view.max })}</h3>
			<div class="frow">
				<div class="field">
					<label for="st-name">{t('mc.st.name')}</label>
					<input id="st-name" class="input" bind:value={name} maxlength="60" disabled={!can.owns(inst) || full} />
				</div>
				<div class="field sm">
					<label for="st-port">{t('mc.st.port')}</label>
					<input
						id="st-port"
						class="input mono"
						type="number"
						min="1024"
						max="65535"
						bind:value={port}
						placeholder={t('mc.st.portAuto')}
						aria-invalid={!portCheck.ok}
						aria-describedby={portCheck.ok ? undefined : 'st-port-err'}
						disabled={!can.owns(inst) || full}
					/>
					{#if !portCheck.ok}<p id="st-port-err" class="err small">{t('mc.st.portBad')}</p>{/if}
				</div>
			</div>
			<label class="check"><input type="checkbox" bind:checked={network} disabled={!can.owns(inst) || full} /><span>{t('mc.st.network')}</span></label>
			<div aria-live="polite">{#if network}<p class="note warn">{t('mc.st.networkWarn')}</p>{/if}</div>
			<div class="rfoot">
				<button class="btn primary sm" type="submit" disabled={!can.owns(inst) || full || creating || !name.trim() || !portCheck.ok}>{t('mc.st.create')}</button>
			</div>
		</form>

		{#if asking && !preview}<div class="skeleton" style="height:96px" role="status" aria-label={t('common.loading')}></div>{/if}

		{#if promoteCopy && preview}
			{@const pvTitle = tUpdateTitle(preview)}
			<section class="card box" aria-live="polite" aria-label={pvTitle}>
				<div class="phead">
					<h3>{pvTitle}</h3>
					<button class="btn sm tall ghost" onclick={() => { askSeq++; promoteCopy = null; preview = null; }}>{t('mc.rec.closePreview')}</button>
				</div>
				<label class="check"><input type="checkbox" bind:checked={includeWorld} onchange={() => askPromote(promoteCopy!)} /><span>{t('mc.st.promoteWorld')}</span></label>
				{#each preview.risks as risk (risk.id)}
					{@const rk = tUpdateRisk(risk)}
					<div class="note {risk.level === 'blocked' ? 'bad' : risk.level === 'confirm' ? 'warn' : ''}">
						<strong>{rk.title}</strong>
						<p>{rk.detail}</p>
						{#if risk.level === 'confirm'}
							<label class="check rchk"><input type="checkbox" bind:checked={accepted[risk.id]} /><span>{t('mc.rec.riskAccept')}</span></label>
						{/if}
					</div>
				{/each}
				<label class="check"><input type="checkbox" bind:checked={autoRevert} /><span>{t('mc.up.autoRevert')}</span></label>
				<div class="rfoot">
					<button class="btn primary sm" disabled={promoting || asking || blocked || !allAccepted} onclick={doPromote}>{t('mc.st.promoteGo')}</button>
				</div>
			</section>
		{/if}

		{#if !view.copies.length}
			<p class="dim small">{t('mc.st.empty')}</p>
		{:else}
			<ul class="rows">
				{#each view.copies as c (c.id)}
					<li>
						<div class="info">
							<strong>{c.name}</strong>
							<span class="dim small mono">{t(`mc.st.state.${c.state}` as MessageKey)} · {c.software} {c.mc_version} · :{c.port}</span>
							{#if c.error}<span class="err small">{tSavedError(c.error)}</span>{/if}
							{#each c.warnings as w, i (i)}<span class="warnt">{tStagingWarning(w, c.warning_codes?.[i])}</span>{/each}
						</div>
						<div class="acts">
							<a class="btn sm ghost" href="/i/{c.id}">{t('mc.st.open')}</a>
							{#if c.state === 'ready' && can.owns(inst)}
								<button class="btn sm tall" disabled={asking} onclick={() => { includeWorld = false; askPromote(c); }}>{t('mc.st.promote')}</button>
							{/if}
							{#if can.owns(inst)}
								<button class="btn sm tall danger" onclick={() => (discarding = { open: true, copy: c })}>{t('mc.st.discard')}</button>
							{/if}
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</div>

	<ConfirmDialog
		bind:open={discarding.open}
		title={t('mc.st.discardTitle', { name: discarding.copy?.name ?? '' })}
		body={t('mc.st.discardBody')}
		confirmLabel={t('mc.st.discard')}
		onconfirm={doDiscard}
	/>
{/if}

<style>
	.st {
		display: grid;
		gap: 16px;
		max-width: 820px;
	}
	.box {
		display: grid;
		gap: 12px;
		padding: 16px;
	}
	h3 {
		font-size: 15px;
		margin: 0;
	}
	.phead {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
	}
	.frow {
		display: flex;
		gap: 12px;
		flex-wrap: wrap;
	}
	.frow .field:first-child {
		flex: 1 1 240px;
	}
	.frow .field.sm {
		flex: 0 1 140px;
	}
	.rfoot {
		display: flex;
		justify-content: flex-end;
	}
	.rows {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.rows li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		padding: 12px 14px;
		border-bottom: 1px solid var(--rule);
		flex-wrap: wrap;
	}
	.rows li:last-child {
		border-bottom: 0;
	}
	.info {
		display: grid;
		gap: 2px;
	}
	.info strong {
		font-weight: 500;
	}
	.acts {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
	}
	.small {
		font-size: 13px;
	}
	.warnt {
		font-size: 12px;
		color: var(--warn-text);
	}
	.rchk {
		margin-top: 8px;
	}
</style>
