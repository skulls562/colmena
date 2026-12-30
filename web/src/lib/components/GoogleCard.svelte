<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { inApp, openPicker } from '#lib/google.ts';
	import { api, ApiError } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import { cleanCode, isSecondFactor } from '#lib/totp.ts';
	import type { GoogleAccount, GoogleStart, GoogleStep } from '#lib/types.ts';
	import GoogleCode from './GoogleCode.svelte';
	import GoogleG from './GoogleG.svelte';
	import Panel from './Panel.svelte';
	import { can } from '#lib/stores.svelte.ts';
	import { googleView } from '#lib/visibility.ts';

	/** La tarjeta «Google» de «Mi cuenta»: según haya credencial y vínculo (docs/DISENO.md). */
	const totp = $derived(!!session.user?.totp.enabled);
	let available = $state(false);
	let picker = $state(false);
	let account = $state<GoogleAccount | null>(null);
	let asking = $state(false);
	let start = $state<GoogleStart | null>(null);
	let email = $state('');
	let password = $state('');
	let code = $state('');
	let error = $state('');
	let busy = $state(false);
	let unlinked = $state(false);

	onMount(async () => {
		if (page.url.searchParams.get('google') === 'link') {
			start = { interval: 1, expires_at: '' };
			goto(page.url.pathname, { replace: true, reset: false });
		}
		try {
			const health = await api.health();
			available = !!health.google;
			picker = !!health.google_picker;
			account = await api.googleAccount();
		} catch (e) {
			error = errorMessage(e);
		}
	});

	function reset(message = '') {
		asking = false;
		start = null;
		email = password = code = '';
		error = message;
	}
	async function run(fn: () => Promise<void>) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			await fn();
		} catch (e) {
			if (e instanceof ApiError && e.status === 409) reset(errorMessage(e));
			else error = errorMessage(e);
		} finally {
			busy = false;
		}
	}

	const view = $derived(account ? googleView(available, account.linked) : null);

	const begin = (e: Event) => (e.preventDefault(), run(async () => {
		if (!password) return void (error = t('acct.pwCurrentEmpty'));
		if (totp && !isSecondFactor(code)) return void (error = t('acct.codeInvalid'));
		start = await api.googleLinkStart({ password, app: inApp(), ...(totp ? { code: cleanCode(code) } : {}) });
		openPicker(start);
		asking = false;
		password = code = '';
	}));
	function step(s: GoogleStep, failed: string) {
		if (s.status === 'confirm') {
			start = null;
			email = s.email ?? '';
		} else reset(failed || (s.status === 'denied' ? t('google.denied') : t('google.expired')));
	}
	const confirm = () => run(async () => {
		account = await api.googleLinkConfirm();
		reset();
		unlinked = false;
		toast(t('google.linked'));
	});
	const unlink = () => run(async () => {
		await api.googleUnlink();
		account = { linked: false };
		unlinked = true;
		toast(t('google.unlinked.done'));
	});
</script>

{#if account && view}
	<Panel id="h-google" title={t('google.title')} icon={GoogleG} hue="sky" badge={t(view === 'off' ? 'hive.unavailable' : account.linked ? 'hive.linked' : 'hive.unlinked')} badgeHue={view === 'linked' ? 'leaf' : view === 'linked-off' ? 'pollen' : 'dim'}>
		{#if start}
			<GoogleCode {start} poll={() => api.googleLinkPoll()} onstep={step} oncancel={() => reset()} />
		{:else if email}
			<p>{t('google.confirm', { email })}</p>
			<div class="acts">
				<button type="button" class="btn" onclick={() => reset()}>{t('common.cancel')}</button>
				<button type="button" class="btn primary" disabled={busy} onclick={confirm}>{t('google.confirmButton')}</button>
			</div>
		{:else if account.linked}
			<p>{t('google.linkedAs', { email: account.email ?? '' })}</p>
			{#if view === 'linked-off'}<p class="hint">{t('google.offLinked')}</p>{/if}
			<div class="acts"><button type="button" class="btn danger" disabled={busy} onclick={unlink}>{t('google.unlink')}</button></div>
		{:else if view === 'off'}
			<p class="muted">{t(can.machine ? 'google.offOwner' : 'google.offOther')}</p>
			{#if can.machine}<div class="acts"><a class="btn" href="/admin?seccion=conexiones">{t('hive.goConnections')}</a></div>{/if}
		{:else if asking}
			<form class="form" onsubmit={begin} novalidate>
				<p class="muted">{t('google.linkLead')}</p>
				<div class="field">
					<label for="gl-pw">{t('acct.pwCurrent')}</label>
					<input id="gl-pw" class="input" type="password" autocomplete="current-password" bind:value={password} />
				</div>
				{#if totp}
					<div class="field">
						<label for="gl-code">{t('acct.codeAny')}</label>
						<input id="gl-code" class="input mono" autocomplete="one-time-code" bind:value={code} />
					</div>
				{/if}
				<div class="acts">
					<button type="button" class="btn" onclick={() => reset()}>{t('common.cancel')}</button>
					<button class="btn primary" disabled={busy}>{t('wizard.next')}</button>
				</div>
			</form>
		{:else}
			<p class="muted">{t('google.lead')}</p>
			<p class="hint">{t(picker ? 'google.howPicker' : 'google.howCode')}</p>
			<div class="acts"><button type="button" class="btn" onclick={() => ((asking = true), (error = ''))}>{t('google.link')}</button></div>
		{/if}
		{#if unlinked}
			<p class="hint">{t('google.permissions')} <a href="https://myaccount.google.com/permissions" target="_blank" rel="noopener noreferrer">{t('google.permissionsLink')}<span class="sr-only"> {t('admin.cf.newTab')}</span></a>.</p>
		{/if}
		{#if error}<p class="err" role="alert">{error}</p>{/if}
	</Panel>
{/if}

<style>
	.form {
		display: grid;
		gap: 12px;
	}
</style>
