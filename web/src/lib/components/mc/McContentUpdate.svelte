<script lang="ts">
	import { untrack } from 'svelte';
	import { api } from '#lib/api.ts';
	import { Cooldown } from '#lib/cooldown.svelte.ts';
	import { isPlanChanged, isRateLimited, rateWait } from '#lib/errors.ts';
	import { t, tContentReason } from '#lib/i18n/index.ts';
	import type { ContentInstallResult, ContentUpdatePlan } from '#lib/minecraft/types.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import Dialog from '../Dialog.svelte';

	/**
	 * Vista previa de «actualizar plugins y mods» (`dry_run`) y aplicación con el sello `confirm`: si lo instalado o las versiones
	 * cambiaron entre la vista previa y el «Aplicar», el servidor responde `409 plan_changed`, no cambia nada y aquí se vuelve a mirar.
	 */
	let {
		inst,
		ids,
		open = $bindable(false),
		onapplied
	}: { inst: Instance; ids: string[]; open: boolean; onapplied: (r: ContentInstallResult) => void } = $props();

	let plan = $state<ContentUpdatePlan | null>(null);
	let loading = $state(false);
	let applying = $state(false);
	let error = $state<string | null>(null);
	let notice = $state('');
	// Al acabar la espera de un 429 en la vista previa, se vuelve a mirar sola.
	const rate = new Cooldown(() => {
		if (open && !plan) look();
	});

	async function look() {
		loading = true;
		error = null;
		try {
			plan = await api.mcContentUpdatePreview(inst.id, ids);
		} catch (e) {
			plan = null;
			if (isRateLimited(e)) rate.start(rateWait(e));
			else error = errorMessage(e);
		} finally {
			loading = false;
		}
	}

	let wasOpen = false;
	// Solo depende de `open`: la instancia se refresca sola cada pocos segundos y no debe reiniciar la vista previa (ni borrar el aviso).
	$effect(() => {
		if (open) {
			untrack(() => {
				wasOpen = true;
				plan = null;
				notice = '';
				error = null;
				look();
			});
		} else if (wasOpen) {
			wasOpen = false;
			rate.stop();
		}
	});

	async function apply() {
		if (!plan || applying || rate.left > 0) return;
		applying = true;
		error = null;
		try {
			const r = await api.mcContentUpdate(inst.id, ids, plan.confirm);
			open = false;
			onapplied(r);
		} catch (e) {
			if (isPlanChanged(e)) {
				// No se aplicó nada: se enseña el plan nuevo y la persona decide otra vez.
				notice = t('seal.changed');
				await look();
			} else if (isRateLimited(e)) rate.start(rateWait(e));
			else error = errorMessage(e);
		} finally {
			applying = false;
		}
	}
	const nothing = $derived(!!plan && !plan.updates.length && !plan.adds.length);
</script>

<Dialog bind:open label={t('mc.ct.upTitle')} wide>
	<div class="box" data-update-plan>
		<h2>{t('mc.ct.upTitle')}</h2>
		<p class="muted lead">{t('mc.ct.upLead')}</p>
		{#if notice}<p class="note warn" role="alert" data-plan-changed>{notice}</p>{/if}
		{#if rate.left > 0}
			<p class="note warn" role="status" data-rate-note>{t('rate.action', { n: rate.left })}</p>
		{/if}
		{#if loading && !plan}
			<div class="skeleton" style="height:90px" aria-busy="true"></div>
			<p class="sr-only" role="status">{t('mc.ct.upLooking')}</p>
		{:else if plan}
			{#if plan.updates.length}
				<ul class="chg">
					{#each plan.updates as u (u.id)}
						<li><strong>{u.name}</strong><span class="mono dim small">{u.from} → {u.to}</span></li>
					{/each}
				</ul>
			{/if}
			{#if plan.adds.length}
				<div>
					<h3 class="sub">{t('mc.ct.upAdds')}</h3>
					<p class="mono small">{plan.adds.join(', ')}</p>
				</div>
			{/if}
			{#if plan.skipped.length}
				<div>
					<h3 class="sub">{t('mc.ct.upSkipped')}</h3>
					<ul class="skip">{#each plan.skipped as s (s.name)}<li><strong>{s.name}</strong> <span class="dim small">{tContentReason(s.reason)}</span></li>{/each}</ul>
				</div>
			{/if}
			{#if nothing}<p class="muted">{t('mc.ct.upNothing')}</p>{/if}
		{/if}
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		<div class="row">
			<button class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
			{#if error && !plan}<button class="btn" onclick={look}>{t('common.retry')}</button>{/if}
			<button class="btn primary" disabled={!plan || nothing || applying || rate.left > 0} onclick={apply}>{applying ? t('mc.ct.upApplying') : t('mc.ct.upApply')}</button>
		</div>
	</div>
</Dialog>

<style>
	.box {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		overflow-wrap: anywhere;
		gap: 14px;
		padding: 22px;
	}
	.lead {
		margin-top: -6px;
		font-size: 14px;
	}
	.chg,
	.skip {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		max-height: 34vh;
		overflow-y: auto;
	}
	.chg li,
	.skip li {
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
	.skip li:last-child {
		border-bottom: 0;
	}
	.sub {
		font-size: 13px;
		font-weight: 500;
		margin-bottom: 4px;
	}
	.row {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
		margin-top: 4px;
	}
</style>
