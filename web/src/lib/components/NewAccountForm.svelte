<script lang="ts">
	import { api, ApiError } from '#lib/api.ts';
	import { focusFirst } from '#lib/focus.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Credentials } from '#lib/types.ts';
	import { validName } from '#lib/username.ts';
	import PasswordField from './PasswordField.svelte';

	/**
	 * Usuario y contraseña de una cuenta nueva: la primera y la del registro. Con un correo, el registro pide además el
	 * código que se le manda; `mail` dice si esta Colmena puede mandarlo.
	 */
	let {
		submitLabel,
		create,
		mail = false,
		first = false
	}: { submitLabel: string; create: (c: Credentials) => Promise<void>; mail?: boolean; first?: boolean } = $props();

	const MIN = 10;
	let serverErrs = $state<Record<string, string>>({});
	let username = $state('');
	let password = $state('');
	let confirm = $state('');
	let code = $state('');
	/** A qué correo se mandó el código. */
	let sentTo = $state('');
	let show = $state(false);
	let busy = $state(false);
	let touched = $state(false);
	let error = $state<string | null>(null);

	const name = $derived(username.trim().toLowerCase());
	// En el primer arranque o sin envío de correos no se ofrece el correo.
	const offersMail = $derived(mail && !first);
	const isMail = $derived(name.includes('@'));
	const noMail = $derived(!isMail ? null : first ? t('signin.firstNoEmail') : !mail ? t('signin.noEmail') : null);
	const sent = $derived(isMail && sentTo === name);
	const userErr = $derived(validName(username) ? null : t(offersMail ? 'auth.userInvalid' : 'auth.userInvalidNoMail'));
	const pwErr = $derived(password.length < MIN || password.length > 128 ? t('auth.pwShort', { n: MIN }) : null);
	const cfErr = $derived(confirm !== password ? t('auth.pwMismatch') : null);

	async function send() {
		await api.registerCode({ username: name, password });
		sentTo = name;
		code = '';
	}

	async function run(fn: () => Promise<void>) {
		if (busy) return;
		busy = true;
		error = null;
		serverErrs = {};
		try {
			await fn();
		} catch (err) {
			if (err instanceof ApiError && ['username', 'password', 'code'].includes(err.field)) {
				serverErrs = { [err.field]: errorMessage(err) };
				document.getElementById({ username: 'user', password: 'pw', code: 'mail-code' }[err.field] ?? '')?.focus();
			} else error = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	function submit(e: Event) {
		e.preventDefault();
		touched = true;
		serverErrs = {};
		if (noMail) return void document.getElementById('user')?.focus();
		if (userErr || pwErr || cfErr) return;
		if (sent && !code.trim()) return void (serverErrs = { code: t('signin.writeCode') });
		run(async () => {
			if (isMail && !sent) await send();
			else await create({ username: name, password, ...(sent ? { code: code.trim() } : {}) });
		});
	}
</script>

<form class="form" onsubmit={submit} novalidate>
	<div class="field">
		<label for="user">{t(offersMail ? 'auth.userOrEmail' : 'auth.username')}</label>
		<input id="user" class="input" bind:value={username} autocomplete="username" autocapitalize="off" spellcheck="false" aria-invalid={(touched && userErr) || noMail ? 'true' : undefined} aria-describedby="user-e" {@attach focusFirst} />
		<p class="err" id="user-e" aria-live="polite">{serverErrs.username ?? noMail ?? (touched ? (userErr ?? '') : '')}</p>
	</div>
	<div class="field">
		<label for="pw">{t('auth.password')}</label>
		<PasswordField id="pw" autocomplete="new-password" bind:value={password} bind:show invalid={!!(touched && pwErr)} describedby="pw-h" />
		<p class={serverErrs.password || (touched && pwErr) ? 'err' : 'hint'} id="pw-h" aria-live="polite">{serverErrs.password ?? (touched && pwErr ? pwErr : t('auth.pwHelp', { n: MIN }))}</p>
	</div>
	<div class="field">
		<label for="pw2">{t('auth.confirm')}</label>
		<input id="pw2" class="input" type={show ? 'text' : 'password'} bind:value={confirm} autocomplete="new-password" aria-invalid={touched && cfErr ? 'true' : undefined} aria-describedby="pw2-e" />
		<p class="err" id="pw2-e" aria-live="polite">{touched ? (cfErr ?? '') : ''}</p>
	</div>
	{#if sent}
		<div class="field">
			<label for="mail-code">{t('signin.mailCode')}</label>
			<input id="mail-code" class="input mono" inputmode="numeric" autocomplete="one-time-code" maxlength="6" bind:value={code} aria-invalid={serverErrs.code ? 'true' : undefined} aria-describedby="mail-code-h" {@attach focusFirst} />
			<p class={serverErrs.code ? 'err' : 'hint'} id="mail-code-h" aria-live="polite">{serverErrs.code ?? t('signin.codeSent', { email: sentTo })}</p>
		</div>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	<button class="btn primary" type="submit" disabled={busy}>{busy ? t('auth.creating') : isMail && !sent && !noMail ? t('signin.sendCode') : submitLabel}</button>
	{#if sent}<button class="btn ghost" type="button" disabled={busy} onclick={() => run(send)}>{t('signin.resend')}</button>{/if}
</form>

<style>
	.form {
		display: grid;
		gap: 12px;
	}
	.err:empty {
		display: none;
	}
</style>
