<script lang="ts">
	import { onMount } from 'svelte';
	import CloudArrowUp from 'phosphor-svelte/lib/CloudArrowUp';
	import Archive from 'phosphor-svelte/lib/Archive';
	import Key from 'phosphor-svelte/lib/Key';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { focusFirst } from '#lib/focus.ts';
	import { inApp, openPicker } from '#lib/google.ts';
	import { api, ApiError } from '#lib/api.ts';
	import { formatBytes, formatDateTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import { cleanCode, isSecondFactor } from '#lib/totp.ts';
	import type { CloudCopy, CloudStatus, GoogleStart, GoogleStep } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import FormDialog from './FormDialog.svelte';
	import GoogleCode from './GoogleCode.svelte';
	import Panel from './Panel.svelte';
	import { can } from '#lib/stores.svelte.ts';
	import { cloudParts } from '#lib/visibility.ts';
	import ProofAsk from './ProofAsk.svelte';

	const totp = $derived(!!session.user?.totp.enabled);
	let status = $state<CloudStatus | null>(null);
	let copies = $state<CloudCopy[] | null>(null);
	let error = $state('');
	let listError = $state('');
	/** La nube es de otra cuenta: no hay nada que ofrecer. */
	let taken = $state(false);
	/** Este navegador está en el equipo y se elige la cuenta sin código. */
	let picker = $state(false);
	const parts = $derived(status ? cloudParts(status, picker) : null);

	/* Conectar Drive */
	let asking = $state(false);
	let start = $state<GoogleStart | null>(null);
	let email = $state('');
	let password = $state('');
	let code = $state('');
	let busy = $state(false);
	let disconnectOpen = $state(false);

	/* Clave: `shown` solo vive mientras está en pantalla. */
	let shown = $state('');
	let writing = $state(false);
	let typed = $state('');
	let proof = $state<ProofAsk>();

	let recoverFor = $state<CloudCopy | null>(null);
	let recoverOpen = $state(false);

	async function show(next: CloudStatus) {
		status = next;
		copies = null;
		listError = '';
		if (next.drive !== 'ok' || next.key !== 'ready') return;
		try {
			copies = await api.listAllCloud();
		} catch (e) {
			listError = errorMessage(e);
		}
	}
	async function load() {
		error = '';
		try {
			picker = !!(await api.health()).google_picker;
			await show(await api.cloudStatus());
		} catch (e) {
			if (e instanceof ApiError && e.status === 409) taken = true;
			else error = errorMessage(e);
		}
	}
	// Desde el aviso del inicio (conectar) o de vuelta de Google (google=drive).
	onMount(async () => {
		const wanted = page.url.searchParams.get('conectar');
		const back = page.url.searchParams.get('google') === 'drive';
		if (back) start = { interval: 1, expires_at: '' };
		await load();
		if (wanted === 'drive' && parts?.connect && status?.drive !== 'ok') asking = true;
		if (!wanted && !back) return;
		document.getElementById(wanted === 'clave' ? 'h-key' : 'h-drive')?.scrollIntoView({ block: 'start' });
		goto(page.url.pathname, { replace: true, reset: false });
	});

	function reset(message = '') {
		asking = false;
		start = null;
		email = password = code = '';
		error = message;
	}
	async function run(fn: () => Promise<void>) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			await fn();
		} catch (e) {
			error = errorMessage(e);
		} finally {
			busy = false;
		}
	}
	const begin = (e: Event) => (e.preventDefault(), run(async () => {
		if (!password) return void (error = t('acct.pwCurrentEmpty'));
		if (totp && !isSecondFactor(code)) return void (error = t('acct.codeInvalid'));
		start = await api.googleLinkStart({ password, drive: true, app: inApp(), ...(totp ? { code: cleanCode(code) } : {}) });
		openPicker(start);
		asking = false;
		password = code = '';
	}));
	function step(s: GoogleStep, failed: string) {
		if (s.status === 'confirm') {
			start = null;
			email = s.email ?? '';
		} else reset(failed || (s.status === 'denied' ? t('google.denied') : t('google.expired')));
	}
	const confirm = () => run(async () => {
		await api.googleLinkConfirm();
		reset();
		toast(t('cloud.connectedToast'));
		await load();
	});
	const disconnect = () => run(async () => {
		await show(await api.disconnectDrive());
		toast(t('cloud.disconnected'));
	});

	function askKey(get: 'createCloudKey' | 'showCloudKey') {
		proof?.ask({
			title: t('cloud.proofTitle'),
			lead: t('cloud.proofLead'),
			run: async (p) => {
				shown = (await api[get](p)).key;
				await load();
			}
		});
	}
	function importKey(e: Event) {
		e.preventDefault();
		const key = typed.trim();
		if (!key) return void (error = t('auth.fill'));
		proof?.ask({
			title: t('cloud.proofTitle'),
			lead: status?.key === 'ready' ? t('cloud.keyReplace') : t('cloud.proofLead'),
			run: async (p) => {
				const next = await api.importCloudKey(key, p);
				writing = false;
				typed = shown = '';
				toast(t('cloud.keySaved'));
				await show(next);
			}
		});
	}
	async function copyKey() {
		try {
			await navigator.clipboard.writeText(shown);
			toast(t('google.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
	async function recover(v: Record<string, string | number | boolean>) {
		if (!recoverFor) return;
		const out = await api.recoverCloud(recoverFor.server, recoverFor.id, String(v.name).trim());
		toast(t('cloud.recoverStarted'));
		await goto(`/i/${out.instance}`);
	}
</script>

{#if taken}
	<Panel id="h-drive" title="Google Drive" icon={CloudArrowUp} hue="sky" badge={t('hive.unavailable')} wide>
		<p class="muted">{t('signin.cloudTaken')}</p>
	</Panel>
{:else}
	<Panel id="h-drive" title="Google Drive" lead={t('cloud.lead')} icon={CloudArrowUp} hue="sky" badge={status ? t(status.drive === 'ok' ? 'hive.connected' : status.drive === 'broken' ? 'hive.broken' : parts?.connect ? 'hive.disconnected' : 'hive.unavailable') : ''} badgeHue={status?.drive === 'ok' ? 'leaf' : status?.drive === 'broken' ? 'clay' : 'dim'}>
	{#if !status}
		{#if !error}<div class="skeleton" style="height:80px" aria-busy="true"></div>{/if}
	{:else if start}
		<GoogleCode {start} poll={() => api.googleLinkPoll()} onstep={step} oncancel={() => reset()} />
	{:else if email}
		<p>{t('cloud.confirm', { email })}</p>
		<div class="acts">
			<button type="button" class="btn" onclick={() => reset()}>{t('common.cancel')}</button>
			<button type="button" class="btn primary" disabled={busy} onclick={confirm}>{t('google.confirmButton')}</button>
		</div>
	{:else if asking}
		<form class="form" onsubmit={begin} novalidate>
			<p class="muted">{t('cloud.connectLead')}</p>
			<div class="field">
				<label for="cl-pw">{t('acct.pwCurrent')}</label>
				<input id="cl-pw" class="input" type="password" autocomplete="current-password" bind:value={password} {@attach focusFirst} />
			</div>
			{#if totp}
				<div class="field">
					<label for="cl-code">{t('acct.codeAny')}</label>
					<input id="cl-code" class="input mono" autocomplete="one-time-code" bind:value={code} />
				</div>
			{/if}
			<div class="acts">
				<button type="button" class="btn" onclick={() => reset()}>{t('common.cancel')}</button>
				<button class="btn primary" disabled={busy}>{t('wizard.next')}</button>
			</div>
		</form>
	{:else}
		{#if status.drive === 'ok'}
			<p>{t('cloud.connected', { email: status.email })}</p>
			<div class="acts"><button type="button" class="btn danger" disabled={busy} onclick={() => (disconnectOpen = true)}>{t('cloud.disconnect')}</button></div>
		{:else}
			{#if status.drive === 'broken'}<p class="note bad" role="alert">{t('cloud.broken')}</p>{/if}
			{#if parts?.connect}
				<div class="acts">
					<button type="button" class="btn primary" onclick={() => ((asking = true), (error = ''))}>{t(status.drive === 'broken' ? 'cloud.reconnect' : 'cloud.connect')}</button>
				</div>
			{:else}
				<p class="muted">{t(can.machine ? 'cloud.noGoogle' : 'cloud.noGoogleOther')}</p>
				{#if can.machine}<div class="acts"><a class="btn" href="/admin?seccion=conexiones">{t('hive.goConnections')}</a></div>{/if}
			{/if}
		{/if}
		{#if parts && !parts.copies && (parts.connect || status.drive === 'ok')}<p class="hint">{t('cloud.listNotReady')}</p>{/if}
		{#if status.drive !== 'off'}<p class="hint">{t('google.permissions')} <a href="https://myaccount.google.com/permissions" target="_blank" rel="noopener noreferrer">{t('google.permissionsLink')}<span class="sr-only"> {t('admin.cf.newTab')}</span></a>.</p>{/if}
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	</Panel>

	{#if status && parts?.key}
		<Panel id="h-key" title={t('cloud.key')} lead={t('cloud.keyLead')} icon={Key} hue="wax" badge={t(status.key === 'ready' ? 'hive.ready' : status.key === 'none' ? 'hive.missing' : 'hive.broken')} badgeHue={status.key === 'ready' ? 'leaf' : status.key === 'none' ? 'dim' : 'clay'}>
		{#if shown}
			<p>{t('cloud.keyNow')}</p>
			<output class="key mono">{shown}</output>
			<div class="acts">
				<button type="button" class="btn" onclick={copyKey}>{t('common.copy')}</button>
				<button type="button" class="btn primary" onclick={() => (shown = '')}>{t('cloud.keyDone')}</button>
			</div>
		{:else if writing}
			<form class="form" onsubmit={importKey} novalidate>
				<div class="field">
					<label for="cl-key">{t('cloud.keyInput')}</label>
					<input id="cl-key" class="input mono" autocomplete="off" spellcheck="false" bind:value={typed} />
				</div>
				<div class="acts">
					<button type="button" class="btn" onclick={() => ((writing = false), (typed = ''))}>{t('common.cancel')}</button>
					<button class="btn primary">{t('cloud.keyUse')}</button>
				</div>
			</form>
		{:else}
			<p>{t(status.key === 'ready' ? 'cloud.keyReady' : status.key === 'none' ? 'cloud.keyNone' : 'cloud.keyUnreadable')}</p>
			<div class="acts">
				{#if status.key === 'none'}<button type="button" class="btn primary" onclick={() => askKey('createCloudKey')}>{t('cloud.keyCreate')}</button>{/if}
				{#if status.key === 'ready'}<button type="button" class="btn" onclick={() => askKey('showCloudKey')}>{t('cloud.keyShow')}</button>{/if}
				<button type="button" class="btn ghost" onclick={() => (writing = true)}>{t('cloud.keyWrite')}</button>
			</div>
		{/if}
		</Panel>
	{/if}

	{#if parts?.copies}
		<Panel id="h-copies" title={t('cloud.list')} lead={`${t('cloud.note')} ${t('cloud.otherComputer')}`} icon={Archive} hue="pollen" wide>
		{#if listError}
			<p class="err" role="alert">{listError}</p>
			<div class="acts"><button type="button" class="btn" onclick={load}>{t('common.retry')}</button></div>
		{:else if !copies}
			<div class="skeleton" style="height:80px" aria-busy="true"></div>
		{:else if !copies.length}
			<p>{t('cloud.listNone')}</p>
		{:else}
			<ul class="list">
				{#each copies as c (c.server + c.id)}
					<li>
						<div>
							<strong>{c.label || c.server}</strong>
							<div class="muted sub">{formatDateTime(c.created_at)} · {formatBytes(c.size)} · {t('cloud.server')} {c.server}</div>
						</div>
						<button type="button" class="btn sm" onclick={() => ((recoverFor = c), (recoverOpen = true))}>{t('cloud.recover')}</button>
					</li>
				{/each}
			</ul>
		{/if}
		</Panel>
	{/if}
{/if}

<ProofAsk bind:this={proof} />
<ConfirmDialog bind:open={disconnectOpen} title={t('cloud.disconnectTitle')} body={t('cloud.disconnectBody')} confirmLabel={t('cloud.disconnect')} onconfirm={disconnect} />
<FormDialog
	bind:open={recoverOpen}
	title={t('cloud.recover')}
	lead={t('cloud.recoverLead')}
	fields={[{ key: 'name', label: t('cloud.recoverName'), optional: true, placeholder: recoverFor?.label ?? '' }]}
	submitLabel={t('cloud.recover')}
	onsubmit={recover}
/>

<style>
	.form {
		display: grid;
		gap: 14px;
		max-width: 460px;
	}
	.key {
		justify-self: start;
		padding: 8px 14px;
		border: 1px solid var(--edge);
		border-radius: var(--r-ctl);
		background: var(--well);
		font-size: 18px;
		overflow-wrap: anywhere;
		user-select: all;
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 8px;
	}
	.list li {
		display: flex;
		flex-wrap: wrap;
		gap: 8px 16px;
		align-items: center;
		justify-content: space-between;
		border-top: 1px solid var(--rule);
		padding-top: 8px;
	}
	.sub {
		font-size: 13px;
	}
</style>
