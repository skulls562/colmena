<script lang="ts">
	/** La contraseña: cómo se recupera la de esta cuenta y, al pedirlo, el cambio. */
	import LockKey from 'phosphor-svelte/lib/LockKey';
	import { api, ApiError } from '#lib/api.ts';
	import Panel from './Panel.svelte';
	import { focusFirst } from '#lib/focus.ts';
	import { t } from '#lib/i18n/index.ts';
	import { syncPush } from '#lib/pwa/push.ts';
	import { can, errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import { cleanCode, isSecondFactor } from '#lib/totp.ts';
	import { recovery } from '#lib/visibility.ts';

	/** `mail`: esta Colmena manda correos. */
	let { mail = false }: { mail?: boolean } = $props();

	const user = $derived(session.user);
	const totp = $derived(user?.totp);
	const lost = $derived(user ? recovery(user, mail, can.machine) : null);
	const keepNotices = () => user && syncPush(user.id);
	let open = $state(false);
	function close() {
		open = false;
		pw = { current: '', next: '', again: '', code: '' };
		pwErr = {};
		pwTop = '';
	}

	/* ---------- Contraseña ---------- */
	let pw = $state({ current: '', next: '', again: '', code: '' });
	let pwErr = $state<Record<string, string>>({});
	let pwTop = $state('');
	let pwBusy = $state(false);
	async function changePassword(e: Event) {
		e.preventDefault();
		if (pwBusy) return;
		const err: Record<string, string> = {};
		if (!pw.current) err.password = t('acct.pwCurrentEmpty');
		if (pw.next.length < 10 || pw.next.length > 128) err.new_password = t('auth.pwShort', { n: 10 });
		else if (pw.again !== pw.next) err.again = t('auth.pwMismatch');
		if (totp?.enabled && !isSecondFactor(pw.code)) err.code = t('acct.codeInvalid');
		pwErr = err;
		pwTop = '';
		if (Object.keys(err).length) return;
		pwBusy = true;
		try {
			await api.changePassword({ password: pw.current, new_password: pw.next, ...(totp?.enabled ? { code: cleanCode(pw.code) } : {}) });
			pw = { current: '', next: '', again: '', code: '' };
			open = false;
			toast(t('acct.pwChanged'));
			keepNotices();
		} catch (er) {
			if (er instanceof ApiError && er.field) pwErr = { [er.field]: er.message };
			else pwTop = errorMessage(er);
		} finally {
			pwBusy = false;
		}
	}

	// Las dos frases que la llevan la escriben igual en ambos idiomas.
	const COMMAND = 'colmena init --reset';
</script>

<Panel id="h-pw" title={t('acct.password')} icon={LockKey}>
	{#if lost}
		<div class="lost">
			<strong>{t('recover.title')}</strong>
			<p>{t(lost.why, { email: user?.username ?? '' })}{#if lost.terminal}{@const [before, after] = t(lost.terminal).split(COMMAND)}&nbsp;{before}{#if after !== undefined}<code>{COMMAND}</code>{after}{/if}{/if}</p>
		</div>
	{/if}
	{#if open}
		<form class="form" onsubmit={changePassword} novalidate>
			<div class="field">
				<label for="p-cur">{t('acct.pwCurrent')}</label>
				<input id="p-cur" class="input" type="password" autocomplete="current-password" {@attach focusFirst} bind:value={pw.current} aria-invalid={pwErr.password ? 'true' : undefined} aria-describedby="p-cur-e" />
				<p id="p-cur-e" class="err" aria-live="polite">{pwErr.password ?? ''}</p>
			</div>
			<div class="field">
				<label for="p-new">{t('acct.pwNew')}</label>
				<input id="p-new" class="input" type="password" autocomplete="new-password" bind:value={pw.next} aria-invalid={pwErr.new_password ? 'true' : undefined} aria-describedby="p-new-e" />
				<p id="p-new-e" class={pwErr.new_password ? 'err' : 'hint'} aria-live="polite">{pwErr.new_password ?? t('auth.pwHelp', { n: 10 })}</p>
			</div>
			<div class="field">
				<label for="p-again">{t('auth.confirm')}</label>
				<input id="p-again" class="input" type="password" autocomplete="new-password" bind:value={pw.again} aria-invalid={pwErr.again ? 'true' : undefined} aria-describedby="p-again-e" />
				<p id="p-again-e" class="err" aria-live="polite">{pwErr.again ?? ''}</p>
			</div>
			{#if totp?.enabled}
				<div class="field">
					<label for="p-code">{t('acct.codeAny')}</label>
					<input id="p-code" class="input mono" autocomplete="one-time-code" bind:value={pw.code} aria-invalid={pwErr.code ? 'true' : undefined} aria-describedby="p-code-e" />
					<p id="p-code-e" class="err" aria-live="polite">{pwErr.code ?? ''}</p>
				</div>
			{/if}
			<p class="hint">{t('acct.pwSessions')}</p>
			{#if pwTop}<p class="err" role="alert">{pwTop}</p>{/if}
			<div class="acts">
				<button type="button" class="btn" onclick={close}>{t('common.cancel')}</button>
				<button class="btn primary" disabled={pwBusy}>{pwBusy ? t('common.saving') : t('acct.pwChange')}</button>
			</div>
		</form>
	{:else}
		<div class="acts"><button type="button" class="btn" onclick={() => (open = true)}>{t('acct.pwChange')}</button></div>
	{/if}
</Panel>

<style>
	.form {
		display: grid;
		gap: 12px;
	}
	.lost {
		padding: 10px 12px;
		border-radius: var(--r-ctl);
		background: var(--well);
		font-size: 14px;
		color: var(--muted);
		overflow-wrap: anywhere;
	}
	/* La orden no se parte en «--» y «reset». */
	.lost code {
		white-space: nowrap;
	}
	.lost strong {
		color: var(--text);
	}
	.err:empty {
		display: none;
	}
</style>
