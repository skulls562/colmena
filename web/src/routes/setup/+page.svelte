<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import AuthCard from '#lib/components/AuthCard.svelte';
	import GoogleLogin from '#lib/components/GoogleLogin.svelte';
	import NewAccountForm from '#lib/components/NewAccountForm.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { session } from '#lib/stores.svelte.ts';
	import type { Credentials, Health } from '#lib/types.ts';

	let health = $state<Health | null>(null);
	let googleActive = $state(false);
	onMount(async () => {
		health = await api.health().catch(() => null);
	});

	async function create(c: Credentials) {
		session.user = await api.setup(c);
		session.status = 'authed';
		goto('/');
	}
</script>

<svelte:head><title>{t('auth.setup.title')} · Colmena</title></svelte:head>

<AuthCard title={t('auth.setup.title')} lead={t('auth.setup.lead')}>
	<div hidden={googleActive}><NewAccountForm first submitLabel={t('auth.setup.create')} {create} /></div>
	{#if health?.google}<GoogleLogin signup {health} bind:active={googleActive} />{/if}
	{#snippet aside()}{t('auth.setup.aside')}{/snippet}
</AuthCard>
