<script lang="ts">
	// Lo primero que ve la dueña del equipo: si quiere las texturas originales. Pulsar «Aceptar» es aceptar el EULA.
	import { art, chooseArt } from '#lib/art.svelte.ts';
	import AuthCard from '#lib/components/AuthCard.svelte';
	import Block from '#lib/components/Block.svelte';
	import { focusFirst, focusHeading } from '#lib/focus.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import { welcomeStep } from '#lib/welcome.ts';

	let { onclose }: { onclose: () => void } = $props();

	let accepted = $state(false);
	let busy = $state(false);
	let error = $state<string | null>(null);
	const step = $derived(error ? 'failed' : welcomeStep(art, accepted));

	async function accept() {
		busy = true;
		error = null;
		try {
			await chooseArt(true);
			accepted = true;
		} catch (e) {
			error = errorMessage(e);
		} finally {
			busy = false;
		}
	}

	// «Ahora no» y «Seguir sin ellas»: se anota la decisión, pero sin conexión no se retiene a nadie.
	async function later() {
		busy = true;
		try {
			await chooseArt(false);
		} catch {
			// Se volverá a preguntar la próxima vez.
		}
		onclose();
	}
</script>

<svelte:head><title>{t('welcome.tx.title')} · Colmena</title></svelte:head>

<AuthCard title={t('welcome.tx.title')} lead={t('welcome.tx.lead')}>
	<div class="welcome" {@attach focusHeading}>
		<div class="blocks">
			<Block name="cabeza" width={88} />
			<Block name="cofre" width={88} />
			<Block name="libro" width={88} />
		</div>
		{#if step === 'done'}
			<p role="status">{t('welcome.tx.done')}</p>
			<button type="button" class="btn primary" onclick={onclose} {@attach focusFirst}>{t('welcome.tx.enter')}</button>
		{:else if step === 'downloading'}
			<p role="status">{t('admin.tx.downloading')}</p>
			<div class="progress indet"><i></i></div>
			<button type="button" class="btn" onclick={onclose} {@attach focusFirst}>{t('welcome.tx.meanwhile')}</button>
		{:else}
			{#if step === 'failed'}<p class="err" role="alert">{error ?? t('welcome.tx.failed')}</p>{/if}
			<p class="consent" id="tx-consent">
				{t('welcome.tx.consent', { button: t('welcome.tx.accept') })}
				<a href="https://www.minecraft.net/eula" target="_blank" rel="noopener noreferrer">{t('admin.tx.eula')}</a>
			</p>
			<button type="button" class="btn primary" aria-describedby="tx-consent" disabled={busy} onclick={accept}>{t('welcome.tx.accept')}</button>
			<button type="button" class="btn ghost" disabled={busy} onclick={later}>{t(step === 'failed' ? 'welcome.tx.skip' : 'welcome.tx.later')}</button>
			<p class="hint">{t('welcome.tx.hint')}</p>
		{/if}
	</div>
</AuthCard>

<style>
	.welcome {
		display: grid;
		gap: 12px;
		outline: none;
	}
	.blocks {
		display: flex;
		justify-content: space-between;
		gap: 12px;
		padding-block: 8px;
	}
	.blocks :global(canvas) {
		max-width: 30%;
	}
	.consent {
		color: var(--muted);
		font-size: 14px;
		line-height: 1.5;
	}
	.btn.primary {
		min-height: 48px;
		font-size: 18px;
	}
</style>
