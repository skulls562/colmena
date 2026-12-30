<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '#lib/api.ts';
	import { focusFirst } from '#lib/focus.ts';
	import { inApp, openPicker } from '#lib/google.ts';
	import { t } from '#lib/i18n/index.ts';
	import { homePath } from '#lib/profile.ts';
	import { errorMessage, session } from '#lib/stores.svelte.ts';
	import { cleanCode, isSecondFactor } from '#lib/totp.ts';
	import type { GoogleStart, GoogleStep, Health } from '#lib/types.ts';
	import GoogleCode from './GoogleCode.svelte';
	import GoogleG from './GoogleG.svelte';
	import PasswordField from './PasswordField.svelte';

	/**
	 * «Entrar con Google» bajo el formulario; con `signup`, «Crear cuenta con Google», que es lo único que crea una.
	 * `active` esconde el formulario de la contraseña mientras dura el intento.
	 */
	let { active = $bindable(false), signup = false, health }: { active?: boolean; signup?: boolean; health: Health } = $props();

	let start = $state<GoogleStart | null>(null);
	let need = $state<string[]>([]);
	let password = $state('');
	let code = $state('');
	let confirm = $state('');
	let email = $state('');
	let error = $state('');
	let busy = $state(false);
	let drive = $state(true);
	$effect(() => {
		active = !!start || need.length > 0;
	});

	// De vuelta de Google: el intento sigue en su cookie y solo falta preguntar cómo quedó.
	onMount(() => {
		const back = page.url.searchParams.get('google');
		if (!back) return;
		if (back === 'back') start = { interval: 1, expires_at: '' };
		else if (back === 'invalid') error = t('google.expired');
		goto(page.url.pathname, { replace: true });
	});

	function reset(message = '') {
		start = null;
		need = [];
		password = code = confirm = email = '';
		error = message;
	}

	async function begin() {
		if (busy) return;
		busy = true;
		reset();
		try {
			const app = inApp();
			start = await (signup ? api.googleSignupStart({ app, drive: drive && !health.cloud_taken }) : api.googleLoginStart({ app }));
			openPicker(start);
		} catch (e) {
			error = errorMessage(e);
		} finally {
			busy = false;
		}
	}

	function step(s: GoogleStep, failed = '') {
		if (s.status === 'done' && s.user) {
			session.user = s.user;
			session.status = 'authed';
			goto(homePath(s.user));
		} else if (s.status === 'need') {
			start = null;
			need = s.need ?? [];
			email = s.email ?? '';
		} else if (s.status !== 'done' && s.status !== 'confirm') {
			reset(failed || t(`google.${s.status}`));
		}
	}

	async function finish(e: Event) {
		e.preventDefault();
		if (busy) return;
		if (signup && (password.length < 10 || password.length > 128)) return void (error = t('auth.pwShort', { n: 10 }));
		if (signup && confirm !== password) return void (error = t('auth.pwMismatch'));
		if (need.includes('password') && !password) return void (error = t('auth.fill'));
		if (need.includes('code') && !isSecondFactor(code)) return void (error = t('auth.codeBad'));
		busy = true;
		error = '';
		try {
			step(
				signup
					? await api.googleSignupFinish({ password })
					: await api.googleLoginFinish({ ...(need.includes('password') ? { password } : {}), ...(need.includes('code') ? { code: cleanCode(code) } : {}) })
			);
		} catch (err) {
			// 409: el intento ya no vale y hay que empezar otro.
			if (err instanceof ApiError && err.status === 409) reset(errorMessage(err));
			else error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<div class="google">
	{#if start}
		<GoogleCode {start} poll={() => (signup ? api.googleSignupPoll() : api.googleLoginPoll())} onstep={step} oncancel={() => reset()} />
	{:else if need.length}
		<form class="google" onsubmit={finish} novalidate>
			{#if need.includes('password')}
				<p class="muted">{signup ? t('google.choosePassword', { email }) : t('google.needPassword')}</p>
				<div class="field">
					<label for="g-pw">{t('auth.password')}</label>
					<PasswordField id="g-pw" autocomplete={signup ? 'new-password' : 'current-password'} bind:value={password} describedby="g-err" />
				</div>
				{#if signup}
					<div class="field">
						<label for="g-pw2">{t('auth.confirm')}</label>
						<PasswordField id="g-pw2" autocomplete="new-password" bind:value={confirm} describedby="g-err" />
					</div>
				{/if}
			{/if}
			{#if need.includes('code')}
				<div class="field">
					<label for="g-code">{t('auth.code')}</label>
					<input id="g-code" class="input mono" autocomplete="one-time-code" autocapitalize="off" spellcheck="false" bind:value={code} aria-describedby="g-code-h g-err" {@attach focusFirst} />
					<p class="hint" id="g-code-h">{t('auth.codeHelp')}</p>
				</div>
			{/if}
			<button class="btn primary" type="submit" disabled={busy}>{signup ? (busy ? t('auth.creating') : t('auth.register.title')) : busy ? t('auth.entering') : t('auth.enter')}</button>
			<button class="btn ghost" type="button" onclick={() => reset()}>{t('common.cancel')}</button>
		</form>
	{:else}
		<button type="button" class="btn with-g" disabled={busy} onclick={begin}><GoogleG />{t(signup ? 'google.signUp' : 'google.signIn')}</button>
		{#if signup}
			{#if health.cloud_taken}
				<p class="hint">{t('signin.driveTaken')}</p>
			{:else}
				<label class="drive"><input type="checkbox" bind:checked={drive} /> <span>{t('signin.driveToo')}</span></label>
			{/if}
		{/if}
		{#if !health.google_picker}<p class="hint">{t('signin.withCode')}</p>{/if}
	{/if}
	{#if error}<p class="err" id="g-err" role="alert">{error}</p>{/if}
</div>

<style>
	.google {
		display: grid;
		gap: 12px;
	}
	.with-g {
		gap: 10px;
		justify-content: center;
		min-height: 48px;
	}
	.drive {
		display: flex;
		align-items: flex-start;
		gap: 8px;
		font-size: 14px;
	}
	.drive input {
		width: 18px;
		height: 18px;
		margin: 1px 0 0;
	}
</style>
