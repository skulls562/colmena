<script lang="ts">
	// Las copias de todos los servidores. Al abrir uno se monta la misma vista de su pestaña Copias, con todas sus acciones.
	import BackupsTab from '#lib/components/BackupsTab.svelte';
	import SectionPage from '#lib/components/SectionPage.svelte';
	import SyncLine from '#lib/components/SyncLine.svelte';
	import SyncServers from '#lib/components/SyncServers.svelte';
	import WorldThumb from '#lib/components/WorldThumb.svelte';
	import { api } from '#lib/api.ts';
	import { sortBackups, totalSize } from '#lib/backups.ts';
	import { sortInstances } from '#lib/filters.ts';
	import { formatBytes, relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { serversFor } from '#lib/sections.ts';
	import { errorMessage, instances } from '#lib/stores.svelte.ts';
	import { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { CloudStatus } from '#lib/types.ts';

	const list = $derived(sortInstances(serversFor(instances.list, 'backups')));
	const ids = $derived(list.map((i) => i.id).sort().join());

	let open = $state('');
	let watcher = $state<TaskWatcher | null>(null);
	$effect(() => {
		if (!open) return;
		const w = new TaskWatcher(open);
		watcher = w;
		return () => {
			w.destroy();
			watcher = null;
		};
	});

	// Resumen de cada servidor; se vuelve a pedir al cerrar el que estaba abierto, que pudo cambiar.
	let sums = $state<Record<string, string>>({});
	async function summary(id: string) {
		try {
			const rows = sortBackups(await api.listBackups(id));
			const last = rows[0];
			sums[id] = last ? `${t('sec.backups.count', { n: rows.length })} · ${relativeTime(last.created_at)} · ${formatBytes(totalSize(rows))}` : t('backups.emptyTitle');
		} catch (e) {
			sums[id] = errorMessage(e);
		}
	}
	$effect(() => {
		if (open) return;
		for (const id of ids.split(',').filter(Boolean)) void summary(id);
	});

	let cloud = $state<CloudStatus | null>(null);
	$effect(() => {
		api.cloudStatus().then((c) => (cloud = c), () => {});
	});
</script>

<SectionPage title={t('tab.backups')} lead={t('sec.backups.lead')} icon="cofre" count={list.length} empty={t('sec.backups.empty')}>
	{#if cloud}
		<p class="note cloud">
			<span>{t(cloud.drive === 'ok' ? 'sec.backups.cloudOn' : cloud.drive === 'broken' ? 'sec.backups.cloudBroken' : 'sec.backups.cloudOff')}</span>
			<a class="btn sm" href="/cuenta?conectar=drive">{t('sec.backups.cloudGo')}</a>
		</p>
	{/if}
	<ul>
		{#each list as i (i.id)}
			<li>
				<button type="button" class="head" aria-expanded={open === i.id} onclick={() => (open = open === i.id ? '' : i.id)}>
					<WorldThumb instance={i} />
					<span class="txt">
						<strong>{i.name}</strong>
						<span class="muted">{sums[i.id] ?? t('common.loading')}</span>
						<SyncLine id={i.id} />
					</span>
					<span class="go">{t(open === i.id ? 'common.close' : 'sec.backups.open')}</span>
				</button>
				{#if open === i.id}
					<div class="body"><BackupsTab instance={i} {watcher} titled={false} /></div>
				{/if}
			</li>
		{/each}
	</ul>
	<SyncServers />
</SectionPage>

<style>
	ul {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 10px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		border: 2px solid var(--edge);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 12px;
		width: 100%;
		padding: 10px 12px;
		border: 0;
		background: transparent;
		color: var(--text);
		font: inherit;
		text-align: left;
		cursor: pointer;
	}
	.txt {
		display: grid;
		justify-items: start;
		flex: 1 1 160px;
		min-width: 0;
		overflow-wrap: anywhere;
		font-size: 14px;
	}
	.txt strong {
		font-size: 16px;
	}
	.go {
		font-family: var(--display);
		font-size: 20px;
		color: var(--accent-text);
	}
	.body {
		padding: 12px;
		border-top: 2px solid var(--rule);
	}
	.cloud {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 8px 12px;
		margin: 0;
	}
</style>
