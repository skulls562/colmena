<script lang="ts">
	/** Lo que impide encender aquí un servidor sincronizado y lo que se puede hacer. Sin nada que decidir, no sale. */
	import { api } from '#lib/api.ts';
	import { formatDateTime, relativeTime } from '#lib/format.ts';
	import { t, tSavedError } from '#lib/i18n/index.ts';
	import { can, errorMessage, followSyncStart, refreshSyncs, syncs, toast } from '#lib/stores.svelte.ts';
	import { syncAsk, syncLine } from '#lib/sync.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';

	let { inst }: { inst: Instance } = $props();
	const s = $derived(syncs.map[inst.id]);
	const online = $derived(inst.state !== 'stopped' && inst.state !== 'crashed');
	const owns = $derived(can.owns(inst));
	const ask = $derived(owns ? syncAsk(s, online) : null);
	const device = $derived(s?.device ?? '');
	const shown = $derived(!!s && (s.where === 'elsewhere' || s.where === 'stale' || !!s.offline_since || !!s.problem || !!s.saving_copy));
	const drive = $derived(s?.problem?.code === 'cloud.drive_broken' || s?.problem?.code === 'cloud.no_drive');

	/** Lo que se está confirmando: si cambia mientras se lee, el diálogo no cambia debajo. */
	let asked = $state<'takeover' | 'offline'>('takeover');
	let open = $state(false);
	const body = $derived(
		asked === 'offline'
			? t('sync.offlineAsk')
			: `${s?.cloud_at ? t('sync.takeoverAt', { when: `${relativeTime(s.cloud_at)} (${formatDateTime(s.cloud_at)})` }) : t('sync.takeoverNone')} ${t('sync.takeoverBody', { device: device || t('sync.otherDevice') })}`
	);

	async function go() {
		try {
			await api.startSync(inst.id, asked);
			void followSyncStart(inst.id);
			await refreshSyncs();
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
</script>

{#if s && shown}
	{@const line = syncLine(s)}
	<section class="notice" class:bad={line.tone === 'bad'} role="status" aria-labelledby="h-sync-{inst.id}">
		<div>
			<h2 id="h-sync-{inst.id}">{t(line.key)}</h2>
			{#if s.where === 'elsewhere' || s.where === 'stale'}
				<p class="muted">
					{#if device}{t('sync.on', { device })}{/if}
					{t(s.where === 'stale' ? 'sync.staleBody' : 'sync.elsewhereBody')}
				</p>
			{:else if s.problem?.code === 'cloud.full'}
				<p class="muted">{t('sync.fullBody')}</p>
			{:else if s.offline_since}
				<p class="muted">{t('sync.offlineSince', { when: relativeTime(s.offline_since) })} {t('sync.offlineBody')}</p>
			{/if}
			{#if s.loose}<p class="muted">{t('sync.loose')}</p>{/if}
			{#if s.problem && s.problem.code !== 'cloud.full'}<p class="muted">{tSavedError({ error: s.problem.message, error_code: s.problem.code, error_params: s.problem.params })}</p>{/if}
		</div>
		<div class="acts">
			{#if drive && owns}<a class="btn" href="/cuenta?conectar=drive">{t('sync.reconnect')}</a>{/if}
			{#if ask}<button type="button" class="btn" onclick={() => ((asked = ask), (open = true))}>{t(ask === 'takeover' ? 'sync.takeover' : 'sync.offline')}</button>{/if}
		</div>
	</section>
{/if}
<ConfirmDialog bind:open title={t(asked === 'takeover' ? 'sync.takeoverTitle' : 'sync.offlineTitle')} {body} confirmLabel={t(asked === 'takeover' ? 'sync.takeover' : 'sync.offline')} onconfirm={go} />

<style>
	.notice {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px 16px;
		flex-wrap: wrap;
		padding: 14px 16px;
		margin-bottom: 14px;
		border: 1px solid var(--rule);
		border-left: 3px solid var(--accent);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.notice.bad {
		border-left-color: var(--bad);
	}
	.notice > div:first-child {
		flex: 1 1 280px;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.notice p {
		font-size: 13px;
		margin-top: 2px;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
</style>
