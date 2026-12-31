<script lang="ts">
	import { ApiError, api } from '#lib/api.ts';
	import { focusFirst } from '#lib/focus.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { CloudProvider, CloudStart } from '#lib/types.ts';
	import QrCode from './QrCode.svelte';

	/**
	 * Conectar Dropbox (abrir el enlace y pegar el código) u OneDrive (escribir el código en Microsoft y esperar).
	 */
	let {
		provider,
		name,
		start,
		ondone,
		oncancel
	}: { provider: CloudProvider; name: string; start: CloudStart; ondone: () => void; oncancel: () => void } = $props();

	let typed = $state('');
	let error = $state('');
	let busy = $state(false);
	// Solo se enlazan las páginas de los proveedores, aunque el servidor ya lo comprueba.
	const url = $derived(
		[start.url, start.verification_url].find((u) => /^https:\/\/(www\.)?(dropbox\.com|microsoft\.com|login\.microsoftonline\.com|login\.live\.com)\//.test(u ?? '')) ?? ''
	);
	const until = $derived(new Date(start.expires_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }));

	async function finish(e: Event) {
		e.preventDefault();
		if (busy) return;
		if (!typed.trim()) return void (error = t('auth.fill'));
		busy = true;
		error = '';
		try {
			await api.cloudConnectFinish(provider, typed.trim());
			ondone();
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	$effect(() => {
		if (!start.user_code) return;
		let every = start.interval || 5;
		let stopped = false;
		let timer: ReturnType<typeof setTimeout>;
		async function ask() {
			try {
				const step = await api.cloudConnectPoll(provider);
				if (stopped) return;
				if (step.status === 'done') return ondone();
				every = step.interval || every;
				error = '';
			} catch (e) {
				if (stopped) return;
				error = errorMessage(e);
				// Sin red o con Microsoft sin contestar se sigue preguntando; lo demás no se arregla solo.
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

<div class="link">
	<p>{t(start.user_code ? 'cloud.codeStep' : 'cloud.pasteStep', { provider: name })}</p>
	{#if start.user_code}
		<div class="row">
			<output class="code mono" aria-label={t('google.codeLabel')}>{start.user_code}</output>
			<button type="button" class="btn sm" onclick={copy}>{t('common.copy')}</button>
		</div>
	{/if}
	{#if url}
		<a class="btn primary" href={url} target="_blank" rel="noopener noreferrer">{t('cloud.open', { provider: name })}<span class="sr-only"> {t('admin.cf.newTab')}</span></a>
		<div class="qr"><QrCode value={url} label={t('cloud.qrLabel', { provider: name })} /></div>
	{/if}
	<p class="hint">{t('google.until', { time: until })} {t('google.onlyYours')}</p>
	{#if start.user_code}
		<p class="muted" role="status">{t('cloud.waiting', { provider: name })}</p>
	{:else}
		<form class="form" onsubmit={finish} novalidate>
			<div class="field">
				<label for="cl-paste">{t('cloud.pasteLabel', { provider: name })}</label>
				<input id="cl-paste" class="input mono" autocomplete="off" spellcheck="false" bind:value={typed} {@attach focusFirst} />
			</div>
			<div class="acts"><button class="btn primary" disabled={busy}>{t('cloud.pasteSend')}</button></div>
		</form>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	<button type="button" class="btn ghost" onclick={oncancel}>{t('common.cancel')}</button>
</div>

<style>
	.link,
	.form {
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
