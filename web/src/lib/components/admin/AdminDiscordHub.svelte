<script lang="ts">
	import ProofAsk from '#lib/components/ProofAsk.svelte';
	import { api } from '#lib/api.ts';
	import type { DiscordSettings } from '#lib/discord.ts';
	import { t } from '#lib/i18n/index.ts';
	import { toast } from '#lib/stores.svelte.ts';

	/** La central del bot compartido: quién la lleva, con su dirección y su clave pública. Nada de esto es secreto. */
	let { info = $bindable() }: { info: DiscordSettings } = $props();
	const custom = $derived(info.hub?.custom ? info.hub : null);
	let edits = $state<{ address: string; key: string; invite_url: string } | null>(null);
	const form = $derived(edits ?? { address: custom?.address ?? '', key: custom?.key ?? '', invite_url: custom?.invite_url ?? '' });
	const edit = (k: 'address' | 'key' | 'invite_url') => (e: Event & { currentTarget: HTMLInputElement }) => (edits = { ...form, [k]: e.currentTarget.value });
	let error = $state('');
	let proof = $state<ProofAsk>();

	function ask(run: Parameters<ProofAsk['ask']>[0]['run'], danger = false) {
		proof?.ask({ title: t('discord.hub.title'), lead: t('discord.hub.proofLead'), danger, run });
	}
	function save(e: Event) {
		e.preventDefault();
		error = '';
		const hub = { address: form.address.trim(), key: form.key.trim(), invite_url: form.invite_url.trim() };
		if (!hub.address || !hub.key) return void (error = t('discord.hub.empty'));
		ask(async (p) => {
			info = await api.discordSaveHub(hub, p);
			edits = null;
			toast(t('settings.saved'));
		});
	}
	const remove = () =>
		ask(async (p) => {
			info = await api.discordRemoveHub(p);
			edits = null;
			toast(t('settings.saved'));
		}, true);
</script>

<details>
	<summary>{t('discord.hub.title')}</summary>
	<p class="hint">{t('discord.hub.lead')}</p>
	<form onsubmit={save} novalidate>
		<div class="field">
			<label for="dh-address">{t('discord.hub.address')}</label>
			<input id="dh-address" class="input mono" autocomplete="off" spellcheck="false" autocapitalize="off" placeholder={t('discord.hub.addressLike')} value={form.address} oninput={edit('address')} />
		</div>
		<div class="field">
			<label for="dh-key">{t('discord.hub.key')}</label>
			<input id="dh-key" class="input mono" autocomplete="off" spellcheck="false" autocapitalize="off" aria-describedby="dh-key-h" value={form.key} oninput={edit('key')} />
			<p class="hint" id="dh-key-h">{t('discord.hub.keyHint')}</p>
		</div>
		<div class="field">
			<label for="dh-invite">{t('discord.hub.invite')}</label>
			<input id="dh-invite" class="input mono" autocomplete="off" spellcheck="false" autocapitalize="off" placeholder={t('discord.hub.inviteLike')} value={form.invite_url} oninput={edit('invite_url')} />
		</div>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		<div class="acts">
			{#if custom}<button type="button" class="btn danger" onclick={remove}>{t('discord.hub.remove')}</button>{/if}
			<button class="btn">{t('discord.hub.save')}</button>
		</div>
	</form>
</details>
<ProofAsk bind:this={proof} />

<style>
	details {
		margin-top: 12px;
	}
	summary {
		cursor: pointer;
		min-height: var(--ctl-h);
		display: flex;
		align-items: center;
		font-weight: 700;
		color: var(--accent-text);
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
