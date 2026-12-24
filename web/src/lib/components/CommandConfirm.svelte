<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import Dialog from './Dialog.svelte';

	/** Confirmación de una acción peligrosa mostrando el comando EXACTO que va a recibir el servidor. */
	let {
		open = $bindable(false),
		title,
		command,
		confirmLabel,
		warning = '',
		onconfirm
	}: { open: boolean; title: string; command: string; confirmLabel: string; warning?: string; onconfirm: () => void | Promise<void> } = $props();
	let busy = $state(false);

	async function go() {
		if (busy) return;
		busy = true;
		try {
			await onconfirm();
		} finally {
			busy = false;
			open = false;
		}
	}
</script>

<Dialog bind:open label={title}>
	<form
		class="box"
		onsubmit={(e) => {
			e.preventDefault();
			go();
		}}
	>
		<h2>{title}</h2>
		<p class="muted">{t('mc.confirm.body')}</p>
		<pre class="cmd mono" aria-label={t('mc.confirm.command')}><span aria-hidden="true">&gt; </span>{command}</pre>
		{#if warning}<p class="note warn" role="note">{warning}</p>{/if}
		<div class="row">
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn danger solid" disabled={busy}>{confirmLabel}</button>
		</div>
	</form>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.cmd {
		margin: 0;
		padding: 12px 14px;
		border: 1px solid var(--edge);
		border-radius: var(--r-ctl);
		background: var(--canvas);
		color: var(--text);
		font-size: 13px;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.cmd span {
		color: var(--dim);
	}
	.row {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
	}
</style>
