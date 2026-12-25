<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import type { McStagingCopy, McStagingView, McUpdatePreview } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ComingSoon from '../ComingSoon.svelte';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';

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

	const full = $derived(view ? view.copies.length >= view.max : false);
	const blocked = $derived(!!preview?.risks.some((r) => r.level === 'blocked'));
	const confirmRisks = $derived((preview?.risks ?? []).filter((r) => r.level === 'confirm'));
	const allAccepted = $derived(confirmRisks.every((r) => accepted[r.id]));

	async function load() {
		try {
			view = await api.mcStagingList(inst.id);
			if (!name) name = `${inst.name} (pruebas)`;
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
		if (creating || full || !name.trim()) return;
		creating = true;
		try {
			const p = Number(port);
			await api.mcStagingCreate(inst.id, {
				name: name.trim(),
				...(Number.isInteger(p) && p > 0 ? { port: p } : {}),
				network
			});
			toast(t('mc.st.created'));
			port = '';
			await load();
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			creating = false;
		}
	}

	async function askPromote(c: McStagingCopy) {
		promoteCopy = c;
		accepted = {};
		try {
			preview = await api.mcStagingPromotePreview(inst.id, c.id, { world: includeWorld });
		} catch (err) {
			toast(errorMessage(err), 'error');
		}
	}

	async function doPromote() {
		if (!promoteCopy || !preview || promoting || blocked || !allAccepted) return;
		promoting = true;
		try {
			await api.mcStagingPromote(inst.id, promoteCopy.id, {
				world: includeWorld,
				auto_revert: autoRevert,
				accept: confirmRisks.map((r) => r.id)
			});
			toast(t('mc.st.promoted'));
			promoteCopy = null;
			preview = null;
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
		<p class="hint">{t('mc.st.lead')}</p>
		{#if !can.admin}<p class="note">{t('mc.st.adminOnly')}</p>{/if}

		<form class="card box" onsubmit={create}>
			<h3>{t('mc.st.newTitle', { used: view.copies.length, max: view.max })}</h3>
			<div class="frow">
				<div class="field">
					<label for="st-name">{t('mc.st.name')}</label>
					<input id="st-name" class="input" bind:value={name} maxlength="60" disabled={!can.admin || full} />
				</div>
				<div class="field sm">
					<label for="st-port">{t('mc.st.port')}</label>
					<input id="st-port" class="input mono" type="number" min="1024" max="65535" bind:value={port} placeholder="auto" disabled={!can.admin || full} />
				</div>
			</div>
			<label class="check"><input type="checkbox" bind:checked={network} disabled={!can.admin || full} /><span>{t('mc.st.network')}</span></label>
			<div class="rfoot">
				<button class="btn primary sm" type="submit" disabled={!can.admin || full || creating || !name.trim()}>{t('mc.st.create')}</button>
			</div>
		</form>

		{#if promoteCopy && preview}
			<section class="card box">
				<div class="phead">
					<h3>{preview.title}</h3>
					<button class="btn sm ghost" onclick={() => { promoteCopy = null; preview = null; }}>{t('mc.rec.closePreview')}</button>
				</div>
				<label class="check"><input type="checkbox" bind:checked={includeWorld} onchange={() => askPromote(promoteCopy!)} /><span>{t('mc.st.promoteWorld')}</span></label>
				{#each preview.risks as risk (risk.id)}
					<div class="note {risk.level === 'blocked' ? 'bad' : risk.level === 'confirm' ? 'warn' : ''}">
						<strong>{risk.title}</strong>
						<p>{risk.detail}</p>
						{#if risk.level === 'confirm'}
							<label class="check rchk"><input type="checkbox" bind:checked={accepted[risk.id]} /><span>{t('mc.rec.riskAccept')}</span></label>
						{/if}
					</div>
				{/each}
				<label class="check"><input type="checkbox" bind:checked={autoRevert} /><span>{t('mc.up.autoRevert')}</span></label>
				<div class="rfoot">
					<button class="btn primary sm" disabled={promoting || blocked || !allAccepted} onclick={doPromote}>{t('mc.st.promoteGo')}</button>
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
							{#if c.error}<span class="err small">{c.error}</span>{/if}
							{#each c.warnings as w, i (i)}<span class="warnt">{w}</span>{/each}
						</div>
						<div class="acts">
							<a class="btn sm ghost" href="/i/{c.id}">{t('mc.st.open')}</a>
							{#if c.state === 'ready' && can.admin}
								<button class="btn sm" onclick={() => { includeWorld = false; askPromote(c); }}>{t('mc.st.promote')}</button>
							{/if}
							{#if can.admin}
								<button class="btn sm danger" onclick={() => (discarding = { open: true, copy: c })}>{t('mc.st.discard')}</button>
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
