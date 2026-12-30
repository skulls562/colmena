<script lang="ts">
	/** «Tus servidores en la nube»: los que se sincronizan desde cualquiera de los equipos de esta cuenta. */
	import { onMount } from 'svelte';
	import DesktopTower from 'phosphor-svelte/lib/DesktopTower';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { formatBytes, relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, refreshInstances, refreshSyncs, toast } from '#lib/stores.svelte.ts';
	import { canDrop, noCloudYet } from '#lib/sync.ts';
	import type { CloudServer, SyncDevice } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import Panel from './Panel.svelte';

	let list = $state<CloudServer[] | null>(null);
	let device = $state<SyncDevice | null>(null);
	let error = $state('');
	let noCloud = $state(false);
	let deviceError = $state('');
	let busy = $state('');
	let dropping = $state<CloudServer | null>(null);
	let dropOpen = $state(false);

	async function load() {
		error = '';
		noCloud = false;
		try {
			list = await api.listCloudServers();
		} catch (e) {
			if (noCloudYet(e)) noCloud = true;
			else error = errorMessage(e);
		}
	}
	onMount(() => {
		load();
		api.syncDevice().then((d) => (device = d), (e) => (deviceError = errorMessage(e)));
	});

	async function use(s: CloudServer) {
		if (busy) return;
		busy = s.server;
		try {
			const out = await api.useCloudServer(s.server);
			toast(t('sync.useStarted'));
			await Promise.all([refreshInstances(), refreshSyncs()]);
			await goto(`/i/${out.instance}`);
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = '';
		}
	}
	async function drop() {
		if (!dropping) return;
		try {
			await api.deleteCloudServer(dropping.server);
			toast(t('sync.dropped'));
			await load();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	async function saveDevice(e: Event) {
		e.preventDefault();
		if (!device) return;
		deviceError = '';
		try {
			device = await api.saveSyncDevice({ name: device.name.trim(), limit_kb: Number(device.limit_kb) || 0 });
			toast(t('sync.deviceSaved'));
		} catch (err) {
			deviceError = errorMessage(err);
		}
	}
</script>

<Panel id="h-sync" title={t('sync.mine')} lead={t('sync.mineLead')} icon={DesktopTower} hue="orchid" badge={t('sync.beta')} badgeHue="orchid" wide>
	{#if error}
		<p class="err" role="alert">{error}</p>
		<div class="acts"><button type="button" class="btn" onclick={load}>{t('common.retry')}</button></div>
	{:else if !list && !noCloud}
		<div class="skeleton" style="height:80px" aria-busy="true"></div>
	{:else if list && !list.length}
		<p>{t('sync.mineNone')}</p>
	{:else if list}
		<ul class="list">
			{#each list as s (s.server)}
				<li>
					<div>
						<strong>{s.name || s.server}</strong>
						<div class="muted sub">{t(`sync.where.${s.where}`, { device: s.device || t('sync.otherDevice') })}{#if s.saved_at}&nbsp;· {t('sync.savedAt', { when: relativeTime(s.saved_at) })}{/if} {formatBytes(s.size)}</div>
					</div>
					<div class="acts">
						{#if s.instance}<a class="btn sm" href="/i/{s.instance}">{t('sync.open')}</a>
						{:else}<button type="button" class="btn sm primary" disabled={!!busy} onclick={() => use(s)}>{t('sync.use')}</button>{/if}
						{#if canDrop(s)}<button type="button" class="btn sm ghost" onclick={() => ((dropping = s), (dropOpen = true))}>{t('sync.drop')}</button>{/if}
					</div>
				</li>
			{/each}
		</ul>
	{/if}
	{#if device}
		<form class="device" onsubmit={saveDevice} novalidate aria-label={t('sync.device')}>
			<div class="field">
				<label for="sy-name">{t('sync.device')}: {t('sync.deviceName').toLowerCase()}</label>
				<input id="sy-name" class="input" maxlength="60" autocomplete="off" bind:value={device.name} />
			</div>
			<div class="field">
				<label for="sy-limit">{t('sync.deviceLimit')}</label>
				<input id="sy-limit" class="input mono" type="number" min="0" step="1" aria-describedby="sy-limit-h" bind:value={device.limit_kb} />
				<span class="hint" id="sy-limit-h">{t('sync.deviceLimitHelp')}</span>
			</div>
			<button class="btn">{t('common.save')}</button>
		</form>
	{/if}
	{#if deviceError}<p class="err" role="alert">{deviceError}</p>{/if}
</Panel>
<ConfirmDialog bind:open={dropOpen} title={t('sync.dropTitle')} body={t('sync.dropBody')} confirmLabel={t('sync.drop')} onconfirm={drop} />

<style>
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 8px;
	}
	.list li {
		display: flex;
		flex-wrap: wrap;
		gap: 8px 16px;
		align-items: center;
		justify-content: space-between;
		border-top: 1px solid var(--rule);
		padding-top: 8px;
	}
	.list li > div:first-child {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.sub {
		font-size: 13px;
	}
	.device {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: 12px 16px;
		border-top: 1px solid var(--rule);
		padding-top: 12px;
	}
	.device .field {
		flex: 1 1 200px;
		max-width: 320px;
	}
	.device .btn {
		align-self: center;
	}
</style>
