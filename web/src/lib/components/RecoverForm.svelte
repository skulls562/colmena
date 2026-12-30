<script lang="ts">
	import { api, ApiError } from '#lib/api.ts';
	import { focusFirst } from '#lib/focus.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import PasswordField from './PasswordField.svelte';

	/** «¿Olvidaste tu contraseña?»: el correo, y después el código con la contraseña nueva. */
	let { onclose }: { onclose: () => void } = $props();

	let email = $state('');
	let code = $state('');
	let password = $state('');
	let sent = $state(false);
	let busy = $state(false);
	let error = $state('');

	async function submit(e: Event) {
		e.preventDefault();
		if (busy) return;
		if (!email.includes('@')) return void (error = t('signin.writeEmail'));
		if (sent && !code.trim()) return void (error = t('signin.writeCode'));
		if (sent && (password.length < 10 || password.length > 128)) return void (error = t('auth.pwShort', { n: 10 }));
		busy = true;
		error = '';
		try {
			if (!sent) {
				await api.recoverCode(email.trim());
				sent = true;
			} else {
				await api.recover({ username: email.trim(), code: code.trim(), password });
				toast(t('signin.recovered'));
				onclose();
			}
		} catch (err) {
			error = errorMessage(err);
			if (err instanceof ApiError && err.field === 'code') code = '';
		} finally {
			busy = false;
		}
	}
</script>

<form class="form" onsubmit={submit} novalidate>
	<p class="muted">{t(sent ? 'signin.recoverSent' : 'signin.recoverLead')}</p>
	<div class="field">
		<label for="r-mail">{t('signin.email')}</label>
		<input id="r-mail" class="input" type="email" autocomplete="username" autocapitalize="off" spellcheck="false" readonly={sent} bind:value={email} aria-describedby="r-err" {@attach focusFirst} />
	</div>
	{#if sent}
		<div class="field">
			<label for="r-code">{t('signin.mailCode')}</label>
			<input id="r-code" class="input mono" inputmode="numeric" autocomplete="one-time-code" maxlength="6" bind:value={code} aria-describedby="r-err" {@attach focusFirst} />
		</div>
		<div class="field">
			<label for="r-pw">{t('signin.newPassword')}</label>
			<PasswordField id="r-pw" autocomplete="new-password" bind:value={password} describedby="r-err" />
		</div>
	{/if}
	{#if error}<p class="err" id="r-err" role="alert">{error}</p>{/if}
	<button class="btn primary" type="submit" disabled={busy}>{t(sent ? 'signin.changePassword' : 'signin.sendCode')}</button>
	{#if sent}<button class="btn ghost" type="button" onclick={() => ((sent = false), (code = ''), (error = ''))}>{t('signin.resend')}</button>{/if}
	<button class="btn ghost" type="button" onclick={onclose}>{t('common.cancel')}</button>
</form>

<style>
	.form {
		display: grid;
		gap: 14px;
	}
</style>
