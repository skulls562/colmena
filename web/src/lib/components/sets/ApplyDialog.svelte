<script lang="ts">
	// Poner un perfil en un servidor: elegir, vista previa con su sello y confirmar. Sin vista previa no se aplica.
	import { fly } from 'svelte/transition';
	import { prefersReducedMotion } from 'svelte/motion';
	import { api } from '#lib/api.ts';
	import { isPlanChanged } from '#lib/errors.ts';
	import { t, tContentReason, type MessageKey } from '#lib/i18n/index.ts';
	import type { ModSet, SetMode, SetPlan } from '#lib/minecraft/types.ts';
	import { canApply, planSections, serversForSet } from '#lib/sets.ts';
	import { can, errorMessage, instances } from '#lib/stores.svelte.ts';
	import Bee from '../Bee.svelte';
	import Dialog from '../Dialog.svelte';
	import ModIcon from './ModIcon.svelte';

	let { set, open = $bindable(false) }: { set: ModSet; open: boolean } = $props();

	const servers = $derived(serversForSet(instances.list, set.kind).filter((i) => can.modifyOn(i)));
	let target = $state('');
	let mode = $state<SetMode>('add');
	let removeManual = $state(false);
	let plan = $state<SetPlan | null>(null);
	let result = $state<SetPlan | null>(null);
	let busy = $state<'' | 'preview' | 'apply'>('');
	let error = $state('');

	$effect(() => {
		if (open) {
			plan = result = null;
			error = '';
			removeManual = false;
		}
	});
	const inst = $derived(servers.find((s) => s.id === target) ?? servers[0]);
	const verdict = $derived(plan && inst ? canApply(plan, inst.state !== 'stopped' && inst.state !== 'crashed') : null);
	const ms = $derived(prefersReducedMotion.current ? 0 : 200);

	const request = () => ({ set: set.id, mode, ...(mode === 'replace' && removeManual ? { remove_manual: true } : {}) });
	async function preview() {
		if (!inst) return;
		busy = 'preview';
		error = '';
		try {
			plan = await api.mcSetApply(inst.id, { ...request(), dry_run: true });
		} catch (e) {
			plan = null;
			error = errorMessage(e);
		} finally {
			busy = '';
		}
	}
	async function apply() {
		if (!inst || !plan) return;
		busy = 'apply';
		error = '';
		try {
			result = await api.mcSetApply(inst.id, { ...request(), confirm: plan.confirm });
		} catch (e) {
			if (isPlanChanged(e)) {
				await preview();
				error = t('sets.changed');
			} else error = errorMessage(e);
		} finally {
			busy = '';
		}
	}
	/** Cambiar cualquier elección deja vieja la vista previa. */
	const stale = () => ((plan = null), (error = ''));
</script>

<Dialog bind:open label={t('sets.apply')} wide locked={busy === 'apply'}>
	<div class="box">
		<h2>{t('sets.apply')}</h2>
		{#if result && inst}
			<div class="note" role="status">
				<strong>{t('sets.applied', { server: inst.name })}</strong>
				{#if result.restart_required}{t('sets.restart')}{/if}
				{t('sets.undoHint')}
			</div>
			{#each result.warnings as w (w)}<p class="note warn">{tContentReason(w)}</p>{/each}
			<div class="row">
				<button type="button" class="btn" onclick={() => (open = false)}>{t('common.close')}</button>
				<a class="btn primary" href="/i/{inst.id}?tab=contenido">{t('sets.goServer')}</a>
			</div>
		{:else if !inst}
			<div class="none"><Bee mode="rest" scale={3} variant="bumble" /><p>{t('sets.noServers', { kind: t(set.kind === 'mod' ? 'sets.kindMod' : 'sets.kindPlugin') })}</p></div>
			<div class="row"><button type="button" class="btn" onclick={() => (open = false)}>{t('common.close')}</button></div>
		{:else}
			<div class="field">
				<label for="ap-server">{t('sets.server')}</label>
				<select id="ap-server" class="input" value={inst.id} disabled={!!busy} onchange={(e) => ((target = e.currentTarget.value), stale())}>
					{#each servers as s (s.id)}<option value={s.id}>{s.name} · {s.variables.software} {s.variables.mc_version}</option>{/each}
				</select>
			</div>
			<fieldset disabled={!!busy}>
				<legend>{t('sets.mode')}</legend>
				{#each ['add', 'replace'] as const as m (m)}
					<label class="opt" class:on={mode === m}>
						<input type="radio" name="ap-mode" value={m} checked={mode === m} onchange={() => ((mode = m), stale())} />
						<span><strong>{t(m === 'add' ? 'sets.modeAdd' : 'sets.modeReplace')}</strong><span class="muted">{t(m === 'add' ? 'sets.modeAddHelp' : 'sets.modeReplaceHelp')}</span></span>
					</label>
				{/each}
			</fieldset>
			{#if mode === 'replace'}
				<label class="check"><input type="checkbox" checked={removeManual} disabled={!!busy} onchange={() => ((removeManual = !removeManual), stale())} />{t('sets.removeManual')}</label>
			{/if}

			{#if busy}
				<div class="none" role="status"><Bee mode="fly" scale={3} /><p>{t(busy === 'apply' ? 'sets.applying' : 'sets.previewing')}</p></div>
			{/if}
			{#if error}<p class="note bad" role="alert">{error}</p>{/if}

			{#if plan && busy !== 'preview'}
				<div class="plan" in:fly={{ y: ms ? 8 : 0, duration: ms }}>
					{#each planSections(plan) as s (s.kind)}
						<section data-kind={s.kind} aria-label={t(`sets.plan.${s.kind}` as MessageKey)}>
							<h3>{t(`sets.plan.${s.kind}` as MessageKey)} <span class="mono">{s.rows.length}</span></h3>
							<ul>
								{#each s.rows as r, n (n)}
									<li><ModIcon src={r.icon} size={32} /><span><strong>{r.name}</strong><span class="dim">{s.kind === 'skipped' ? tContentReason(r.detail) : r.detail}</span></span></li>
								{/each}
							</ul>
						</section>
					{/each}
					{#if verdict === 'empty'}<p class="note">{t('sets.nothing')}</p>{/if}
					{#if plan.same}<p class="hint">{t('sets.same', { n: plan.same })}</p>{/if}
					{#each plan.warnings as w (w)}<p class="note warn">{tContentReason(w)}</p>{/each}
					{#if verdict === 'stop'}<p class="note warn" role="status">{t('sets.needsStop')}</p>{/if}
				</div>
			{/if}

			<div class="row">
				<button type="button" class="btn" disabled={busy === 'apply'} onclick={() => (open = false)}>{t('common.cancel')}</button>
				{#if plan && verdict !== 'empty'}
					<button type="button" class="btn primary" disabled={!!busy || verdict !== 'ok'} onclick={apply}>{t('sets.confirm', { server: inst.name })}</button>
				{:else}
					<button type="button" class="btn primary" disabled={!!busy} onclick={preview}>{t('sets.preview')}</button>
				{/if}
			</div>
		{/if}
	</div>
</Dialog>

<style>
	.box {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 14px;
		padding: 22px;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		justify-content: flex-end;
		gap: 8px;
	}
	.row .btn {
		max-width: 100%;
		white-space: normal;
	}
	.none {
		display: grid;
		justify-items: center;
		gap: 8px;
		text-align: center;
	}
	fieldset {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 260px), 1fr));
		gap: 8px;
		margin: 0;
		padding: 0;
		border: 0;
	}
	legend {
		margin-bottom: 6px;
		font-size: 15px;
		font-weight: 700;
	}
	.opt {
		display: flex;
		gap: 10px;
		align-items: flex-start;
		padding: 12px;
		border: 2px solid var(--rule);
		border-radius: var(--r-card);
		cursor: pointer;
		transition:
			border-color var(--t),
			background-color var(--t),
			transform 0.15s ease-out;
	}
	.opt:hover {
		border-color: var(--edge-hover);
	}
	.opt.on {
		border-color: var(--accent);
		background: var(--tint);
	}
	.opt > span {
		display: grid;
		font-size: 14px;
	}
	.plan {
		display: grid;
		gap: 12px;
	}
	section h3 {
		margin-bottom: 6px;
	}
	section[data-kind='remove'] h3,
	section[data-kind='skipped'] h3 {
		color: var(--bad-text);
	}
	section[data-kind='install'] h3 {
		color: var(--ok-text);
	}
	ul {
		display: grid;
		gap: 4px;
		max-height: 220px;
		overflow-y: auto;
	}
	li {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 4px 6px;
		border-bottom: 1px solid var(--rule);
	}
	li > span {
		display: grid;
		min-width: 0;
		overflow-wrap: anywhere;
		font-size: 13px;
	}
</style>
