<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import Bell from 'phosphor-svelte/lib/Bell';
	import BellRinging from 'phosphor-svelte/lib/BellRinging';
	import Broadcast from 'phosphor-svelte/lib/Broadcast';
	import Plugs from 'phosphor-svelte/lib/Plugs';
	import ShieldCheck from 'phosphor-svelte/lib/ShieldCheck';
	import UserCircle from 'phosphor-svelte/lib/UserCircle';
	import About from '#lib/components/About.svelte';
	import Avatar from '#lib/components/Avatar.svelte';
	import DiscordCard from '#lib/components/DiscordCard.svelte';
	import CloudCard from '#lib/components/CloudCard.svelte';
	import FriendsCard from '#lib/components/FriendsCard.svelte';
	import GoogleCard from '#lib/components/GoogleCard.svelte';
	import Panel from '#lib/components/Panel.svelte';
	import PasswordCard from '#lib/components/PasswordCard.svelte';
	import ProfileCard from '#lib/components/ProfileCard.svelte';
	import PushSettings from '#lib/components/PushSettings.svelte';
	import Rail from '#lib/components/Rail.svelte';
	import TotpCard from '#lib/components/TotpCard.svelte';
	import Webhooks from '#lib/components/Webhooks.svelte';
	import { api } from '#lib/api.ts';
	import { formatDateTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { ROLE_KEY } from '#lib/perms.ts';
	import { shownName } from '#lib/profile.ts';
	import { loans, session } from '#lib/stores.svelte.ts';
	import type { Health } from '#lib/types.ts';
	import { tabFromUrl, type AccountTab } from '#lib/visibility.ts';

	const user = $derived(session.user);
	// Su rol exige los dos pasos y no los tiene: el servidor solo le deja arreglar su cuenta.
	const pending = $derived(!!user?.totp.required && !user.totp.enabled);
	let tab = $state<AccountTab>(tabFromUrl(page.url) ?? (session.user?.totp.required && !session.user.totp.enabled ? 'seguridad' : 'perfil'));
	// Las vueltas de Google limpian la dirección: sin nada que pedir, se queda donde estaba.
	$effect(() => {
		const wanted = tabFromUrl(page.url);
		if (wanted) tab = wanted;
	});

	let health = $state<Health | null>(null);
	onMount(async () => {
		health = await api.health().catch(() => null);
	});

	const items = $derived([
		{ key: 'perfil', label: t('hive.profile'), hue: 'honey', icon: UserCircle },
		{ key: 'seguridad', label: t('hive.security'), hue: 'leaf', icon: ShieldCheck },
		{ key: 'conexiones', label: t('hive.connections'), hue: 'sky', icon: Plugs },
		{ key: 'avisos', label: t('hive.notices'), hue: 'orchid', icon: Bell }
	] as const);
	const go = (key: AccountTab) => {
		tab = key;
		goto(`${page.url.pathname}?seccion=${key}`, { replace: true, reset: false });
	};
</script>

<svelte:head><title>{t('acct.title')} · Colmena</title></svelte:head>

<div class="page account">
	{#if user}
		<header class="hive-head">
			<span class="face"><Avatar at={user.profile?.avatar} size={56} /></span>
			<div class="id">
				<h1>{t('acct.title')}</h1>
				<p><strong>{shownName(user)}</strong>{#if shownName(user) !== user.username}&nbsp;· <span class="mono">{user.username}</span>{/if}&nbsp;· {t('acct.since', { date: formatDateTime(user.created_at) })}</p>
			</div>
			<div class="acts">
				<span class="comb-badge" data-hue={user.role === 'owner' ? 'honey' : 'sky'}>{t(ROLE_KEY[user.role])}</span>
				<span class="comb-badge" data-hue={user.totp.enabled ? 'leaf' : pending ? 'clay' : 'dim'}>{t(user.totp.enabled ? 'hive.2faOn' : 'hive.2faOff')}</span>
			</div>
		</header>

		{#if pending}
			<p class="note bad lock" role="alert"><strong>{t('acct.requiredTitle')}</strong> {t('acct.requiredBody')}</p>
		{/if}

		<div class="split">
			<Rail {items} value={tab} label={t('hive.sections')} prefix="acct" onchange={go} />
			<div>
				<!-- Todas se montan y solo se ve una: un código a medio escribir no se pierde al mirar otra. -->
				<div id="acct-panel-perfil" role="tabpanel" aria-labelledby="acct-perfil" hidden={tab !== 'perfil'}>
					<ProfileCard />
				</div>
				<div id="acct-panel-seguridad" role="tabpanel" aria-labelledby="acct-seguridad" hidden={tab !== 'seguridad'} class="panels">
					<PasswordCard mail={!!health?.email} />
					<TotpCard />
				</div>
				<div id="acct-panel-conexiones" role="tabpanel" aria-labelledby="acct-conexiones" hidden={tab !== 'conexiones'} class="panels">
					<GoogleCard />
					{#if !pending}<DiscordCard />{/if}
					{#if pending}
						<p class="note">{t('cloud.needFactor')}</p>
					{:else}
						<CloudCard />
						{#if loans.on}<FriendsCard />{/if}
					{/if}
				</div>
				<div id="acct-panel-avisos" role="tabpanel" aria-labelledby="acct-avisos" hidden={tab !== 'avisos'} class="panels">
					<Panel id="h-push" title={t('push.title')} icon={BellRinging} hue="orchid">
						<PushSettings userId={user.id} />
					</Panel>
					<Panel id="avisos" title={t('admin.webhooks')} icon={Broadcast} hue="sky">
						{#if pending}<p class="note">{t('cloud.needFactor')}</p>{:else}<Webhooks />{/if}
					</Panel>
				</div>
			</div>
		</div>
	{/if}

	<!-- Sin menú lateral (menos de 900 px), lo de su pie está aquí. -->
	<div class="about"><About /></div>
</div>

<style>
	.account {
		max-width: 1100px;
	}
	.face {
		display: grid;
		place-items: center;
		width: 56px;
		height: 62px;
		clip-path: var(--hex);
		background: var(--accent-fill);
		color: var(--on-accent);
	}
	.face :global(img) {
		width: 56px;
		height: 62px;
		object-fit: cover;
	}
	.id {
		flex: 1 1 200px;
		min-width: 0;
	}
	.id p {
		margin-top: 2px;
		font-size: 14px;
		color: var(--muted);
		overflow-wrap: anywhere;
	}
	.lock {
		margin-bottom: 16px;
	}
	.panels[hidden] {
		display: none;
	}
	.about {
		margin-top: 16px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.about > :global(section) {
		border-bottom: 0;
	}
	@media (min-width: 900px) {
		.about {
			display: none;
		}
	}
</style>
