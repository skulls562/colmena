<script lang="ts">
	import Scene from '#lib/components/Scene.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import AdminContent from '#lib/components/admin/AdminContent.svelte';
	import AdminTextures from '#lib/components/admin/AdminTextures.svelte';
	import AdminCloud from '#lib/components/admin/AdminCloud.svelte';
	import AdminGoogle from '#lib/components/admin/AdminGoogle.svelte';
	import AdminFolders from '#lib/components/admin/AdminFolders.svelte';
	import AdminAudit from '#lib/components/admin/AdminAudit.svelte';
	import AdminSecurity from '#lib/components/admin/AdminSecurity.svelte';
	import AdminUpdates from '#lib/components/admin/AdminUpdates.svelte';
	import AdminInvites from '#lib/components/admin/AdminInvites.svelte';
	import AdminUsers from '#lib/components/admin/AdminUsers.svelte';
	import AdminWebhooks from '#lib/components/admin/AdminWebhooks.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { can } from '#lib/stores.svelte.ts';
	import type { Updates } from '#lib/types.ts';

	const SECTIONS = [
		{ key: 'usuarios', label: 'admin.users' },
		{ key: 'auditoria', label: 'admin.audit' },
		{ key: 'avisos', label: 'admin.webhooks' },
		{ key: 'seguridad', label: 'admin.security' },
		{ key: 'contenido', label: 'admin.content' },
		{ key: 'carpetas', label: 'admin.folders' },
		{ key: 'nube', label: 'admin.cloud' }
	] as const satisfies readonly { key: string; label: MessageKey }[];
	type Key = (typeof SECTIONS)[number]['key'];
	const section = $derived<Key>((SECTIONS.find((s) => s.key === page.url.searchParams.get('seccion'))?.key ?? 'usuarios') as Key);

	let updates = $state<Updates | null>(null);

	function go(k: Key) {
		goto(`${page.url.pathname}?seccion=${k}`, { replace: true, reset: false });
	}
	function key(e: KeyboardEvent, i: number) {
		let n = i;
		if (e.key === 'ArrowRight') n = (i + 1) % SECTIONS.length;
		else if (e.key === 'ArrowLeft') n = (i - 1 + SECTIONS.length) % SECTIONS.length;
		else if (e.key === 'Home') n = 0;
		else if (e.key === 'End') n = SECTIONS.length - 1;
		else return;
		e.preventDefault();
		go(SECTIONS[n].key);
		queueMicrotask(() => document.getElementById(`adm-${SECTIONS[n].key}`)?.focus());
	}
</script>

<svelte:head><title>{t('admin.title')} · Colmena</title></svelte:head>

{#if can.admin}
	<header class="banner">
		<Scene seed="claro" header />
		<h1>{t('admin.title')}</h1>
	</header>
{/if}

<div class="page">
	{#if !can.admin}
		<EmptyState title={t('admin.onlyTitle')} body={t('admin.onlyBody')}><a class="btn" href="/">{t('nav.library')}</a></EmptyState>
	{:else}
		<AdminUpdates bind:info={updates} />
		<div class="tabs" role="tablist" aria-label={t('admin.sections')}>
			{#each SECTIONS as s, i (s.key)}
				<button id="adm-{s.key}" role="tab" class="tab" aria-selected={section === s.key} aria-controls="adm-panel" tabindex={section === s.key ? 0 : -1} onclick={() => go(s.key)} onkeydown={(e) => key(e, i)}>{t(s.label)}</button>
			{/each}
		</div>
		<div id="adm-panel" role="tabpanel" aria-labelledby="adm-{section}">
			{#if section === 'usuarios'}<AdminUsers /><AdminInvites />
			{:else if section === 'auditoria'}<AdminAudit />
			{:else if section === 'avisos'}<AdminWebhooks />
			{:else if section === 'contenido'}<AdminContent /><AdminTextures />
			{:else if section === 'carpetas'}<AdminFolders />
			{:else if section === 'nube'}<AdminCloud />
			{:else}<AdminUpdates settings bind:info={updates} /><AdminSecurity /><AdminGoogle />{/if}
		</div>
	{/if}
</div>
