<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import AuthCard from '#lib/components/AuthCard.svelte';
	import GoogleLogin from '#lib/components/GoogleLogin.svelte';
	import NewAccountForm from '#lib/components/NewAccountForm.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { homePath } from '#lib/profile.ts';
	import { session } from '#lib/stores.svelte.ts';
	import type { Credentials, Health } from '#lib/types.ts';

	let health = $state<Health | null>(null);
	let googleActive = $state(false);
	onMount(async () => {
		health = await api.health().catch(() => null);
	});

	async function create(c: Credentials) {
		session.user = await api.register(c);
		session.status = 'authed';
		goto(homePath(session.user));
	}
</script>

<svelte:head><title>{t('auth.register.title')} · Colmena</title></svelte:head>

<AuthCard tab="register" title={t('auth.register.title')} lead={t(health?.email ? 'auth.register.lead' : health?.google ? 'auth.register.leadNoMail' : 'auth.register.leadPlain')}>
	<div hidden={googleActive}><NewAccountForm submitLabel={t('auth.register.title')} mail={!!health?.email} {create} /></div>
	{#if health?.google}<GoogleLogin signup {health} bind:active={googleActive} />{/if}
	{#snippet aside()}{t('auth.register.aside')}{/snippet}
</AuthCard>
