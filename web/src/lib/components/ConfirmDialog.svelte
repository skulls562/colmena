<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import Dialog from './Dialog.svelte';

	let {
		open = $bindable(false),
		title,
		body,
		confirmLabel,
		requireText = '',
		onconfirm
	}: { open: boolean; title: string; body: string; confirmLabel: string; requireText?: string; onconfirm: () => void | Promise<void> } = $props();

	let typed = $state('');
	let busy = $state(false);
	const ok = $derived(!requireText || typed.trim() === requireText);

	$effect(() => {
		if (open) typed = '';
	});

	async function go() {
		if (!ok || busy) return;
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
		<p class="muted">{body}</p>
		{#if requireText}
			<div class="field">
				<label for="confirm-text">{t('confirm.type', { name: requireText })}</label>
				<!-- svelte-ignore a11y_autofocus -->
				<input id="confirm-text" class="input mono" bind:value={typed} autocomplete="off" spellcheck="false" autofocus />
			</div>
		{/if}
		<div class="row">
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn danger solid" disabled={!ok || busy}>{confirmLabel}</button>
		</div>
	</form>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.row {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
		margin-top: 4px;
	}
</style>
