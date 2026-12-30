<script lang="ts">
	/** La verificación en dos pasos: activarla, los códigos de recuperación y quitarla. */
	import ShieldCheck from 'phosphor-svelte/lib/ShieldCheck';
	import { api, ApiError } from '#lib/api.ts';
	import Panel from './Panel.svelte';
	import QrCode from './QrCode.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { syncPush } from '#lib/pwa/push.ts';
	import { errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import { cleanCode, groupSecret, isSecondFactor, isTotpCode, recoveryFile } from '#lib/totp.ts';
	import type { TotpSetup } from '#lib/types.ts';

	const user = $derived(session.user);
	const totp = $derived(user?.totp);

	async function refresh() {
		session.user = await api.me();
	}
	// Colmena olvida los avisos de la cuenta al cerrar sus demás sesiones; este navegador sigue dentro.
	const keepNotices = () => user && syncPush(user.id);

	/* ---------- Dos pasos ---------- */
	type Phase = 'idle' | 'password' | 'scan' | 'codes' | 'disable' | 'regen';
	let phase = $state<Phase>('idle');
	let setup = $state<TotpSetup | null>(null);
	let codes = $state<string[]>([]);
	let saved = $state(false);
	let f = $state({ password: '', code: '' });
	let fErr = $state<Record<string, string>>({});
	let fTop = $state('');
	let busy = $state(false);

	function reset(p: Phase) {
		phase = p;
		f = { password: '', code: '' };
		fErr = {};
		fTop = '';
	}
	function fail(er: unknown) {
		if (er instanceof ApiError && er.field && ['password', 'code'].includes(er.field)) fErr = { [er.field]: er.message };
		else fTop = errorMessage(er);
	}
	async function run(fn: () => Promise<void>) {
		if (busy) return;
		busy = true;
		fTop = '';
		fErr = {};
		try {
			await fn();
		} catch (er) {
			fail(er);
		} finally {
			busy = false;
		}
	}
	const needPassword = () => (f.password ? true : ((fErr = { password: t('acct.pwCurrentEmpty') }), false));
	const needCode = (any = false) => ((any ? isSecondFactor(f.code) : isTotpCode(f.code)) ? true : ((fErr = { ...fErr, code: t('acct.codeInvalid') }), false));

	const start = (e: Event) => (e.preventDefault(), run(async () => {
		if (!needPassword()) return;
		setup = await api.totpStart(f.password);
		reset('scan');
	}));
	const confirm = (e: Event) => (e.preventDefault(), run(async () => {
		if (!needCode()) return;
		codes = await api.totpConfirm(cleanCode(f.code));
		keepNotices();
		saved = false;
		await refresh();
		phase = 'codes';
		setup = null;
	}));
	const disable = (e: Event) => (e.preventDefault(), run(async () => {
		if (!needPassword() || !needCode(true)) return;
		await api.totpDisable({ password: f.password, code: cleanCode(f.code) });
		keepNotices();
		await refresh();
		toast(t('acct.totpOff'));
		reset('idle');
	}));
	const regen = (e: Event) => (e.preventDefault(), run(async () => {
		if (!needPassword() || !needCode(true)) return;
		codes = await api.totpRecovery({ password: f.password, code: cleanCode(f.code) });
		saved = false;
		await refresh();
		phase = 'codes';
	}));

	async function copy(text: string, done: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast(done);
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
	function download() {
		const a = document.createElement('a');
		a.href = URL.createObjectURL(new Blob([recoveryFile(user?.username ?? '', codes)], { type: 'text/plain' }));
		a.download = 'colmena-codigos-de-recuperacion.txt';
		document.body.append(a);
		a.click();
		a.remove();
		setTimeout(() => URL.revokeObjectURL(a.href), 1000);
	}
	function finish() {
		codes = [];
		reset('idle');
	}
</script>

<Panel id="h-2fa" title={t('acct.totp')} icon={ShieldCheck} hue="leaf" badge={t(totp?.enabled ? 'hive.on' : 'hive.off')} badgeHue={totp?.enabled ? 'leaf' : totp?.required ? 'clay' : 'dim'}>
	{#if phase === 'idle'}
		{#if totp?.enabled}
			<p>{t('acct.totpOn')} <span class="muted">{t('acct.codesLeft', { n: totp.recovery_codes_left })}</span></p>
			{#if totp.recovery_codes_left <= 3}<p class="note warn">{t('acct.codesLow')}</p>{/if}
			<div class="acts">
				<button class="btn" onclick={() => reset('regen')}>{t('acct.newCodes')}</button>
				<button class="btn danger" disabled={totp.required} title={totp.required ? t('acct.cannotDisable') : ''} onclick={() => reset('disable')}>{t('acct.disable')}</button>
			</div>
			{#if totp.required}<p class="hint">{t('acct.cannotDisable')}</p>{/if}
		{:else}
			<p class="muted">{t('acct.totpOffBody')}</p>
			<div class="acts"><button class="btn primary" onclick={() => reset('password')}>{t('acct.enable')}</button></div>
		{/if}
	{:else if phase === 'password'}
		<form class="form" onsubmit={start} novalidate>
			<p class="muted">{t('acct.step1')}</p>
			<div class="field">
				<label for="t-pw">{t('acct.pwCurrent')}</label>
				<input id="t-pw" class="input" type="password" autocomplete="current-password" bind:value={f.password} aria-invalid={fErr.password ? 'true' : undefined} aria-describedby="t-pw-e" />
				<p id="t-pw-e" class="err" aria-live="polite">{fErr.password ?? ''}</p>
			</div>
			{#if fTop}<p class="err" role="alert">{fTop}</p>{/if}
			<div class="acts"><button type="button" class="btn" onclick={() => reset('idle')}>{t('common.cancel')}</button><button class="btn primary" disabled={busy}>{t('wizard.next')}</button></div>
		</form>
	{:else if phase === 'scan' && setup}
		<form class="form wide" onsubmit={confirm} novalidate>
			<div class="scan">
				<QrCode value={setup.otpauth_url} label={t('acct.qrLabel')} />
				<div class="stack">
					<p>{t('acct.step2')}</p>
					<div class="field">
						<span class="label" id="sec-l">{t('acct.secret')}</span>
						<div class="secret">
							<code class="mono" aria-labelledby="sec-l">{groupSecret(setup.secret)}</code>
							<button type="button" class="btn sm" onclick={() => copy(setup!.secret, t('acct.secretCopied'))}>{t('common.copy')}</button>
						</div>
					</div>
					<details>
						<summary>{t('acct.uri')}</summary>
						<p class="mono uri">{setup.otpauth_url}</p>
						<button type="button" class="btn sm" onclick={() => copy(setup!.otpauth_url, t('acct.uriCopied'))}>{t('acct.copyUri')}</button>
					</details>
				</div>
			</div>
			<div class="field">
				<label for="t-code">{t('acct.step3')}</label>
				<input id="t-code" class="input mono code" inputmode="numeric" autocomplete="one-time-code" maxlength="7" bind:value={f.code} aria-invalid={fErr.code ? 'true' : undefined} aria-describedby="t-code-e" />
				<p id="t-code-e" class="err" aria-live="polite">{fErr.code ?? ''}</p>
			</div>
			{#if fTop}<p class="err" role="alert">{fTop}</p>{/if}
			<div class="acts"><button type="button" class="btn" onclick={() => { setup = null; reset('idle'); }}>{t('common.cancel')}</button><button class="btn primary" disabled={busy}>{t('acct.confirm')}</button></div>
		</form>
	{:else if phase === 'codes'}
		<div class="form">
			<p class="note warn"><strong>{t('acct.codesTitle')}</strong> {t('acct.codesBody')}</p>
			<ul class="codes mono" aria-label={t('acct.codesTitle')}>{#each codes as c (c)}<li>{c}</li>{/each}</ul>
			<div class="acts">
				<button class="btn" onclick={() => copy(codes.join('\n'), t('acct.codesCopied'))}>{t('acct.copyCodes')}</button>
				<button class="btn" onclick={download}>{t('acct.downloadCodes')}</button>
			</div>
			<label class="check"><input type="checkbox" bind:checked={saved} />{t('acct.savedCodes')}</label>
			<div class="acts"><button class="btn primary" disabled={!saved} onclick={finish}>{t('acct.done')}</button></div>
		</div>
	{:else}
		<form class="form" onsubmit={phase === 'disable' ? disable : regen} novalidate>
			<p class="muted">{phase === 'disable' ? t('acct.disableLead') : t('acct.regenLead')}</p>
			<div class="field">
				<label for="t-pw2">{t('acct.pwCurrent')}</label>
				<input id="t-pw2" class="input" type="password" autocomplete="current-password" bind:value={f.password} aria-invalid={fErr.password ? 'true' : undefined} aria-describedby="t-pw2-e" />
				<p id="t-pw2-e" class="err" aria-live="polite">{fErr.password ?? ''}</p>
			</div>
			<div class="field">
				<label for="t-code2">{t('acct.codeAny')}</label>
				<input id="t-code2" class="input mono" autocomplete="one-time-code" bind:value={f.code} aria-invalid={fErr.code ? 'true' : undefined} aria-describedby="t-code2-e" />
				<p id="t-code2-e" class="err" aria-live="polite">{fErr.code ?? ''}</p>
			</div>
			{#if fTop}<p class="err" role="alert">{fTop}</p>{/if}
			<div class="acts">
				<button type="button" class="btn" onclick={() => reset('idle')}>{t('common.cancel')}</button>
				<button class="btn" class:danger={phase === 'disable'} class:solid={phase === 'disable'} class:primary={phase !== 'disable'} disabled={busy}>{phase === 'disable' ? t('acct.disable') : t('acct.newCodes')}</button>
			</div>
		</form>
	{/if}
		</Panel>

<style>
	.form {
		display: grid;
		gap: 12px;
	}
	.scan {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		gap: 16px;
		align-items: start;
	}
	.stack {
		display: grid;
		gap: 12px;
	}
	.secret {
		display: flex;
		gap: 8px;
		align-items: center;
		flex-wrap: wrap;
	}
	.secret code {
		padding: 8px 12px;
		border: 1px solid var(--edge);
		border-radius: var(--r-ctl);
		background: var(--well);
		font-size: 14px;
		letter-spacing: 0.04em;
		overflow-wrap: anywhere;
	}
	.uri {
		font-size: 12px;
		overflow-wrap: anywhere;
		color: var(--muted);
		margin: 8px 0;
	}
	summary {
		cursor: pointer;
		min-height: 32px;
		font-size: 13px;
		color: var(--muted);
	}
	.code {
		max-width: 180px;
		letter-spacing: 0.2em;
		font-size: 18px;
	}
	.codes {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 6px 16px;
		padding: 14px;
		border: 1px solid var(--edge);
		border-radius: var(--r-card);
		background: var(--well);
		font-size: 14px;
	}
	.err:empty {
		display: none;
	}
	@media (max-width: 560px) {
		.scan {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
