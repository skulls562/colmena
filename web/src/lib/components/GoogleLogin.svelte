<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, ApiError } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { homePath } from '#lib/profile.ts';
	import { errorMessage, session } from '#lib/stores.svelte.ts';
	import { cleanCode, isSecondFactor } from '#lib/totp.ts';
	import type { GoogleStart, GoogleStep } from '#lib/types.ts';
	import GoogleCode from './GoogleCode.svelte';

	/** «Entrar con Google» bajo el formulario; `active` esconde el de la contraseña mientras dura el intento. */
	let { active = $bindable(false) }: { active?: boolean } = $props();

	let start = $state<GoogleStart | null>(null);
	let need = $state<string[]>([]);
	let password = $state('');
	let code = $state('');
	let error = $state('');
	let busy = $state(false);
	$effect(() => {
		active = !!start || need.length > 0;
	});

	function reset(message = '') {
		start = null;
		need = [];
		password = code = '';
		error = message;
	}

	async function begin() {
		if (busy) return;
		busy = true;
		reset();
		try {
			start = await api.googleLoginStart();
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
		} else if (s.status !== 'done' && s.status !== 'confirm') {
			reset(failed || t(`google.${s.status}`));
		}
	}

	async function finish(e: Event) {
		e.preventDefault();
		if (busy) return;
		if (need.includes('password') && !password) return void (error = t('auth.fill'));
		if (need.includes('code') && !isSecondFactor(code)) return void (error = t('auth.codeBad'));
		busy = true;
		error = '';
		try {
			step(await api.googleLoginFinish({ ...(need.includes('password') ? { password } : {}), ...(need.includes('code') ? { code: cleanCode(code) } : {}) }));
		} catch (err) {
			// 409: el intento ya no vale y hay que pedir otro código.
			if (err instanceof ApiError && err.status === 409) reset(errorMessage(err));
			else error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<div class="google">
	{#if start}
		<GoogleCode {start} poll={() => api.googleLoginPoll()} onstep={step} oncancel={() => reset()} />
	{:else if need.length}
		<form class="google" onsubmit={finish} novalidate>
			{#if need.includes('password')}
				<p class="muted">{t('google.needPassword')}</p>
				<div class="field">
					<label for="g-pw">{t('auth.password')}</label>
					<input id="g-pw" class="input" type="password" autocomplete="current-password" bind:value={password} aria-describedby="g-err" />
				</div>
			{/if}
			{#if need.includes('code')}
				<div class="field">
					<label for="g-code">{t('auth.code')}</label>
					<input id="g-code" class="input mono" autocomplete="one-time-code" autocapitalize="off" spellcheck="false" bind:value={code} aria-describedby="g-code-h g-err" />
					<p class="hint" id="g-code-h">{t('auth.codeHelp')}</p>
				</div>
			{/if}
			<button class="btn primary" type="submit" disabled={busy}>{busy ? t('auth.entering') : t('auth.enter')}</button>
			<button class="btn ghost" type="button" onclick={() => reset()}>{t('common.cancel')}</button>
		</form>
	{:else}
		<button type="button" class="btn" disabled={busy} onclick={begin}>{t('google.signIn')}</button>
	{/if}
	{#if error}<p class="err" id="g-err" role="alert">{error}</p>{/if}
</div>

<style>
	.google {
		display: grid;
		gap: 12px;
	}
</style>
