<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import ClockCounterClockwise from 'phosphor-svelte/lib/ClockCounterClockwise';
	import Folder from 'phosphor-svelte/lib/Folder';
	import Package from 'phosphor-svelte/lib/Package';
	import Plugs from 'phosphor-svelte/lib/Plugs';
	import ShieldCheck from 'phosphor-svelte/lib/ShieldCheck';
	import SlidersHorizontal from 'phosphor-svelte/lib/SlidersHorizontal';
	import Users from 'phosphor-svelte/lib/Users';
	import AdminDiscord from '#lib/components/admin/AdminDiscord.svelte';
	import AdminContent from '#lib/components/admin/AdminContent.svelte';
	import AdminTextures from '#lib/components/admin/AdminTextures.svelte';
	import AdminCloudApps from '#lib/components/admin/AdminCloudApps.svelte';
	import AdminGoogle from '#lib/components/admin/AdminGoogle.svelte';
	import AdminLoans from '#lib/components/admin/AdminLoans.svelte';
	import AdminHeads from '#lib/components/admin/AdminHeads.svelte';
	import AdminSMTP from '#lib/components/admin/AdminSMTP.svelte';
	import AdminFolders from '#lib/components/admin/AdminFolders.svelte';
	import AdminAudit from '#lib/components/admin/AdminAudit.svelte';
	import AdminSecurity from '#lib/components/admin/AdminSecurity.svelte';
	import AdminUpdates from '#lib/components/admin/AdminUpdates.svelte';
	import AdminUsers from '#lib/components/admin/AdminUsers.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import Rail from '#lib/components/Rail.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { can } from '#lib/stores.svelte.ts';
	import type { Updates } from '#lib/types.ts';

	const KEYS = ['usuarios', 'auditoria', 'seguridad', 'conexiones', 'contenido', 'carpetas'] as const;
	type Key = (typeof KEYS)[number];
	const section = $derived<Key>(KEYS.find((k) => k === page.url.searchParams.get('seccion')) ?? 'usuarios');
	const items = $derived([
		{ key: 'usuarios', label: t('admin.users'), hue: 'honey', icon: Users },
		{ key: 'auditoria', label: t('admin.audit'), hue: 'wax', icon: ClockCounterClockwise },
		{ key: 'seguridad', label: t('admin.security'), hue: 'leaf', icon: ShieldCheck },
		{ key: 'conexiones', label: t('admin.connections'), hue: 'sky', icon: Plugs },
		{ key: 'contenido', label: t('admin.content'), hue: 'orchid', icon: Package },
		{ key: 'carpetas', label: t('admin.folders'), hue: 'pollen', icon: Folder }
	] as const);

	let updates = $state<Updates | null>(null);

	const go = (k: Key) => goto(`${page.url.pathname}?seccion=${k}`, { replace: true, reset: false });
</script>

<svelte:head><title>{t('admin.title')} · Colmena</title></svelte:head>

<div class="page">
	{#if !can.machine}
		<EmptyState title={t('admin.onlyTitle')} body={t('admin.onlyBody')}><a class="btn" href="/">{t('nav.library')}</a></EmptyState>
	{:else}
		<header class="hive-head">
			<span class="hex big" aria-hidden="true"><SlidersHorizontal size={28} weight="duotone" /></span>
			<div class="id">
				<h1>{t('admin.title')}</h1>
				<p class="muted">{t('hive.adminLead')}</p>
			</div>
		</header>
		<AdminUpdates bind:info={updates} />
		<div class="split">
			<Rail {items} value={section} label={t('admin.sections')} prefix="adm" onchange={go} />
			<div id="adm-panel-{section}" role="tabpanel" aria-labelledby="adm-{section}" class="body">
				{#if section === 'usuarios'}<AdminUsers />
				{:else if section === 'auditoria'}<AdminAudit />
				{:else if section === 'contenido'}
					<div class="panels">
						<div class="comb-panel wide" data-hue="orchid"><AdminContent /></div>
						<div class="comb-panel wide textures" data-hue="wax"><AdminTextures /></div>
					</div>
				{:else if section === 'carpetas'}<div class="comb-panel" data-hue="pollen"><AdminFolders /></div>
				{:else if section === 'conexiones'}<div class="panels"><AdminGoogle /><AdminCloudApps /><AdminSMTP /><AdminDiscord /><AdminHeads /><AdminLoans /></div>
				{:else}<div class="panels"><AdminSecurity /><AdminUpdates settings bind:info={updates} /></div>{/if}
			</div>
		</div>
	{/if}
</div>

<style>
	.big {
		width: 56px;
		height: 62px;
	}
	.id {
		flex: 1 1 200px;
		min-width: 0;
	}
	.body {
		min-width: 0;
	}
	/* Dentro de su panel, las texturas no repiten la línea ni el hueco de arriba. */
	.textures :global(section) {
		margin: 0;
		padding: 0;
		border: 0;
	}
</style>
