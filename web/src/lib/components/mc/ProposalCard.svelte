<script lang="ts">
	import { api } from '#lib/api.ts';
	import { t, tProposalTitle, tProposalWarning, tProposalWhyNot, type MessageKey } from '#lib/i18n/index.ts';
	import { localizePhrase, tAction } from '#lib/minecraft/actionsText.en.ts';
	import { contentLabel, errorCode, KIND_KEYS, needsConfirm, oneLine, proposalBlock, safeHref, formatTokens } from '#lib/minecraft/assistant.ts';
	import type { AssistantApplied, AssistantProposal } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import CommandConfirm from '../CommandConfirm.svelte';
	import AssistantText from './AssistantText.svelte';

	/**
	 * Una propuesta del asistente, ya validada por el servidor. Enseña el efecto EXACTO (`command`), el aviso (`warning`) y, si instala,
	 * de quién es y qué más trae. «Aplicar» es lo único que hace algo: manda ese mismo `command` a `…/proposals/{id}/apply`, que vuelve a
	 * comprobarlo todo. Instalar, quitar y cambiar de versión (y lo peligroso del catálogo) piden antes confirmar con el texto entero.
	 * Todo lo escrito por el modelo (título, motivo, nombres) se pinta como texto plano.
	 */
	let { inst, p, onapplied, onchanged }: { inst: Instance; p: AssistantProposal; onapplied: (r: AssistantApplied) => void; onchanged: () => void } = $props();

	let busy = $state(false);
	let confirm = $state(false);
	const block = $derived(proposalBlock(p, { operate: can.operate, modify: can.modify, admin: can.admin }));
	const href = $derived(safeHref(p.content?.url));
	const title = $derived(oneLine(tProposalTitle(p, (id, fb) => tAction(id, 'title', fb)), 200));
	/** Aviso fijo de Colmena (no del modelo) cuando el servidor no mandó uno: un plugin o mod es un programa; cambiar de versión reinstala. */
	const warning = $derived(tProposalWarning(p) || (p.kind === 'install' ? t('mc.as.warnInstall') : p.kind === 'version' ? t('mc.as.warnVersion') : ''));
	const stateText = $derived(p.state === 'applied' ? t('mc.as.applied') : p.state === 'dismissed' ? t('mc.as.dismissed') : t('mc.as.proposal'));
	const kindText = $derived(t((KIND_KEYS[p.kind] ?? 'mc.as.kind.unknown') as MessageKey));
	const reason = $derived(
		block?.kind === 'viewer'
			? t('mc.as.viewer')
			: block?.kind === 'modify'
				? t('perm.needModify')
			: block?.kind === 'admin'
				? t('mc.act.adminOnly')
				: block?.kind === 'unavailable'
					? tProposalWhyNot(p, localizePhrase) || block.why || t('mc.action.notNow')
					: block?.kind === 'unknown'
						? t('mc.as.unknownKind')
						: ''
	);

	function start() {
		if (block || busy) return;
		if (needsConfirm(p)) confirm = true;
		else void send();
	}
	async function send() {
		busy = true;
		try {
			const r = await api.mcAssistantApply(inst.id, p.id, p.command);
			toast(oneLine(r.message, 160) || t('mc.as.doneToast'));
			onapplied(r);
		} catch (e) {
			toast(errorMessage(e), 'error');
			// Otra persona la aplicó, caducó o cambió el servidor: se vuelve a leer para no enseñar un botón que ya no vale.
			if (['conflict', 'command_mismatch', 'not_found'].includes(errorCode(e))) onchanged();
		} finally {
			busy = false;
		}
	}
	async function dismiss() {
		try {
			await api.mcAssistantDismiss(inst.id, p.id);
			onchanged();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
</script>

<!-- Refero afd725f0-1182-48bc-be7a-7e643412f1a9 – Lightdash «Article pull quote»: fondo de acento al 8 % sobre el lienzo y franja de 2 px a la
     izquierda; aquí marca «propuesta» (acento), «aplicada» (verde) o «peligrosa» (ámbar), no «hecho». -->
<section class="prop" data-state={p.state} data-danger={needsConfirm(p) || undefined} aria-label={title.slice(0, 120)}>
	<div class="pt">
		<span class="kind">{kindText}</span>
		<span class="tagp">{stateText}</span>
	</div>
	<strong class="title">{title}</strong>
	{#if p.detail}<div class="detail"><AssistantText text={p.detail} /></div>{/if}

	{#if p.content}
		<dl class="meta">
			<div><dt>{t('mc.as.what')}</dt><dd>{contentLabel(p.content)}</dd></div>
			{#if p.content.author}<div><dt>{t('mc.as.author')}</dt><dd>{p.content.author}</dd></div>{/if}
			{#if p.content.downloads}<div><dt>{t('mc.ct.downloads')}</dt><dd class="mono">{formatTokens(p.content.downloads)}</dd></div>{/if}
			{#if p.content.needs?.length}<div><dt>{t('mc.as.needs')}</dt><dd>{p.content.needs.join(', ')}</dd></div>{/if}
		</dl>
		{#if href}<a class="arrow-link" href={href} target="_blank" rel="noopener noreferrer nofollow">{t('mc.as.openPage')} <span class="arr" aria-hidden="true">→</span></a>{/if}
	{/if}

	<code class="mono cmd" aria-label={t('mc.confirm.command')}><span aria-hidden="true">&gt;&nbsp;</span>{p.command}</code>
	{#if warning}<p class="note warn" role="note">{warning}</p>{/if}

	{#if p.state === 'open'}
		<div class="pb">
			{#if !block}
				<button class="btn sm primary" disabled={busy} onclick={start}>{busy ? t('mc.as.applying') : t('mc.as.apply')}</button>
			{/if}
			{#if can.operate}<button class="btn sm ghost" disabled={busy} onclick={dismiss}>{t('mc.as.dismiss')}</button>{/if}
			{#if reason}<span class="dim small">{reason}</span>{/if}
		</div>
	{/if}
</section>

<CommandConfirm
	bind:open={confirm}
	title={title.slice(0, 120)}
	command={p.command}
	{warning}
	confirmLabel={t('mc.as.apply')}
	onconfirm={send}
/>

<style>
	.prop {
		position: relative;
		display: grid;
		gap: 8px;
		padding: 14px 16px 14px 20px;
		background: color-mix(in srgb, var(--accent) 8%, transparent);
		border-radius: 0 var(--r-tile) var(--r-tile) 0;
		text-align: left;
		min-width: 0;
	}
	.prop::before {
		content: '';
		position: absolute;
		inset: 0 auto 0 0;
		width: 2px;
		background: var(--accent);
	}
	.prop[data-danger]::before {
		background: var(--warn-text);
	}
	.prop[data-state='applied']::before {
		background: var(--ok);
	}
	.prop[data-state='dismissed'] {
		opacity: 0.55;
	}
	.pt {
		display: flex;
		justify-content: space-between;
		gap: 10px;
		font-size: 12px;
		color: var(--muted);
	}
	.kind {
		font-weight: 500;
		letter-spacing: 0.02em;
		color: var(--accent-text);
	}
	.prop[data-danger] .kind {
		color: var(--warn-text);
	}
	.title {
		font-weight: 500;
		font-size: 15px;
		overflow-wrap: anywhere;
	}
	.detail :global(p) {
		font-size: 13.5px;
		color: var(--muted);
	}
	.small {
		font-size: 13px;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 18px;
		margin: 0;
		font-size: 13px;
	}
	.meta div {
		display: flex;
		gap: 6px;
		min-width: 0;
	}
	.meta dt {
		color: var(--dim);
	}
	.meta dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.cmd {
		display: block;
		font-size: 12.5px;
		color: var(--text);
		background: var(--canvas);
		border: 1px solid var(--edge);
		border-radius: var(--r-ctl);
		padding: 7px 10px;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	.cmd span {
		color: var(--dim);
	}
	.pb {
		display: flex;
		gap: 8px;
		align-items: center;
		flex-wrap: wrap;
		margin-top: 2px;
	}
</style>
