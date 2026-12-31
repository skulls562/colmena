<script lang="ts">
	import { onMount } from 'svelte';
	import Cloud from 'phosphor-svelte/lib/Cloud';
	import Panel from '#lib/components/Panel.svelte';
	import ProofAsk from '#lib/components/ProofAsk.svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import { CLOUD_NAMES, type CloudApp, type CloudProvider } from '#lib/types.ts';

	const PROVIDERS = ['dropbox', 'onedrive'] as const;
	let apps = $state<Partial<Record<CloudProvider, CloudApp>>>({});
	let typed = $state<Record<CloudProvider, string>>({ dropbox: '', onedrive: '' });
	let errors = $state<Record<CloudProvider, string>>({ dropbox: '', onedrive: '' });
	let proof = $state<ProofAsk>();

	function show(provider: CloudProvider, next: CloudApp) {
		apps[provider] = next;
		typed[provider] = next.source === 'custom' ? next.client_id : '';
	}
	onMount(() => {
		for (const p of PROVIDERS)
			api.getCloudApp(p).then((a) => show(p, a), (e) => (errors[p] = errorMessage(e)));
	});

	function change(provider: CloudProvider, run: (p: Parameters<typeof api.deleteCloudApp>[1]) => Promise<CloudApp>, danger = false) {
		proof?.ask({
			title: t('cloud.admin.proofTitle'),
			lead: t('cloud.admin.proofLead'),
			danger,
			run: async (p) => {
				show(provider, await run(p));
				toast(t('settings.saved'));
			}
		});
	}
	function save(e: Event, provider: CloudProvider) {
		e.preventDefault();
		errors[provider] = '';
		const id = typed[provider].trim();
		if (!id) return void (errors[provider] = t('auth.fill'));
		change(provider, (p) => api.putCloudApp(provider, id, p));
	}
</script>

{#each PROVIDERS as provider (provider)}
	{@const app = apps[provider]}
	{@const name = CLOUD_NAMES[provider]}
	<Panel id="h-ac-{provider}" title={name} icon={Cloud} hue="sky" badge={app ? t(app.source === 'builtin' ? 'hive.builtin' : app.source === 'custom' ? 'hive.custom' : 'hive.unconfigured') : ''} badgeHue={app?.source === 'none' ? 'dim' : 'leaf'}>
		{#if app}<p>{t(`cloud.admin.${app.source}`, { provider: name })}</p>{/if}
		<details>
			<summary>{t('cloud.admin.own')}</summary>
			<p class="hint">{t(`cloud.admin.lead.${provider}`)}</p>
			<form onsubmit={(e) => save(e, provider)} novalidate>
				<div class="field">
					<label for="ac-{provider}">{t(`cloud.admin.id.${provider}`)}</label>
					<input id="ac-{provider}" class="input mono" autocomplete="off" spellcheck="false" bind:value={typed[provider]} />
				</div>
				<div class="acts">
					{#if app?.source === 'custom'}<button type="button" class="btn danger" onclick={() => change(provider, (p) => api.deleteCloudApp(provider, p), true)}>{t('cloud.admin.remove')}</button>{/if}
					<button class="btn primary">{t('cloud.admin.save')}</button>
				</div>
			</form>
		</details>
		{#if errors[provider]}<p class="err" role="alert">{errors[provider]}</p>{/if}
	</Panel>
{/each}
<ProofAsk bind:this={proof} />

<style>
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
