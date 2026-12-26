<script lang="ts">
	import WarningCircle from 'phosphor-svelte/lib/WarningCircle';
	import Sparkle from 'phosphor-svelte/lib/Sparkle';
	import XCircle from 'phosphor-svelte/lib/XCircle';
	import { onDestroy } from 'svelte';
	import { api } from '#lib/api.ts';
	import { errorCode, newFixes } from '#lib/minecraft/assistant.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, tAssistantNotice, tIncident } from '#lib/i18n/index.ts';
	import type { AssistantExplanation, McIncident } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import AssistantText from './AssistantText.svelte';
	import FixList from './FixList.svelte';

	/**
	 * Un incidente del doctor: qué pasó, cómo arreglarlo y las acciones propuestas. «Aplicar» nunca ocurre solo: pasa por la
	 * vista previa del servidor y, si es peligrosa, por la confirmación del comando exacto. Todo el texto se pinta escapado
	 * (las líneas del registro son datos no confiables).
	 */
	let { inst, incident, onchange, open = true }: { inst: Instance; incident: McIncident; onchange: () => void; open?: boolean } = $props();
	let dismissing = $state(false);
	let explaining = $state(false);
	let explanation = $state<AssistantExplanation | null>(null);
	let explainError = $state<string | null>(null);
	let controller: AbortController | null = null;
	const tone = $derived(incident.severity);
	const text = $derived(tIncident(incident));
	// Si el servidor ya la tenía (la pidió otra persona), se enseña sin gastar otra pregunta.
	const shownExplanation = $derived(explanation ?? incident.explanation ?? null);

	const extraFixes = $derived(newFixes(shownExplanation?.fixes, incident.fixes));

	async function explain(refresh = false) {
		if (explaining) return;
		explaining = true;
		explainError = null;
		controller = new AbortController();
		const mine = controller;
		try {
			explanation = await api.mcIncidentExplain(inst.id, incident.id, refresh, mine.signal);
		} catch (e) {
			if (!mine.signal.aborted) explainError = isSoon(e) ? t('mc.as.soonBody') : errorCode(e) === 'assistant_off' ? `${errorMessage(e)} ${can.admin ? t('mc.as.offSettings') : t('mc.as.offAskAdmin')}` : errorMessage(e);
		} finally {
			explaining = false;
			controller = null;
		}
	}
	const stopExplain = () => controller?.abort();
	onDestroy(() => controller?.abort());
	async function dismiss() {
		dismissing = true;
		try {
			await api.mcIncidentDismiss(inst.id, incident.id);
			toast(t('mc.inc.dismissed'));
			onchange();
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			dismissing = false;
		}
	}
</script>

<details class="inc" data-st={tone} {open}>
	<summary>
		<span class="top">
			<span class="sev">{#if tone === 'bad'}<XCircle size={16} weight="fill" />{t('mc.inc.bad')}{:else}<WarningCircle size={16} weight="fill" />{t('mc.inc.warn')}{/if}</span>
			<span class="when dim">{relativeTime(incident.last_at)}{#if incident.count > 1}{' · '}<span class="mono">×{incident.count}</span>{/if}</span>
		</span>
		<strong class="title">{text.title}</strong>
	</summary>
	<p class="detail">{text.detail}</p>
	{#if text.hint}<p class="hint-line"><span class="dim">{t('mc.inc.how')}</span> {text.hint}</p>{/if}

	{#if incident.fixes.length}<FixList {inst} fixes={incident.fixes} label={t('mc.inc.proposed')} {onchange} />{/if}

	<!-- «Explicar con IA»: solo texto y arreglos del catálogo; nada se aplica solo. -->
	{#if can.operate || shownExplanation}
		<div class="ai">
			{#if shownExplanation}
				<div class="aihead"><Sparkle size={14} /><strong>{t('mc.as.explainTitle')}</strong>{#if shownExplanation.model}<span class="dim mono">{shownExplanation.model}</span>{/if}</div>
				<AssistantText text={shownExplanation.text} />
				{#if shownExplanation.notices?.length}
					<div class="note warn" role="note"><strong>{t('mc.as.notices')}</strong><ul>{#each shownExplanation.notices as n, i (i)}<li>{tAssistantNotice(n)}</li>{/each}</ul></div>
				{/if}
				{#if extraFixes.length}<FixList {inst} fixes={extraFixes} label={t('mc.as.aiFixes')} {onchange} />{/if}
				{#if can.operate}<button class="btn sm ghost" disabled={explaining} onclick={() => explain(true)}>{explaining ? t('mc.as.thinking') : t('mc.as.explainAgain')}</button>{/if}
			{:else if explaining}
				<div class="think" role="status"><span>{t('mc.as.thinking')}</span><button class="btn sm" onclick={stopExplain}>{t('common.cancel')}</button></div>
			{:else}
				<button class="btn sm" onclick={() => explain()}><Sparkle size={14} />{t('mc.as.explain')}</button>
			{/if}
			{#if explainError}<p class="err" role="alert">{explainError}</p>{/if}
		</div>
	{/if}

	<footer>
		{#if incident.examples.length}
			<details>
				<summary>{t('mc.inc.lines', { n: incident.examples.length })}</summary>
				<p class="hint">{t('mc.inc.linesHelp')}</p>
				<pre class="mono">{incident.examples.join('\n')}</pre>
			</details>
		{/if}
		<span class="acts">
			{#if incident.rule === 'client_mod'}<a class="btn sm" href="?tab=contenido&vista=revision" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.pk.openAudit')}</a>{/if}
			{#if can.operate}<a class="btn sm ghost" href="?tab=asistente&incidente={incident.id}" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.as.askAbout')}</a>{/if}
			{#if can.operate}<button class="btn sm ghost" disabled={dismissing} onclick={dismiss}>{t('mc.inc.dismiss')}</button>{/if}
		</span>
	</footer>
</details>

<style>
	.inc {
		padding: 0 14px 10px;
		border: 1px solid var(--rule);
		border-left: 3px solid var(--warn-text);
		border-radius: var(--r-tile);
		background: var(--well);
		min-width: 0;
	}
	.inc[data-st='bad'] {
		border-left-color: var(--bad);
	}
	.inc > :global(*:not(summary)) {
		margin-top: 8px;
	}
	summary {
		display: grid;
		gap: 2px;
		padding: 12px 0 4px;
		cursor: pointer;
		list-style-position: inside;
	}
	.top {
		display: flex;
		justify-content: space-between;
		gap: 8px;
		font-size: 12px;
	}
	.sev {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-weight: 500;
		color: var(--warn-text);
	}
	[data-st='bad'] .sev {
		color: var(--bad-text);
	}
	.title {
		font-size: 15px;
		font-weight: 500;
	}
	.detail,
	.hint-line {
		margin: 0;
		font-size: 13px;
		color: var(--muted);
		overflow-wrap: anywhere;
	}
	.hint-line {
		color: var(--text);
	}
	.ai {
		display: grid;
		gap: 8px;
		padding: 10px 12px;
		border-radius: var(--r-ctl);
		background: color-mix(in srgb, var(--accent) 7%, transparent);
	}
	.aihead {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 13px;
		color: var(--accent-text);
	}
	.aihead strong {
		font-weight: 500;
	}
	.ai .note ul {
		list-style: disc;
		margin: 4px 0 0;
		padding-left: 18px;
	}
	.ai :global(.btn) {
		justify-self: start;
	}
	.think {
		display: flex;
		align-items: center;
		gap: 10px;
		font-size: 13px;
		color: var(--muted);
	}
	.acts {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
	}
	footer {
		margin-top: 8px;
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 8px;
		flex-wrap: wrap;
	}
	footer details {
		font-size: 13px;
		color: var(--muted);
		min-width: 0;
		flex: 1 1 200px;
	}
	footer summary {
		cursor: pointer;
		min-height: 32px;
		display: flex;
		align-items: center;
		padding: 0;
	}
	pre {
		margin: 6px 0 0;
		padding: 8px 10px;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		background: var(--canvas);
		font-size: 12px;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		color: var(--muted);
	}
</style>
