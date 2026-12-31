<script lang="ts">
	import { onMount } from 'svelte';
	import DiscordLogo from 'phosphor-svelte/lib/DiscordLogo';
	import Panel from '#lib/components/Panel.svelte';
	import ProofAsk from '#lib/components/ProofAsk.svelte';
	import { api } from '#lib/api.ts';
	import AdminDiscordHub from './AdminDiscordHub.svelte';
	import { hubHost, isGuildInvite, isInviteUrl, type DiscordMode, type DiscordSettings } from '#lib/discord.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';

	/** El bot de Discord de esta Colmena: apagado, el compartido de una central o uno propio. El token se escribe y no vuelve. */
	let info = $state<DiscordSettings | null>(null);
	let token = $state('');
	let error = $state('');
	let proof = $state<ProofAsk>();
	/** Lo que se está mirando; nada cambia hasta confirmarlo. */
	let picked = $state<DiscordMode | null>(null);
	// Sin central no se habla del bot compartido: queda la pantalla del bot propio, como siempre.
	const view = $derived(info?.hub ? (picked ?? info.mode) : 'own');
	const host = $derived(hubHost(info?.hub ?? null));
	const MODES: DiscordMode[] = ['off', 'shared', 'own'];

	async function load() {
		try {
			info = await api.discordSettings();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	onMount(load);
	// Mientras conecta se vuelve a preguntar, hasta que entra o dice por qué no. La central puede volver sola.
	$effect(() => {
		if (!info || info.mode === 'off' || info.connected || info.idle) return;
		if (info.problem_code && info.problem_code !== 'hub_offline') return;
		const timer = setTimeout(load, info.problem_code ? 15000 : 2000);
		return () => clearTimeout(timer);
	});

	function ask(run: Parameters<ProofAsk['ask']>[0]['run'], danger = false, cancel?: () => void, lead = t('discord.proofLead')) {
		proof?.ask({ title: t('discord.proofTitle'), lead, danger, run, cancel });
	}
	const use = (mode: DiscordMode) =>
		ask(
			async (p) => {
				info = await api.discordSetMode(mode, p);
				picked = null;
				toast(t('settings.saved'));
			},
			mode === 'off',
			undefined,
			mode === 'shared' ? t('discord.shared.warn', { host }) : t('discord.modeLead')
		);
	function save(e: Event) {
		e.preventDefault();
		error = '';
		let value = token.trim();
		if (!value) return void (error = t('discord.tokenEmpty'));
		ask(
			async (p) => {
				info = await api.discordSaveToken(value, p);
				value = '';
				token = '';
				picked = null;
				toast(t('settings.saved'));
			},
			false,
			() => {
				value = '';
			}
		);
	}
	const remove = () =>
		ask(async (p) => {
			info = await api.discordRemoveToken(p);
			token = '';
			toast(t('settings.saved'));
		}, true);
</script>

<Panel id="h-discord" title={t('discord.title')} icon={DiscordLogo} hue="sky" badge={info ? t(info.mode === 'off' ? (info.token_set || info.hub ? 'discord.mode.off' : 'discord.badgeNone') : info.connected ? 'discord.badgeOn' : info.idle ? 'discord.badgeIdle' : 'discord.badgeOff') : ''} badgeHue={info?.connected ? 'leaf' : 'dim'}>
	{#if info}
		{#if info.mode !== 'off'}
			{#if info.problem_code}
				<p class="err" role="alert">{t(`discord.problem.${info.problem_code}`)}</p>
			{:else if info.mode === 'shared'}
				<p role="status">{info.connected ? t('discord.shared.connected', { host }) : t(info.idle ? 'discord.shared.idle' : 'discord.shared.connecting')}</p>
			{:else}
				<p role="status">{info.connected ? t('discord.connected', { name: info.name }) : t('discord.connecting')}</p>
			{/if}
		{/if}
		{#if info.hub}
			<div class="seg" role="group" aria-label={t('discord.mode')}>
				{#each MODES as m (m)}
					<button type="button" class="btn sm" class:on={view === m} aria-pressed={view === m} onclick={() => ((picked = m), (error = ''))}>{t(`discord.mode.${m}`)}</button>
				{/each}
			</div>
		{/if}
		{#if view === 'off'}
			<p>{t('discord.mode.offLead')}</p>
			{#if info.mode !== 'off'}<div class="acts"><button type="button" class="btn danger" onclick={() => use('off')}>{t('discord.turnOff')}</button></div>{/if}
		{:else if view === 'shared'}
			<p>{t('discord.shared.lead', { host })}</p>
			<p class="note warn">{t('discord.shared.warn', { host })}</p>
			<div class="acts">
				{#if isGuildInvite(info.hub?.invite_url)}<a class="btn" href={info.hub?.invite_url} target="_blank" rel="noopener noreferrer">{t('discord.shared.join')}</a>{/if}
				{#if info.mode !== 'shared'}<button type="button" class="btn primary" onclick={() => use('shared')}>{t('discord.shared.use')}</button>{/if}
			</div>
		{:else}
			{#if !info.token_set}
				<p>{t('discord.off')}</p>
				<ol>
					<li>{t('discord.step1')} <a href="https://discord.com/developers/applications" target="_blank" rel="noopener noreferrer">{t('discord.portal')}</a></li>
					<li>{t('discord.step2')}</li>
					<li>{t('discord.step3')}</li>
					<li>{t('discord.step4')}</li>
				</ol>
			{:else if info.mode !== 'own'}
				<p>{t('discord.ownSaved')}</p>
				<div class="acts"><button type="button" class="btn primary" onclick={() => use('own')}>{t('discord.useOwn')}</button></div>
			{/if}
			{#if isInviteUrl(info.invite_url)}
				<a class="btn primary" href={info.invite_url} target="_blank" rel="noopener noreferrer">{t('discord.invite')}</a>
				<p class="hint">{t('discord.inviteHint')}</p>
			{/if}
			<form onsubmit={save} novalidate>
				<div class="field">
					<label for="dc-token">{t('discord.token')}</label>
					<input id="dc-token" class="input mono" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off" bind:value={token} aria-describedby={info.token_set ? 'dc-token-h' : undefined} />
					{#if info.token_set}<p class="hint" id="dc-token-h">{t('discord.tokenKeep')}</p>{/if}
				</div>
				{#if error}<p class="err" role="alert">{error}</p>{/if}
				<div class="acts">
					{#if info.token_set}<button type="button" class="btn danger" onclick={remove}>{t('discord.remove')}</button>{/if}
					<button class="btn primary">{t('discord.save')}</button>
				</div>
			</form>
		{/if}
		<AdminDiscordHub bind:info />
	{:else if error}
		<p class="err" role="alert">{error}</p>
	{/if}
</Panel>
<ProofAsk bind:this={proof} />

<style>
	.seg {
		margin: 12px 0;
	}
	ol {
		display: grid;
		gap: 6px;
		margin: 8px 0;
		padding-left: 20px;
		font-size: 14px;
	}
	form {
		display: grid;
		gap: 12px;
		margin-top: 8px;
		font-size: 14px;
	}
	.acts {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		justify-content: flex-end;
	}
</style>
