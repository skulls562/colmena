<script lang="ts">
	import { ApiError } from '#lib/api.ts';
	import { inApp } from '#lib/google.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { GoogleStart, GoogleStep } from '#lib/types.ts';
	import QrCode from './QrCode.svelte';

	/**
	 * El código que se escribe en Google, o la espera mientras se elige la cuenta en el navegador (sin código), y las
	 * preguntas a Colmena hasta que deja de estar pendiente.
	 */
	let {
		start,
		poll,
		onstep,
		oncancel
	}: {
		start: GoogleStart;
		poll: () => Promise<GoogleStep>;
		/** `error` es el último fallo al preguntar: explica mejor un intento que se acabó por él. */
		onstep: (step: GoogleStep, error: string) => void;
		oncancel: () => void;
	} = $props();

	let error = $state('');
	// Solo se enlaza la página de Google, aunque el servidor ya lo comprueba.
	const url = $derived(['https://www.google.com/device', 'https://google.com/device'].includes(start.verification_url ?? '') ? start.verification_url : '');
	const until = $derived(new Date(start.expires_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }));

	$effect(() => {
		let every = start.interval || 5;
		let stopped = false;
		let last = '';
		let timer: ReturnType<typeof setTimeout>;
		async function ask() {
			try {
				const step = await poll();
				if (stopped) return;
				if (step.status !== 'pending') return onstep(step, last);
				every = step.interval || every;
				error = last = '';
			} catch (e) {
				if (stopped) return;
				error = last = errorMessage(e);
				// Sin red o con Google sin contestar se sigue preguntando; lo demás no se arregla solo.
				if (!(e instanceof ApiError && (e.status === 0 || e.status === 503))) return;
			}
			timer = setTimeout(ask, every * 1000);
		}
		timer = setTimeout(ask, every * 1000);
		return () => {
			stopped = true;
			clearTimeout(timer);
		};
	});

	async function copy() {
		try {
			await navigator.clipboard.writeText(start.user_code ?? '');
			toast(t('google.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
</script>

<div class="google">
	{#if !start.user_code}
		<p role="status">{t(inApp() ? 'signin.waitingApp' : 'signin.waiting')}</p>
	{:else}
	<p>{t('google.step')}</p>
	<div class="row">
		<output class="code mono" aria-label={t('google.codeLabel')}>{start.user_code}</output>
		<button type="button" class="btn sm" onclick={copy}>{t('common.copy')}</button>
	</div>
	{#if url}
		<a class="btn primary" href={url} target="_blank" rel="noopener noreferrer">{t('google.open')}<span class="sr-only"> {t('admin.cf.newTab')}</span></a>
		<div class="qr"><QrCode value={url} label={t('google.qrLabel')} /></div>
	{/if}
	<p class="hint">{t('google.until', { time: until })} {t('google.onlyYours')}</p>
	<p class="muted" role="status">{t('google.waiting')}</p>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	<button type="button" class="btn ghost" onclick={oncancel}>{t('common.cancel')}</button>
</div>

<style>
	.google {
		display: grid;
		gap: 12px;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		align-items: center;
		justify-content: center;
	}
	.code {
		padding: 10px 18px;
		border: 2px dashed var(--honey);
		border-radius: var(--r-card);
		background: var(--well);
		color: var(--accent-text);
		font-size: 28px;
		letter-spacing: 0.12em;
		user-select: all;
	}
	.qr {
		justify-self: center;
		width: 160px;
	}
</style>
