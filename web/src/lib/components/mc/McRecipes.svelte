<!-- Refero 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 (Axiom): .card «Raised card», .btn de consola y las curvas --ease, todo de app.css. Sin otro bloque copiado. -->
<script lang="ts">
	import Help from '../Help.svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { isPlanChanged, isRateLimited, rateWait } from '#lib/errors.ts';
	import { formatBytes } from '#lib/format.ts';
	import { t, tContentReason, tContentWarning, tRecipe, tRecipeNote, tRecipeWhy, tSavedError, tUpdateRisk, type MessageKey } from '#lib/i18n/index.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import { createFollower, finalOutcome } from '#lib/minecraft/taskFollow.ts';
	import type { McRecipe, McRecipePreview } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance, Task } from '#lib/types.ts';
	import ComingSoon from '../ComingSoon.svelte';
	import EmptyState from '../EmptyState.svelte';
	import McTaskLive from './McTaskLive.svelte';

	let { inst, software }: { inst: Instance; software: string } = $props();

	let recipes = $state<McRecipe[] | null>(null);
	let soon = $state(false);
	let error = $state<string | null>(null);
	let chosen = $state<Record<string, Record<string, boolean>>>({});
	let previewing = $state<string | null>(null);
	let preview = $state<McRecipePreview | null>(null);
	let accepted = $state<Record<string, boolean>>({});
	let autoRevert = $state(true);
	let applying = $state(false);
	let active = $state<Task[]>([]);
	let applied = '';

	// Aplicar es una tarea del servidor: se sigue aquí con su avance y, al acabar, se dice cómo terminó.
	const follower = createFollower({
		list: () => api.listTasks(inst.id),
		kinds: ['minecraft.update', 'minecraft.update.revert'],
		onActive: (a) => (active = a),
		onFinished: (task) => finished(task)
	});
	onDestroy(follower.stop);

	async function finished(task: Task) {
		const id = applied;
		applied = '';
		if (id) {
			try {
				const o = finalOutcome(await api.mcUpdateGet(inst.id, id));
				if (o) return toast(t(`mc.up.out.${o}` as MessageKey), o === 'failed' || o === 'auto_reverted' ? 'error' : 'info');
			} catch {
				// Sin la ficha, vale el resultado de la tarea.
			}
		}
		if (task.status === 'failed') toast(tSavedError(task) || t('mc.up.out.failed'), 'error');
	}

	async function load() {
		try {
			const list = await api.mcRecipes(software);
			recipes = list;
			const next: Record<string, Record<string, boolean>> = {};
			for (const r of list) {
				next[r.id] = Object.fromEntries(r.items.map((it) => [it.id, !it.optional]));
			}
			chosen = next;
			soon = false;
			error = null;
		} catch (e) {
			if (isSoon(e)) soon = true;
			else error = errorMessage(e);
		}
	}
	onMount(() => {
		load();
		follower.poke();
	});

	const selectedFor = (r: McRecipe) => r.items.filter((i) => chosen[r.id]?.[i.id] ?? !i.optional).map((i) => i.id);
	const blocked = $derived(!!preview?.risks.some((x) => x.level === 'blocked'));
	const confirmRisks = $derived((preview?.risks ?? []).filter((x) => x.level === 'confirm'));
	const allAccepted = $derived(confirmRisks.every((x) => accepted[x.id]));

	const failText = (e: unknown) => (isRateLimited(e) ? t('rate.action', { n: rateWait(e) }) : errorMessage(e));

	async function openPreview(r: McRecipe) {
		previewing = r.id;
		accepted = {};
		try {
			preview = await api.mcRecipePreview(inst.id, r.id, selectedFor(r));
		} catch (e) {
			toast(failText(e), 'error');
		} finally {
			previewing = null;
		}
	}

	async function apply() {
		if (!preview || applying || blocked || !allAccepted) return;
		applying = true;
		const r = preview.recipe;
		try {
			const started = await api.mcRecipeApply(inst.id, r.id, {
				items: selectedFor(r),
				confirm: preview.confirm,
				auto_revert: autoRevert,
				accept: confirmRisks.map((x) => x.id)
			});
			applied = started.update?.id ?? '';
			follower.poke();
			toast(t('mc.rec.applied'));
			preview = null;
		} catch (e) {
			if (isPlanChanged(e)) {
				toast(t('mc.rec.planChanged'), 'error');
				await openPreview(r);
			} else {
				toast(failText(e), 'error');
			}
		} finally {
			applying = false;
		}
	}
</script>

{#if soon}
	<ComingSoon title={t('mc.rec.soonTitle')} body={t('mc.rec.soonBody')} />
{:else if error}
	<EmptyState tone="error" title={t('mc.rec.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !recipes}
	<div class="skeleton" style="height:180px"></div>
{:else if !recipes.length}
	<EmptyState title={t('mc.rec.empty', { software })} body={t('mc.rec.lead')} />
{:else}
	<div class="rec">
		<div class="shead"><h3>{t('mc.ct.recipes')}</h3><Help topic={t('mc.ct.recipes')} text={t('mc.rec.lead')} /></div>
		<McTaskLive tasks={active} />

		{#if preview}
			{@const pvName = tRecipe(preview.recipe.id, 'name', preview.recipe.name)}
			<section class="card pv" aria-label={pvName}>
				<div class="pvhead">
					<div>
						<h3>{pvName}</h3>
						<p class="hint">{tRecipe(preview.recipe.id, 'summary', preview.recipe.summary)}</p>
					</div>
					<button class="btn sm ghost" onclick={() => (preview = null)}>{t('mc.rec.closePreview')}</button>
				</div>

				<ul class="lines">
					{#each preview.items as it (`${it.source}:${it.id}`)}
						<li>
							<div>
								<strong>{it.name}</strong>
								{#if it.version}<span class="mono dim small"> {it.version}</span>{/if}
								{#if it.why}<p class="hint">{tRecipeWhy(preview.recipe.id, it.id, it.why)}</p>{/if}
								{#if it.reason}<p class="warnt">{tContentReason(it.reason)}</p>{/if}
							</div>
							<span class="right">
								{#if it.size > 0}<span class="mono dim small">{formatBytes(it.size)}</span>{/if}
								<span class="st" data-st={it.status}>{t(`mc.rec.st.${it.status}` as MessageKey)}</span>
							</span>
						</li>
					{/each}
				</ul>

				{#each preview.warnings as w, i (i)}<p class="note warn">{tContentWarning(w)}</p>{/each}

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

				<label class="check"><input type="checkbox" bind:checked={autoRevert} /><span>{t('mc.rec.autoRevert')}</span></label>
				{#if blocked}<p class="err">{t('mc.rec.blocked')}</p>{/if}

				<div class="pvacts">
					<button class="btn primary" disabled={!can.modifyOn(inst, 'power') || applying || active.length > 0 || blocked || !allAccepted} onclick={apply}>
						{applying ? t('mc.rec.applying') : t('mc.rec.apply')}
					</button>
				</div>
			</section>
		{/if}

		<div class="grid">
			{#each recipes as r (r.id)}
				<article class="card rc">
					<div class="rhead">
						<h3>{tRecipe(r.id, 'name', r.name)}</h3>
						<span class="mono dim small">v{r.version}</span>
					</div>
					<p class="muted small">{tRecipe(r.id, 'summary', r.summary)}</p>
					<ul class="items">
						{#each r.items as it (it.id)}
							<li>
								{#if it.optional}
									<label class="check">
										<input type="checkbox" bind:checked={chosen[r.id][it.id]} />
										<span><strong>{it.name}</strong> <span class="dim">({t('mc.rec.optional')})</span> — {tRecipeWhy(r.id, it.id, it.why)}</span>
									</label>
								{:else}
									<span><strong>{it.name}</strong> — <span class="muted">{tRecipeWhy(r.id, it.id, it.why)}</span></span>
								{/if}
							</li>
						{/each}
					</ul>
					{#each r.notes as n, i (i)}<p class="hint">{tRecipeNote(r.id, i, n)}</p>{/each}
					<div class="rfoot">
						<button class="btn sm" disabled={!can.modifyOn(inst) || previewing !== null} onclick={() => openPreview(r)}>
							{previewing === r.id ? t('mc.rec.previewing') : t('mc.rec.preview')}
						</button>
					</div>
				</article>
			{/each}
		</div>
	</div>
{/if}

<style>
	.rec {
		display: grid;
		gap: 16px;
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
		gap: 14px;
	}
	.rc,
	.pv {
		display: grid;
		gap: 12px;
		padding: 16px;
	}
	.rhead,
	.pvhead {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 12px;
	}
	h3 {
		font-size: 16px;
		margin: 0;
	}
	.small {
		font-size: 13px;
	}
	.items {
		display: grid;
		gap: 6px;
		font-size: 13px;
	}
	.items strong {
		font-weight: 500;
	}
	.rfoot,
	.pvacts {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
	}
	.lines {
		display: grid;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.lines li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		padding: 10px 14px;
		border-bottom: 1px solid var(--rule);
		font-size: 13px;
	}
	.lines li:last-child {
		border-bottom: 0;
	}
	.lines strong {
		font-weight: 500;
	}
	.right {
		display: inline-flex;
		align-items: center;
		gap: 10px;
		flex: none;
	}
	.st {
		font-size: 12px;
		color: var(--muted);
	}
	.st[data-st='install'] {
		color: var(--accent-text);
	}
	.st[data-st='skipped'] {
		color: var(--warn-text);
	}
	.st[data-st='installed'] {
		color: var(--ok);
	}
	.warnt {
		font-size: 12px;
		color: var(--warn-text);
	}
	.rchk {
		margin-top: 8px;
	}
</style>
