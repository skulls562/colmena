<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import ProofAsk from '#lib/components/ProofAsk.svelte';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { GoogleSettings } from '#lib/types.ts';

	let info = $state<GoogleSettings | null>(null);
	let clientId = $state('');
	let secret = $state('');
	let error = $state('');
	let proof = $state<ProofAsk>();

	const state_ = $derived(info?.source === 'custom' && !info.secret_set ? 'broken' : (info?.source ?? 'none'));

	function show(next: GoogleSettings) {
		info = next;
		clientId = next.source === 'custom' ? next.client_id : '';
		secret = '';
	}
	onMount(async () => {
		try {
			show(await api.getGoogleSettings());
		} catch (e) {
			error = errorMessage(e);
		}
	});

	function save(e: Event) {
		e.preventDefault();
		error = '';
		const body = { client_id: clientId.trim(), client_secret: secret.trim() };
		if (!body.client_id || !body.client_secret) return void (error = t('auth.fill'));
		proof?.ask({
			title: t('google.admin.proofTitle'),
			lead: t('google.admin.proofLead'),
			run: async (p) => {
				show(await api.putGoogleSettings(body, p));
				toast(t('google.admin.saved'));
			}
		});
	}
	function remove() {
		proof?.ask({
			title: t('google.admin.proofTitle'),
			lead: t('google.admin.proofLead'),
			danger: true,
			run: async (p) => {
				show(await api.deleteGoogleSettings(p));
				toast(t('settings.saved'));
			}
		});
	}
</script>

<details>
	<summary>{t('google.admin.title')}</summary>
	<form onsubmit={save} novalidate>
		<p class="muted">{t('google.admin.lead')}</p>
		{#if info}<p>{t(`google.admin.${state_}`)}</p>{/if}
		<div class="field">
			<label for="ag-id">{t('google.admin.id')}</label>
			<input id="ag-id" class="input mono" autocomplete="off" spellcheck="false" bind:value={clientId} />
		</div>
		<div class="field">
			<label for="ag-secret">{t('google.admin.secret')}</label>
			<input id="ag-secret" class="input mono" type="password" autocomplete="off" bind:value={secret} />
		</div>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		<div class="acts">
			{#if info?.source === 'custom'}<button type="button" class="btn danger" onclick={remove}>{t('google.admin.remove')}</button>{/if}
			<button class="btn primary">{t('google.admin.save')}</button>
		</div>
	</form>
</details>
<ProofAsk bind:this={proof} />

<style>
	details {
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		padding: 12px 18px;
		margin: 0 0 16px;
		max-width: 520px;
	}
	summary {
		cursor: pointer;
		min-height: 32px;
		font-weight: 500;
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
