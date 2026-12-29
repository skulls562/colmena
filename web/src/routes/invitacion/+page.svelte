<script lang="ts">
	import { validName } from '#lib/username.ts';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api, ApiError } from '#lib/api.ts';
	import AuthCard from '#lib/components/AuthCard.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { disablePush } from '#lib/pwa/push.ts';
	import { errorMessage, session } from '#lib/stores.svelte.ts';

	const MIN = 10;
	let token = '';
	let phase = $state<'checking' | 'bad' | 'ready'>('checking');
	let username = $state('');
	let displayName = $state('');
	let password = $state('');
	let confirm = $state('');
	let errs = $state<Record<string, string>>({});
	let error = $state('');
	let busy = $state(false);

	// El token va tras «#», que no llega al servidor; se quita de la barra nada más leerlo.
	onMount(async () => {
		token = location.hash.slice(1);
		if (token) history.replaceState(history.state, '', location.pathname);
		try {
			if (!token) throw new ApiError(404, '', 'invite_invalid');
			await api.checkInvite(token);
			phase = 'ready';
		} catch (e) {
			phase = 'bad';
			if (!(e instanceof ApiError && e.code === 'invite_invalid')) error = errorMessage(e);
		}
	});

	async function logout() {
		await Promise.race([disablePush(), new Promise((r) => setTimeout(r, 3000))]);
		await api.logout().catch(() => {});
		session.user = null;
		session.status = 'anon';
	}

	async function submit(e: Event) {
		e.preventDefault();
		if (busy) return;
		const err: Record<string, string> = {};
		if (!validName(username)) err.username = t('auth.userInvalid');
		if (password.length < MIN || password.length > 128) err.password = t('auth.pwShort', { n: MIN });
		else if (confirm !== password) err.confirm = t('auth.pwMismatch');
		errs = err;
		error = '';
		if (Object.keys(err).length) return;
		busy = true;
		try {
			session.user = await api.acceptInvite({ token, username: username.trim().toLowerCase(), password, ...(displayName.trim() ? { display_name: displayName.trim() } : {}) });
			session.status = 'authed';
			goto('/');
		} catch (er) {
			if (er instanceof ApiError && er.code === 'invite_invalid') phase = 'bad';
			else if (er instanceof ApiError && ['username', 'password', 'display_name'].includes(er.field)) errs = { [er.field]: er.message };
			else error = errorMessage(er);
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('invite.pageTitle')} · Colmena</title></svelte:head>

<AuthCard title={t('invite.pageTitle')} lead={t('invite.pageLead')}>
	{#if session.status === 'authed' && !busy}
		<p class="note warn" role="status">{t('invite.signedIn', { name: session.user?.username ?? '' })}</p>
		<button class="btn" type="button" onclick={logout}>{t('invite.logout')}</button>
	{:else if phase === 'checking'}
		<p class="muted" role="status">{t('invite.checking')}</p>
	{:else if phase === 'bad'}
		<p class="note bad" role="alert">{error || t('invite.bad')}</p>
		<a class="btn" href="/login">{t('invite.toLogin')}</a>
	{:else}
		<form class="form" onsubmit={submit} novalidate>
			<div class="field">
				<label for="user">{t('auth.username')}</label>
				<input id="user" class="input" bind:value={username} autocomplete="username" autocapitalize="off" spellcheck="false" aria-invalid={errs.username ? 'true' : undefined} aria-describedby="user-e" />
				<p class="err" id="user-e" aria-live="polite">{errs.username ?? ''}</p>
			</div>
			<div class="field">
				<label for="name">{t('profile.name')}</label>
				<input id="name" class="input" bind:value={displayName} maxlength="40" autocomplete="nickname" aria-invalid={errs.display_name ? 'true' : undefined} aria-describedby="name-e" />
				<p class="err" id="name-e" aria-live="polite">{errs.display_name ?? ''}</p>
			</div>
			<div class="field">
				<label for="pw">{t('auth.password')}</label>
				<input id="pw" class="input" type="password" bind:value={password} autocomplete="new-password" aria-invalid={errs.password ? 'true' : undefined} aria-describedby="pw-h" />
				<p class={errs.password ? 'err' : 'hint'} id="pw-h" aria-live="polite">{errs.password ?? t('auth.pwHelp', { n: MIN })}</p>
			</div>
			<div class="field">
				<label for="pw2">{t('auth.confirm')}</label>
				<input id="pw2" class="input" type="password" bind:value={confirm} autocomplete="new-password" aria-invalid={errs.confirm ? 'true' : undefined} aria-describedby="pw2-e" />
				<p class="err" id="pw2-e" aria-live="polite">{errs.confirm ?? ''}</p>
			</div>
			{#if error}<p class="err" role="alert">{error}</p>{/if}
			<button class="btn primary" type="submit" disabled={busy}>{busy ? t('auth.creating') : t('invite.accept')}</button>
		</form>
	{/if}
	{#snippet aside()}{t('invite.pageAside')}{/snippet}
</AuthCard>

<style>
	.form {
		display: grid;
		gap: 12px;
	}
	.err:empty {
		display: none;
	}
</style>
