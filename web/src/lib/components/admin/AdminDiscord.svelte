<script lang="ts">
	import { onMount } from 'svelte';
	import DiscordLogo from 'phosphor-svelte/lib/DiscordLogo';
	import Panel from '#lib/components/Panel.svelte';
	import ProofAsk from '#lib/components/ProofAsk.svelte';
	import { api } from '#lib/api.ts';
	import { isInviteUrl, type DiscordSettings } from '#lib/discord.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';

	/** El bot de Discord de esta Colmena. El token se escribe y no vuelve. */
	let info = $state<DiscordSettings | null>(null);
	let token = $state('');
	let error = $state('');
	let proof = $state<ProofAsk>();

	async function load() {
		try {
			info = await api.discordSettings();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	onMount(load);
	// Mientras conecta se vuelve a preguntar, hasta que entra o dice por qué no.
	$effect(() => {
		if (!info?.token_set || info.connected || info.problem_code) return;
		const timer = setTimeout(load, 2000);
		return () => clearTimeout(timer);
	});

	function ask(run: Parameters<ProofAsk['ask']>[0]['run'], danger = false, cancel?: () => void) {
		proof?.ask({ title: t('discord.proofTitle'), lead: t('discord.proofLead'), danger, run, cancel });
	}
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

<Panel id="h-discord" title={t('discord.title')} icon={DiscordLogo} hue="sky" badge={info ? t(!info.token_set ? 'discord.badgeNone' : info.connected ? 'discord.badgeOn' : 'discord.badgeOff') : ''} badgeHue={info?.connected ? 'leaf' : 'dim'}>
	{#if info}
		{#if !info.token_set}
			<p>{t('discord.off')}</p>
			<ol>
				<li>{t('discord.step1')} <a href="https://discord.com/developers/applications" target="_blank" rel="noopener noreferrer">{t('discord.portal')}</a></li>
				<li>{t('discord.step2')}</li>
				<li>{t('discord.step3')}</li>
				<li>{t('discord.step4')}</li>
			</ol>
		{:else if info.problem_code}
			<p class="err" role="alert">{t(`discord.problem.${info.problem_code}`)}</p>
		{:else}
			<p role="status">{info.connected ? t('discord.connected', { name: info.name }) : t('discord.connecting')}</p>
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
	{:else if error}
		<p class="err" role="alert">{error}</p>
	{/if}
</Panel>
<ProofAsk bind:this={proof} />

<style>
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
