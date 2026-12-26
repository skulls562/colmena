<script lang="ts">
	import WarningCircle from 'phosphor-svelte/lib/WarningCircle';
	import XCircle from 'phosphor-svelte/lib/XCircle';
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, tIncident } from '#lib/i18n/index.ts';
	import type { McIncident } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import FixList from './FixList.svelte';

	/**
	 * Un incidente del doctor: qué pasó, cómo arreglarlo y las acciones propuestas. «Aplicar» nunca ocurre solo: pasa por la
	 * vista previa del servidor y, si es peligrosa, por la confirmación del comando exacto. Todo el texto se pinta escapado
	 * (las líneas del registro son datos no confiables).
	 */
	let { inst, incident, onchange, open = true }: { inst: Instance; incident: McIncident; onchange: () => void; open?: boolean } = $props();
	let dismissing = $state(false);
	const tone = $derived(incident.severity);
	const text = $derived(tIncident(incident));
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
