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
	import type { Credentials } from '#lib/types.ts';

	let google = $state(false);
	let googleActive = $state(false);
	onMount(async () => {
		google = !!(await api.health().catch(() => null))?.google;
	});

	async function create(c: Credentials) {
		session.user = await api.register(c);
		session.status = 'authed';
		goto(homePath(session.user));
	}
</script>

<svelte:head><title>{t('auth.register.title')} · Colmena</title></svelte:head>

<AuthCard title={t('auth.register.title')} lead={t('auth.register.lead')}>
	<div hidden={googleActive}><NewAccountForm submitLabel={t('auth.register.title')} {create} /></div>
	{#if google}<GoogleLogin signup bind:active={googleActive} />{/if}
	<a class="btn ghost" href="/login">{t('auth.register.back')}</a>
	{#snippet aside()}{t('auth.register.aside')}{/snippet}
</AuthCard>
