<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, ApiError } from '#lib/api.ts';
	import { onMount } from 'svelte';
	import AuthCard from '#lib/components/AuthCard.svelte';
	import GoogleLogin from '#lib/components/GoogleLogin.svelte';
	import PasswordField from '#lib/components/PasswordField.svelte';
	import RecoverForm from '#lib/components/RecoverForm.svelte';
	import { focusFirst } from '#lib/focus.ts';
	import { t } from '#lib/i18n/index.ts';
	import { homePath } from '#lib/profile.ts';
	import { errorMessage, loadSession, session } from '#lib/stores.svelte.ts';
	import { cleanCode, isSecondFactor } from '#lib/totp.ts';
	import type { Health } from '#lib/types.ts';

	let username = $state('');
	let password = $state('');
	let busy = $state(false);
	let error = $state<string | null>(null);
	let userEl: HTMLInputElement | undefined = $state();
	// Segundo paso: la contraseña era buena y la cuenta pide el código de la aplicación (o uno de recuperación).
	let second = $state(false);
	let code = $state('');
	let codeEl: HTMLInputElement | undefined = $state();

	let health = $state<Health | null>(null);
	let googleActive = $state(false);
	let recovering = $state(false);
	let forgot = $state(false);
	onMount(async () => {
		health = await api.health().catch(() => null);
	});

	async function submit(e: Event) {
		e.preventDefault();
		if (busy) return;
		if (second && !isSecondFactor(code)) {
			error = t('auth.codeBad');
			codeEl?.focus();
			return;
		}
		if (!username.trim() || !password) {
			error = t('auth.fill');
			(username.trim() ? document.getElementById('pw') : userEl)?.focus();
			return;
		}
		busy = true;
		error = null;
		try {
			session.user = await api.login({ username: username.trim(), password, ...(second ? { code: cleanCode(code) } : {}) });
			session.status = 'authed';
			goto(homePath(session.user));
		} catch (err) {
			if (err instanceof ApiError && err.code === 'totp_required') {
				second = true;
				code = '';
				setTimeout(() => codeEl?.focus(), 0);
			} else {
				error = errorMessage(err);
				if (second && err instanceof ApiError && err.code === 'totp_invalid') code = '';
				else await loadSession().catch(() => {});
			}
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('auth.login.title')} · Colmena</title></svelte:head>

<AuthCard tab="login" signup={!!health?.signup} title={t('auth.login.title')} lead={t('auth.login.lead')}>
	{#if recovering}
		<RecoverForm onclose={() => (recovering = false)} />
	{:else}
	<form class="form" hidden={googleActive} onsubmit={submit} novalidate>
		<div class="field">
			<label for="user">{t(health?.email ? 'auth.userOrEmail' : 'auth.username')}</label>
			<input id="user" class="input" bind:this={userEl} bind:value={username} autocomplete="username" autocapitalize="off" spellcheck="false" aria-invalid={error && !second ? 'true' : undefined} aria-describedby={error ? 'login-err' : undefined} {@attach focusFirst} />
		</div>
		<div class="field">
			<label for="pw">{t('auth.password')}</label>
			<PasswordField id="pw" bind:value={password} invalid={!!error && !second} describedby={error ? 'login-err' : undefined} />
		</div>
		{#if second}
			<div class="field">
				<label for="code">{t('auth.code')}</label>
				<input id="code" class="input mono" bind:this={codeEl} bind:value={code} autocomplete="one-time-code" inputmode="text" autocapitalize="off" spellcheck="false" aria-invalid={error ? 'true' : undefined} aria-describedby="code-h" />
				<p class="hint" id="code-h">{t('auth.codeHelp')}</p>
			</div>
		{/if}
		{#if error}<p class="err" id="login-err" role="alert">{error}</p>{/if}
		<button class="btn primary" type="submit" disabled={busy}>{busy ? t('auth.entering') : second ? t('auth.verify') : t('auth.enter')}</button>
		{#if second}<button class="btn ghost" type="button" onclick={() => { second = false; code = ''; error = null; }}>{t('auth.otherAccount')}</button>{/if}
	</form>
	{#if health?.google}<GoogleLogin {health} bind:active={googleActive} />{/if}
	{#if !googleActive}
		<button type="button" class="btn ghost" aria-expanded={forgot} onclick={() => (health?.email ? (recovering = true) : (forgot = !forgot))}>{t('signin.forgot')}</button>
		{#if forgot}<p class="hint" role="status">{t('signin.forgotNoEmail')}</p>{/if}
	{/if}
	{/if}
	{#snippet aside()}{t(health?.email ? 'auth.login.aside' : 'auth.login.asideNoMail')}{/snippet}
</AuthCard>

<style>
	.form {
		display: grid;
		gap: 14px;
	}
	.form[hidden] {
		display: none;
	}
</style>
