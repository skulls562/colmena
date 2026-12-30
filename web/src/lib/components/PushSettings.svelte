<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import { ApiError } from '#lib/api.ts';
	import { disablePush, enablePush, readPushState, testPush, type PushState } from '#lib/pwa/push.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';

	let { userId }: { userId: string } = $props();
	const GUIDE = 'https://github.com/skulls562/colmena/blob/main/docs/INSTALAR-IPHONE.md';
	const COMMANDS = `tailscale serve --bg 8420\ncolmena --public-url https://${t('push.host')} --trust-proxy`;

	let status = $state<PushState | null>(null);
	let busy = $state(false);
	let error = $state('');

	$effect(() => {
		readPushState(userId).then((s) => (status = s), () => (status = 'unsupported'));
	});

	async function run(fn: () => Promise<void>, done: () => string) {
		busy = true;
		error = '';
		try {
			await fn();
			status = await readPushState(userId);
			const text = done();
			if (text) toast(text);
		} catch (e) {
			error = e instanceof ApiError ? errorMessage(e) : t('push.failed', { detail: e instanceof Error ? e.message : String(e) });
		} finally {
			busy = false;
		}
	}
	const enable = () => run(() => enablePush(userId), () => (status === 'on' ? t('push.enabled') : ''));
	const disable = () => run(disablePush, () => t('push.disabled'));
	const test = () => run(testPush, () => t('push.testSent'));
</script>

<p class="muted">{t('push.lead')}</p>
{#if (status === 'insecure' || status === 'worker') && !can.machine}
	<p class="note">{t('push.askOwner')}</p>
{:else if status === 'insecure' || status === 'worker'}
	<div class="note warn how">
		<p>{t(status === 'insecure' ? 'push.insecure' : 'push.worker')}</p>
		<pre class="mono">{COMMANDS}</pre>
		{#if status === 'worker'}<p>{t('push.workerOther')}</p>{/if}
	</div>
{:else if status === 'install' || status === 'blocked' || status === 'unsupported'}
	<p class="note">{t(`push.${status}`)}</p>
{:else if status === 'on'}
	<p>{t('push.on')}</p>
	<div class="acts">
		<button class="btn" disabled={busy} onclick={test}>{t('push.test')}</button>
		<button class="btn" disabled={busy} onclick={disable}>{t('push.disable')}</button>
	</div>
{:else if status === 'off'}
	<div class="acts"><button class="btn primary" disabled={busy} onclick={enable}>{t('push.enable')}</button></div>
{/if}
{#if error}<p class="err" role="alert">{error}</p>{/if}
<p class="hint">{t('push.privacy')} <a href={GUIDE} target="_blank" rel="noopener noreferrer">{t('push.guide')}<span class="sr-only"> {t('admin.cf.newTab')}</span></a></p>

<style>
	.how {
		display: grid;
		gap: 8px;
	}
	pre {
		margin: 0;
		font-size: 13px;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		user-select: all;
	}
</style>
