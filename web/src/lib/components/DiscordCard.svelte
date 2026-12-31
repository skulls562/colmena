<script lang="ts">
	import { onMount } from 'svelte';
	import DiscordLogo from 'phosphor-svelte/lib/DiscordLogo';
	import Panel from './Panel.svelte';
	import { api } from '#lib/api.ts';
	import { isGuildInvite, type DiscordAccount, type DiscordCode } from '#lib/discord.ts';
	import { formatDateTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import { focusFirst } from '#lib/focus.ts';
	import { cleanCode, isSecondFactor } from '#lib/totp.ts';

	/** La tarjeta «Discord» de «Mi cuenta»: pedir el código de /vincular, ver el vínculo y quitarlo. */
	let account = $state<DiscordAccount | null>(null);
	let code = $state<DiscordCode | null>(null);
	let error = $state('');
	let busy = $state(false);
	let asking = $state(false);
	let password = $state('');
	let totpCode = $state('');
	const totp = $derived(!!session.user?.totp.enabled);
	const shared = $derived(account?.mode === 'shared');
	const command = $derived(code ? `/vincular codigo:${code.code}` : '');

	async function load() {
		try {
			account = await api.discordAccount();
			if (account.linked || !account.enabled) code = null;
		} catch (e) {
			error = errorMessage(e);
		}
	}
	onMount(load);
	// Con un código a la vista se mira cada poco si ya lo escribieron en Discord.
	$effect(() => {
		if (!code) return;
		const expires = Date.parse(code.expires_at);
		const timer = setInterval(() => (Date.now() >= expires ? (code = null) : load()), 3000);
		return () => clearInterval(timer);
	});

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
	function form(open: boolean) {
		asking = open;
		password = totpCode = error = '';
	}
	const ask = (e: Event) => (e.preventDefault(), run(async () => {
		if (!password) return void (error = t('acct.pwCurrentEmpty'));
		if (totp && !isSecondFactor(totpCode)) return void (error = t('acct.codeInvalid'));
		code = await api.discordNewCode({ password, ...(totp ? { code: cleanCode(totpCode) } : {}) });
		form(false);
	}));
	const unlink = () =>
		run(async () => {
			await api.discordUnlink();
			code = null;
			toast(t('discord.me.unlinked'));
			await load();
		});
	const copy = () =>
		run(async () => {
			await navigator.clipboard.writeText(command);
			toast(t('discord.me.copied'));
		});
</script>

<Panel id="h-my-discord" title={t('discord.me.title')} icon={DiscordLogo} hue="sky" badge={account ? t(account.linked ? 'discord.me.badgeOn' : 'discord.me.badgeOff') : ''} badgeHue={account?.linked ? 'leaf' : 'dim'}>
	{#if account}
		{#if account.linked}
			<p>{t('discord.me.linked', { name: account.discord_name, date: formatDateTime(account.linked_at ?? '') })}</p>
		{:else if !account.enabled}
			<p>{t('discord.me.disabled')}</p>
		{:else}
			<p>{t('discord.me.lead')}</p>
		{/if}
		{#if shared && !code}
			<p class="note warn">{t('discord.me.sharedWarn', { host: account.hub ?? '' })}</p>
		{/if}
		{#if shared && account.problem_code}
			<p class="err" role="alert">{t(`discord.problem.${account.problem_code}`)}</p>
		{/if}
		{#if code}
			<div role="status">
				{#if shared && isGuildInvite(account.invite_url)}
					<p>{t('discord.me.joinFirst')} <a href={account.invite_url} target="_blank" rel="noopener noreferrer">{t('discord.shared.join')}</a></p>
				{/if}
				<p>{t('discord.me.write')}</p>
				<p class="mono command">{command}</p>
				<p class="hint">{t('discord.me.expires', { date: formatDateTime(code.expires_at) })}</p>
			</div>
		{/if}
		{#if asking && account.enabled && !account.linked}
			<form class="form" onsubmit={ask} novalidate>
				<div class="field">
					<label for="dc-pw">{t('acct.pwCurrent')}</label>
					<input id="dc-pw" class="input" type="password" autocomplete="current-password" {@attach focusFirst} bind:value={password} />
				</div>
				{#if totp}
					<div class="field">
						<label for="dc-code">{t('acct.codeAny')}</label>
						<input id="dc-code" class="input mono" autocomplete="one-time-code" bind:value={totpCode} />
					</div>
				{/if}
				<div class="acts">
					<button type="button" class="btn" onclick={() => form(false)}>{t('common.cancel')}</button>
					<button class="btn primary" disabled={busy}>{t(busy && shared ? 'discord.me.reaching' : 'wizard.next')}</button>
				</div>
			</form>
		{/if}
		<div class="acts">
			{#if account.linked}<button type="button" class="btn danger" onclick={unlink} disabled={busy}>{t('discord.me.unlink')}</button>{/if}
			{#if code}<button type="button" class="btn" onclick={copy}>{t('discord.me.copy')}</button>{/if}
			{#if account.enabled && !account.linked && !asking}<button type="button" class="btn primary" onclick={() => form(true)}>{t(code ? 'discord.me.newCode' : 'discord.me.askCode')}</button>{/if}
		</div>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</Panel>

<style>
	.form {
		display: grid;
		gap: 12px;
	}
	.command {
		margin: 8px 0;
		padding: 10px 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		user-select: all;
		overflow-wrap: anywhere;
	}
	.acts {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		justify-content: flex-end;
		margin-top: 8px;
	}
</style>
