<script lang="ts">
	// Texturas originales de Minecraft (solo administrador): apagadas por defecto y con las condiciones a la vista.
	import { api } from '#lib/api.ts';
	import { art, loadArt } from '#lib/art.svelte.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';

	let accepted = $state(false);
	let busy = $state(false);

	$effect(() => {
		void loadArt();
	});
	// Mientras baja, se pregunta cada poco.
	$effect(() => {
		if (art.state !== 'downloading') return;
		const timer = setInterval(loadArt, 2000);
		return () => clearInterval(timer);
	});

	async function set(enabled: boolean) {
		busy = true;
		try {
			Object.assign(art, { version: undefined, error: undefined }, await api.setTextures(enabled));
			if (!enabled) accepted = false;
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}
</script>

<section aria-labelledby="tx-h">
	<h2 id="tx-h">{t('admin.tx.title')}</h2>
	<p class="muted">{t('admin.tx.lead')}</p>
	{#if art.state === 'ready'}
		<p role="status">{t('admin.tx.ready', { version: art.version ?? '' })}</p>
		<button type="button" class="btn" disabled={busy} onclick={() => set(false)}>{t('admin.tx.disable')}</button>
	{:else if art.state === 'downloading'}
		<p role="status">{t('admin.tx.downloading')}</p>
		<div class="progress indet"><i></i></div>
	{:else}
		<p class="note warn">{t('admin.tx.warning')} <a href="https://www.minecraft.net/eula" target="_blank" rel="noopener noreferrer">{t('admin.tx.eula')}</a></p>
		{#if art.error}<p class="err" role="alert">{art.error}</p>{/if}
		<label class="check"><input type="checkbox" bind:checked={accepted} />{t('admin.tx.accept')}</label>
		<button type="button" class="btn primary" disabled={busy || !accepted} onclick={() => set(true)}>{t('admin.tx.enable')}</button>
	{/if}
</section>

<style>
	section {
		display: grid;
		justify-items: start;
		gap: 12px;
		max-width: 720px;
		margin-top: 32px;
		padding-top: 20px;
		border-top: 2px solid var(--rule);
	}
	.progress {
		width: 100%;
	}
</style>
