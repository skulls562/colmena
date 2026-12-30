<script lang="ts">
	// De quién es un servidor compartido, y la salida para quien ya no lo quiere ver.
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, refreshInstances, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';

	let { inst }: { inst: Instance } = $props();
	let sure = $state(false);

	async function leave() {
		try {
			await api.leaveShare(inst.id);
			await goto('/');
			await refreshInstances();
			toast(t('share.left', { name: inst.name }));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
</script>

{#if inst.shared_by}
	<p class="by muted">{t('share.by', { name: inst.shared_by })} <button type="button" class="btn sm ghost" onclick={() => (sure = true)}>{t('share.leave')}</button></p>
	<ConfirmDialog bind:open={sure} title={t('share.leaveTitle', { name: inst.name })} body={t('share.leaveBody', { name: inst.shared_by })} confirmLabel={t('share.leave')} onconfirm={leave} />
{/if}

<style>
	.by {
		font-size: 13px;
		margin-bottom: 10px;
	}
</style>
