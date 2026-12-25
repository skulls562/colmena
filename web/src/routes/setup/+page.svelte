<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api, ApiError } from '#lib/api.ts';
	import AuthCard from '#lib/components/AuthCard.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, session } from '#lib/stores.svelte.ts';
	import { looksLikeSetupCode, normalizeSetupCode } from '#lib/totp.ts';

	const MIN = 10;
	let setupCode = $state('');
	let serverErrs = $state<Record<string, string>>({});
	let username = $state('');
	let password = $state('');
	let confirm = $state('');
	let show = $state(false);
	let busy = $state(false);
	let touched = $state(false);
	let error = $state<string | null>(null);

	// La aplicación de Windows abre esta página con el código puesto. Va tras «#», que nunca sale del navegador.
	onMount(() => {
		const code = new URLSearchParams(location.hash.slice(1)).get('codigo');
		if (!code) return;
		setupCode = code;
		history.replaceState(history.state, '', location.pathname);
	});

	const codeErr = $derived(looksLikeSetupCode(setupCode) ? null : t('auth.setupCodeShort'));
	const userErr = $derived(/^[A-Za-z0-9._-]{3,32}$/.test(username.trim()) ? null : t('auth.userInvalid'));
	const pwErr = $derived(password.length < MIN || password.length > 128 ? t('auth.pwShort', { n: MIN }) : null);
	const cfErr = $derived(confirm !== password ? t('auth.pwMismatch') : null);

	async function submit(e: Event) {
		e.preventDefault();
		touched = true;
		serverErrs = {};
		if (codeErr || userErr || pwErr || cfErr || busy) {
			if (codeErr) document.getElementById('scode')?.focus();
			return;
		}
		busy = true;
		error = null;
		try {
			session.user = await api.setup({ username: username.trim().toLowerCase(), password, setup_code: normalizeSetupCode(setupCode) });
			session.status = 'authed';
			goto('/');
		} catch (err) {
			if (err instanceof ApiError && ['setup_code', 'username', 'password'].includes(err.field)) {
				serverErrs = { [err.field]: err.message };
				document.getElementById(err.field === 'setup_code' ? 'scode' : err.field === 'username' ? 'user' : 'pw')?.focus();
			} else error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('auth.setup.title')} · Colmena</title></svelte:head>

<AuthCard title={t('auth.setup.title')} lead={t('auth.setup.lead')}>
	<form class="form" onsubmit={submit} novalidate>
		<div class="field">
			<label for="scode">{t('auth.setupCode')}</label>
			<input id="scode" class="input mono" bind:value={setupCode} autocomplete="off" autocapitalize="characters" spellcheck="false" placeholder="K7QM-2XPD-RT5A" aria-invalid={(touched && codeErr) || serverErrs.setup_code ? 'true' : undefined} aria-describedby="scode-h" />
			<p class={(touched && codeErr) || serverErrs.setup_code ? 'err' : 'hint'} id="scode-h" aria-live="polite">{serverErrs.setup_code ?? (touched && codeErr ? codeErr : t('auth.setupCodeHelp'))}</p>
			<details class="where">
				<summary>{t('auth.setupCodeWhere')}</summary>
				<ul>
					<li>{t('auth.setupCodeWhere1')}</li>
					<li>{t('auth.setupCodeWhere2')}</li>
					<li>{t('auth.setupCodeWhere3')}</li>
				</ul>
			</details>
		</div>
		<div class="field">
			<label for="user">{t('auth.username')}</label>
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
		<button class="btn primary" type="submit" disabled={busy}>{busy ? t('auth.creating') : t('auth.setup.create')}</button>
	</form>
	{#snippet aside()}{t('auth.setup.aside')}{/snippet}
</AuthCard>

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
	.where {
		font-size: 13px;
		color: var(--muted);
	}
	.where summary {
		cursor: pointer;
		min-height: 32px;
		display: flex;
		align-items: center;
	}
	.where ul {
		margin: 4px 0 0;
		padding-left: 18px;
		list-style: disc;
		display: grid;
		gap: 4px;
	}
</style>
