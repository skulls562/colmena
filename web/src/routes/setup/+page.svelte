<script lang="ts">
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import AuthCard from '#lib/components/AuthCard.svelte';
	import NewAccountForm from '#lib/components/NewAccountForm.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { session } from '#lib/stores.svelte.ts';
	import type { Credentials } from '#lib/types.ts';

	async function create(c: Credentials) {
		session.user = await api.setup(c);
		session.status = 'authed';
		goto('/');
	}
</script>

<svelte:head><title>{t('auth.setup.title')} · Colmena</title></svelte:head>

<AuthCard title={t('auth.setup.title')} lead={t('auth.setup.lead')}>
	<NewAccountForm submitLabel={t('auth.setup.create')} {create} />
	{#snippet aside()}{t('auth.setup.aside')}{/snippet}
</AuthCard>
