<script lang="ts">
	import { ApiError } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { Credentials } from '#lib/types.ts';
	import { validName } from '#lib/username.ts';

	/** Usuario y contraseña de una cuenta nueva: la del primer administrador y la del registro. */
	let { submitLabel, create }: { submitLabel: string; create: (c: Credentials) => Promise<void> } = $props();

	const MIN = 10;
	let serverErrs = $state<Record<string, string>>({});
	let username = $state('');
	let password = $state('');
	let confirm = $state('');
	let show = $state(false);
	let busy = $state(false);
	let touched = $state(false);
	let error = $state<string | null>(null);

	const userErr = $derived(validName(username) ? null : t('auth.userInvalid'));
	const pwErr = $derived(password.length < MIN || password.length > 128 ? t('auth.pwShort', { n: MIN }) : null);
	const cfErr = $derived(confirm !== password ? t('auth.pwMismatch') : null);

	async function submit(e: Event) {
		e.preventDefault();
		touched = true;
		serverErrs = {};
		if (userErr || pwErr || cfErr || busy) return;
		busy = true;
		error = null;
		try {
			await create({ username: username.trim().toLowerCase(), password });
		} catch (err) {
			if (err instanceof ApiError && ['username', 'password'].includes(err.field)) {
				serverErrs = { [err.field]: errorMessage(err) };
				document.getElementById(err.field === 'username' ? 'user' : 'pw')?.focus();
			} else error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<form class="form" onsubmit={submit} novalidate>
	<div class="field">
		<label for="user">{t('auth.userOrEmail')}</label>
		<input id="user" class="input" bind:value={username} autocomplete="username" autocapitalize="off" spellcheck="false" aria-invalid={touched && userErr ? 'true' : undefined} aria-describedby="user-e" />
		<p class="err" id="user-e" aria-live="polite">{serverErrs.username ?? (touched ? (userErr ?? '') : '')}</p>
	</div>
	<div class="field">
		<label for="pw">{t('auth.password')}</label>
		<div class="pw">
			<input id="pw" class="input" type={show ? 'text' : 'password'} bind:value={password} autocomplete="new-password" aria-invalid={touched && pwErr ? 'true' : undefined} aria-describedby="pw-h" />
			<button type="button" class="btn sm ghost" aria-pressed={show} onclick={() => (show = !show)}>{show ? t('auth.hide') : t('auth.show')}</button>
		</div>
		<p class={serverErrs.password || (touched && pwErr) ? 'err' : 'hint'} id="pw-h" aria-live="polite">{serverErrs.password ?? (touched && pwErr ? pwErr : t('auth.pwHelp', { n: MIN }))}</p>
	</div>
	<div class="field">
		<label for="pw2">{t('auth.confirm')}</label>
		<input id="pw2" class="input" type={show ? 'text' : 'password'} bind:value={confirm} autocomplete="new-password" aria-invalid={touched && cfErr ? 'true' : undefined} aria-describedby="pw2-e" />
		<p class="err" id="pw2-e" aria-live="polite">{touched ? (cfErr ?? '') : ''}</p>
	</div>
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	<button class="btn primary" type="submit" disabled={busy}>{busy ? t('auth.creating') : submitLabel}</button>
</form>

<style>
	.form {
		display: grid;
		gap: 12px;
	}
	.pw {
		display: flex;
		gap: 6px;
	}
	.err:empty {
		display: none;
	}
</style>
