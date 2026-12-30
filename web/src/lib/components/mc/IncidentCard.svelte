<script lang="ts">
	import WarningCircle from 'phosphor-svelte/lib/WarningCircle';
	import XCircle from 'phosphor-svelte/lib/XCircle';
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, tFix, tIncident } from '#lib/i18n/index.ts';
	import { localizeFixTitle } from '#lib/minecraft/actionsText.en.ts';
	import { fixBlock } from '#lib/minecraft/doctor.ts';
	import { runAction } from '#lib/minecraft/runflow.svelte.ts';
	import { oneLine } from '#lib/minecraft/text.ts';
	import type { McIncident } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import FixList from './FixList.svelte';

	/**
	 * Un incidente del doctor en una línea: qué pasó y «Arreglar». El porqué, las acciones con su comando, las líneas del registro y
	 * «Descartar» van plegados. «Arreglar» pasa por la vista previa del servidor y, si es peligroso, por la confirmación del comando.
	 * Todo el texto se pinta escapado (las líneas del registro son datos no confiables).
	 */
	let { inst, incident, onchange }: { inst: Instance; incident: McIncident; onchange: () => void } = $props();
	let dismissing = $state(false);
	let fixing = $state(false);
	const tone = $derived(incident.severity);
	const text = $derived(tIncident(incident));
	// El primer arreglo que esta persona puede aplicar ahora mismo; si no hay, solo quedan los detalles.
	const quick = $derived(incident.fixes.find((f) => !fixBlock(f, { operate: can.act(inst, 'view'), admin: can.owns(inst) })));
	const quickTitle = $derived.by(() => {
		if (!quick) return '';
		const tr = tFix(quick);
		return tr.title !== quick.title ? tr.title : localizeFixTitle(quick.action, quick.title);
	});
	async function fix() {
		if (!quick) return;
		fixing = true;
		try {
			if (await runAction(inst.id, quick.action, quick.params ?? {}, oneLine(quickTitle, 120))) onchange();
		} finally {
			fixing = false;
		}
	}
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

<article class="inc" data-st={tone}>
	<div class="line">
		<span class="sev">{#if tone === 'bad'}<XCircle size={18} weight="fill" aria-label={t('mc.inc.bad')} />{:else}<WarningCircle size={18} weight="fill" aria-label={t('mc.inc.warn')} />{/if}</span>
		<strong class="title">{text.title}</strong>
		{#if quick}
			<button class="btn sm primary" disabled={fixing} title={[quickTitle, quick.command].filter(Boolean).join(' · ')} aria-label="{t('mc.inc.apply')}: {quickTitle}" onclick={fix}>{fixing ? t('common.working') : t('mc.inc.apply')}</button>
		{:else if incident.rule === 'client_mod'}
			<a class="btn sm" href="?tab=contenido&vista=revision" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.pk.openAudit')}</a>
		{/if}
	</div>
	<details class="more">
		<summary>{t('mc.net.g.more')} <span class="dim">· {relativeTime(incident.last_at)}{#if incident.count > 1}{' · '}<span class="mono">×{incident.count}</span>{/if}</span></summary>
		<div class="body">
			<p class="detail">{text.detail}</p>
			{#if text.hint}<p class="hint-line"><span class="dim">{t('mc.inc.how')}</span> {text.hint}</p>{/if}
			{#if incident.fixes.length}<FixList {inst} fixes={incident.fixes} label={t('mc.inc.proposed')} {onchange} />{/if}
			{#if incident.examples.length}
				<details>
					<summary>{t('mc.inc.lines', { n: incident.examples.length })}</summary>
					<p class="hint">{t('mc.inc.linesHelp')}</p>
					<pre class="mono">{incident.examples.join('\n')}</pre>
				</details>
			{/if}
			{#if can.act(inst, 'power')}<button class="btn sm ghost dismiss" disabled={dismissing} onclick={dismiss}>{t('mc.inc.dismiss')}</button>{/if}
		</div>
	</details>
</article>

<style>
	.inc {
		padding: 8px 10px 0;
		border: 1px solid var(--rule);
		border-left: 4px solid var(--c-amber);
		border-radius: var(--r-tile);
		background: var(--well);
		min-width: 0;
	}
	.inc[data-st='bad'] {
		border-left-color: var(--c-red);
	}
	.line {
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.sev {
		display: inline-flex;
		flex: none;
		color: var(--warn-text);
	}
	[data-st='bad'] .sev {
		color: var(--bad-text);
	}
	.title {
		flex: 1;
		min-width: 0;
		font-size: 14px;
		font-weight: 500;
		overflow-wrap: anywhere;
	}
	.line .btn {
		flex: none;
	}
	summary {
		display: flex;
		align-items: center;
		gap: 6px;
		min-height: 32px;
		cursor: pointer;
		font-size: 13px;
		color: var(--muted);
	}
	summary::before {
		content: '+';
		width: 18px;
		text-align: center;
		font-weight: 700;
	}
	details[open] > summary::before {
		content: '−';
	}
	.body {
		display: grid;
		justify-items: stretch;
		gap: 8px;
		padding-bottom: 10px;
		min-width: 0;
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
	.dismiss {
		justify-self: end;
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
