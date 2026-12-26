<script lang="ts">
	import Sparkle from 'phosphor-svelte/lib/Sparkle';
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { formatMb } from '#lib/format.ts';
	import { t, tPlanDrop, tPlanNote, tPlanReply, tPlanStep, tPlanSummary, tPlanWhy, tProposalWarning, type MessageKey } from '#lib/i18n/index.ts';
	import { defaultSelection, dependencyItems, emptyPlanForm, formatTokens, oneLine, planAnswers, planExpired, safeHref, stepByKey, totalTokens, type PlanForm } from '#lib/minecraft/assistant.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import type { PlanDraft, PlanGuide } from '#lib/minecraft/types.ts';
	import { can, errorMessage } from '#lib/stores.svelte.ts';
	import AssistantText from './AssistantText.svelte';
	import EmptyState from '../EmptyState.svelte';

	/**
	 * «Ayúdame a armarlo»: un cuestionario corto → borrador de plan (software y versión, plugins o mods verificados contra Modrinth, memoria,
	 * ajustes) con casillas. Nada se crea aquí: «Crear con este plan» le pasa el borrador y lo marcado al asistente de creación, que sigue pidiendo
	 * nombre, memoria, puerto y la casilla del EULA. Todo lo que dice el modelo (respuesta, motivos, dudas) se pinta como texto plano.
	 */
	let {
		draft = $bindable(null),
		picked = $bindable([]),
		onuse,
		onclose
	}: { draft: PlanDraft | null; picked: string[]; onuse: () => void; onclose: () => void } = $props();

	let guide = $state<PlanGuide | null>(null);
	let form = $state<PlanForm>(emptyPlanForm());
	let loadError = $state<string | null>(null);
	let soon = $state(false);
	let busy = $state(false);
	let failure = $state<string | null>(null);
	let answer = $state('');

	onMount(async () => {
		try {
			guide = await api.mcPlanGuide();
		} catch (e) {
			if (isSoon(e)) soon = true;
			else loadError = errorMessage(e);
		}
	});

	const step = (k: string) => {
		const s = guide ? stepByKey(guide.questions, k) : undefined;
		return s ? tPlanStep(s) : undefined;
	};
	const kindStep = $derived(step('kind'));
	const styleStep = $derived(step('style'));
	const playersStep = $derived(step('players'));
	const versionStep = $derived(step('mc_version'));
	const textStep = $derived(step('text'));
	const deps = $derived(draft ? dependencyItems(draft) : []);
	const requested = $derived(draft ? draft.items.filter((i) => i.requested) : []);
	const expired = $derived(draft ? planExpired(draft) : false);
	const empty = $derived(!draft?.items.length && !draft?.modpacks.length);

	/** El nombre en español de un valor (modo de juego, dificultad); si no se conoce, el valor tal cual (ya viene limpio). */
	const word = (prefix: string, v: string) => {
		const key = `${prefix}${v}` as MessageKey;
		const l = t(key);
		return l === key ? v : l;
	};

	async function propose(previous?: string) {
		if (!guide || busy) return;
		busy = true;
		failure = null;
		try {
			// Contestar las dudas del modelo es otro borrador con `previous`: el texto es lo que se contesta.
			const f = previous ? { ...form, text: answer } : form;
			draft = await api.mcPlanDraft(planAnswers(f, guide.ai_ready, previous));
			picked = defaultSelection(draft);
			answer = '';
		} catch (e) {
			failure = isSoon(e) ? t('mc.as.soonBody') : errorMessage(e);
		} finally {
			busy = false;
		}
	}
	function toggle(id: string, on: boolean) {
		picked = on ? [...picked, id] : picked.filter((x) => x !== id);
	}
	function restart() {
		draft = null;
		picked = [];
		failure = null;
	}
</script>

<div class="helper">
	<header class="hh">
		<Sparkle size={18} />
		<h2>{t('mc.plan.title')}</h2>
		<button class="btn sm ghost" onclick={onclose}>{t('mc.plan.manual')}</button>
	</header>

	{#if soon}
		<EmptyState title={t('mc.as.soonTitle')} body={t('mc.as.soonBody')}><button class="btn" onclick={onclose}>{t('mc.plan.manual')}</button></EmptyState>
	{:else if loadError}
		<EmptyState tone="error" title={t('mc.cr.loadError')} body={loadError}><button class="btn" onclick={onclose}>{t('mc.plan.manual')}</button></EmptyState>
	{:else if !guide}
		<div class="skeleton" style="height:240px" aria-busy="true"></div>
	{:else if !draft}
		<p class="muted lead">{t('mc.plan.lead')}</p>
		<form
			class="q"
			onsubmit={(e) => {
				e.preventDefault();
				void propose();
			}}
		>
			{#each [kindStep, styleStep] as st (st?.key)}
				{#if st?.options}
					<fieldset>
						<legend>{st.label}</legend>
						<div class="opts" role="radiogroup" aria-label={st.label}>
							{#each st.options as o (o.value)}
								{@const on = (st.key === 'kind' ? form.kind : form.style) === o.value}
								<label class="opt" class:on>
									<input type="radio" class="sr-only" name={st.key} checked={on} onchange={() => (st.key === 'kind' ? (form.kind = o.value) : (form.style = o.value))} />
									<span class="ol">{o.label}</span>
									{#if o.detail}<span class="od">{o.detail}</span>{/if}
								</label>
							{/each}
						</div>
					</fieldset>
				{/if}
			{/each}
			<div class="two">
				{#if playersStep}
					<div class="field">
						<label for="pl-n">{playersStep.label}</label>
						<input id="pl-n" class="input" type="number" inputmode="numeric" min={playersStep.min ?? 1} max={playersStep.max ?? 500} value={form.players ?? ''} oninput={(e) => (form.players = e.currentTarget.value ? Number(e.currentTarget.value) : null)} />
					</div>
				{/if}
				{#if versionStep}
					<div class="field">
						<label for="pl-v">{versionStep.label}</label>
						<input id="pl-v" class="input mono" bind:value={form.mc_version} autocomplete="off" spellcheck="false" placeholder="1.21.4" />
					</div>
				{/if}
			</div>
			{#if textStep}
				<div class="field">
					<label for="pl-t">{textStep.label}</label>
					<textarea id="pl-t" class="input" rows="3" maxlength="4000" bind:value={form.text} disabled={!guide.ai_ready} placeholder={t('mc.plan.textPh')} aria-describedby="pl-t-h"></textarea>
					<p id="pl-t-h" class="hint">
						{#if guide.ai_ready}{t('mc.plan.textAi')}{:else}{t('mc.plan.textNoAi')} {#if can.admin}<a class="arrow-link" href="/admin?seccion=asistente">{t('mc.as.offSettings')}</a>{/if}{/if}
					</p>
				</div>
			{/if}
			{#if failure}<p class="err" role="alert">{failure}</p>{/if}
			<div class="row">
				<button class="btn primary" disabled={busy}>{busy ? t('mc.as.thinking') : t('mc.plan.propose')}</button>
				{#if busy}<span class="dim small">{t('mc.plan.wait')}</span>{/if}
			</div>
		</form>
	{:else}
		<!-- El borrador: tarjetas con lo que se crearía. Nada existe todavía. -->
		<div class="draft">
			<p class="sum">{oneLine(tPlanSummary(draft), 400)}</p>
			{#if draft.reply}<div class="reply"><AssistantText text={tPlanReply(draft)} /></div>{/if}
			{#if draft.used_ai}<p class="dim small">{t('mc.plan.usedAi', { model: draft.model ?? '', n: formatTokens(totalTokens(draft.usage)) })}</p>{/if}

			<div class="cards">
				<section class="card c">
					<h3>{t('mc.plan.server')}</h3>
					<p class="big">{draft.software_name} <span class="mono">{draft.mc_version}</span></p>
					<p class="dim small">Java {draft.java_major}</p>
				</section>
				<section class="card c">
					<h3>{t('mc.plan.memory')}</h3>
					<p class="big mono">{formatMb(draft.ram_mb)}</p>
					<p class="dim small">{t('mc.plan.forPlayers', { n: draft.players })}</p>
				</section>
				<section class="card c">
					<h3>{t('mc.plan.settings')}</h3>
					<p class="big">{word('mc.mode.', draft.gamemode)}</p>
					<p class="dim small">{t('mc.plan.slots', { n: draft.max_players })} · {word('mc.diff.', draft.difficulty)}</p>
				</section>
			</div>

			<section aria-labelledby="pl-items">
				<h3 id="pl-items">{t('mc.plan.items', { n: requested.length })}</h3>
				{#if !empty}<p class="dim small checked">{t('mc.plan.checkedAll', { sw: draft.software_name, v: draft.mc_version })}</p>{/if}
				{#if empty}
					<p class="muted small">{t('mc.plan.noItems')}</p>
				{:else}
					<ul class="items">
						{#each requested as it (it.id)}
							{@const href = safeHref(it.url)}
							<li>
								<label class="item">
									<input type="checkbox" checked={picked.includes(it.id)} onchange={(e) => toggle(it.id, e.currentTarget.checked)} />
									<span class="itxt">
										<strong>{oneLine(it.name, 80)} <span class="mono dim">{oneLine(it.version, 40)}</span></strong>
										<span class="muted small">{oneLine(tPlanWhy(it) || it.summary, 300)}</span>
										<span class="tags">
											<span class="tag" data-origin={it.origin}>{it.origin === 'ia' ? t('mc.plan.fromAi') : t('mc.plan.fromColmena')}</span>
											{#if it.author}<span class="dim small">{oneLine(it.author, 60)}</span>{/if}
											{#if it.downloads}<span class="dim small mono">{formatTokens(it.downloads)} {t('mc.ct.downloads')}</span>{/if}
											{#if href}<a class="arrow-link small" href={href} target="_blank" rel="noopener noreferrer nofollow">{t('mc.as.openPage')} →</a>{/if}
										</span>
										{#if it.warning}<span class="note warn small">{tProposalWarning(it)}</span>{/if}
									</span>
								</label>
							</li>
						{/each}
					</ul>
					{#if deps.length}<p class="dim small deps">{t('mc.plan.deps', { list: deps.map((d) => oneLine(d.name, 60)).join(', ') })}</p>{/if}
				{/if}
			</section>

			{#if draft.modpacks.length}
				<section aria-labelledby="pl-packs">
					<h3 id="pl-packs">{t('mc.plan.packs')}</h3>
					<p class="muted small">{t('mc.plan.packsHelp')}</p>
					<ul class="packs">{#each draft.modpacks as m (m.id)}<li><strong>{oneLine(m.name, 80)}</strong>{#if m.summary} <span class="muted small">· {oneLine(m.summary, 160)}</span>{/if}</li>{/each}</ul>
				</section>
			{/if}

			{#if draft.dropped.length}
				<section class="note warn" aria-labelledby="pl-drop">
					<strong id="pl-drop">{t('mc.plan.dropped')}</strong>
					<ul>{#each draft.dropped as x, i (i)}<li><strong>{x.name}</strong>: {tPlanDrop(x)}</li>{/each}</ul>
				</section>
			{/if}
			{#if draft.notes.length}<ul class="notes">{#each draft.notes as n, i (i)}<li>{tPlanNote(n, draft.note_codes?.[i])}</li>{/each}</ul>{/if}

			{#if draft.questions.length}
				<section class="doubts" aria-labelledby="pl-q">
					<strong id="pl-q">{t('mc.plan.questions')}</strong>
					<ul>{#each draft.questions as q, i (i)}<li>{q}</li>{/each}</ul>
					{#if guide.ai_ready}
						<div class="field">
							<label for="pl-a">{t('mc.plan.answer')}</label>
							<textarea id="pl-a" class="input" rows="2" maxlength="4000" bind:value={answer} placeholder={t('mc.plan.answerPh')}></textarea>
						</div>
						<button class="btn sm" disabled={busy || !answer.trim()} onclick={() => propose(draft?.id)}>{busy ? t('mc.as.thinking') : t('mc.plan.update')}</button>
					{/if}
				</section>
			{/if}
			{#if failure}<p class="err" role="alert">{failure}</p>{/if}
			{#if expired}<p class="note warn" role="alert">{t('mc.plan.expired')}</p>{/if}

			<div class="row end">
				<button class="btn ghost" onclick={restart}>{t('mc.plan.again')}</button>
				<button class="btn primary" disabled={expired || busy} onclick={onuse}>{t('mc.plan.use')}</button>
			</div>
			<p class="hint">{t('mc.plan.approval')}</p>
		</div>
	{/if}
</div>

<style>
	.helper {
		display: grid;
		gap: 16px;
		min-width: 0;
	}
	.hh {
		display: flex;
		align-items: center;
		gap: 10px;
		color: var(--accent-text);
	}
	.hh h2 {
		margin: 0;
		color: var(--text);
		margin-right: auto;
	}
	.lead {
		margin: 0;
		font-size: 14px;
	}
	.q,
	.draft {
		display: grid;
		gap: 16px;
		min-width: 0;
	}
	fieldset {
		border: 0;
		padding: 0;
		margin: 0;
		display: grid;
		gap: 8px;
	}
	legend {
		font-weight: 500;
		margin-bottom: 4px;
	}
	.opts {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
		gap: 8px;
	}
	.opt {
		position: relative;
		display: grid;
		gap: 2px;
		align-content: start;
		padding: 10px 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		cursor: pointer;
		min-height: 44px;
		transition: border-color var(--t);
	}
	.opt:hover {
		border-color: var(--edge-hover);
	}
	.opt.on {
		border-color: var(--accent);
		background: color-mix(in srgb, var(--accent) 8%, transparent);
	}
	.opt:focus-within {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.opt .ol {
		font-weight: 500;
		font-size: 14px;
	}
	.od {
		font-size: 12.5px;
		color: var(--muted);
		line-height: 1.4;
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 14px;
	}
	textarea.input {
		height: auto;
		padding: 8px 10px;
		resize: vertical;
		line-height: 1.5;
	}
	.row {
		display: flex;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.row.end {
		justify-content: flex-end;
	}
	.small {
		font-size: 13px;
	}
	.sum {
		margin: 0;
		font-size: 15.5px;
		font-weight: 500;
		overflow-wrap: anywhere;
	}
	.reply {
		padding: 10px 14px;
		border-left: 2px solid var(--accent);
		background: color-mix(in srgb, var(--accent) 7%, transparent);
	}
	.cards {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
		gap: 10px;
	}
	.c {
		padding: 12px 14px;
		display: grid;
		gap: 2px;
	}
	.c h3 {
		margin: 0;
		font-size: 12.5px;
		font-weight: 500;
		color: var(--dim);
	}
	.big {
		margin: 0;
		font-size: 17px;
		font-weight: 500;
	}
	h3 {
		margin: 0 0 8px;
		font-size: 14px;
		font-weight: 500;
	}
	.items {
		display: grid;
		gap: 8px;
	}
	.item {
		display: grid;
		grid-template-columns: auto 1fr;
		gap: 12px;
		align-items: start;
		padding: 10px 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		cursor: pointer;
		min-height: 44px;
	}
	.item input {
		margin-top: 3px;
		width: 18px;
		height: 18px;
		accent-color: var(--accent);
	}
	.itxt {
		display: grid;
		gap: 3px;
		min-width: 0;
	}
	.itxt strong {
		font-weight: 500;
		font-size: 14.5px;
		overflow-wrap: anywhere;
	}
	.tags {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 10px;
		align-items: center;
	}
	.tag {
		font-size: 11.5px;
		padding: 1px 7px;
		border: 1px solid var(--edge);
		border-radius: 10px;
		color: var(--muted);
	}
	.tag[data-origin='ia'] {
		border-color: var(--accent);
		color: var(--accent-text);
	}
	.checked {
		margin: -4px 0 8px;
	}
	.deps {
		margin: 8px 0 0;
	}
	.packs,
	.notes,
	.doubts ul,
	.note ul {
		margin: 6px 0 0;
		padding-left: 18px;
		font-size: 13.5px;
	}
	.doubts {
		display: grid;
		gap: 8px;
		padding: 12px 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
	}
	@media (max-width: 640px) {
		.two {
			grid-template-columns: 1fr;
		}
	}
</style>
