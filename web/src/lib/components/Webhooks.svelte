<script lang="ts">
	import { api } from '#lib/api.ts';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import EmptyState from './EmptyState.svelte';
	import FormDialog from './FormDialog.svelte';
	import { formatDateTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Webhook } from '#lib/types.ts';

	let list = $state<Webhook[] | null>(null);
	let error = $state<string | null>(null);
	let create = $state(false);
	let delFor = $state<Webhook | null>(null);
	let delOpen = $state(false);

	async function load() {
		error = null;
		try {
			list = await api.listWebhooks();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		load();
	});
</script>

<div class="head">
	<p class="muted lead">{t('admin.hooksLead')}</p>
	{#if list?.length}<button class="btn primary" onclick={() => (create = true)}>{t('admin.newHook')}</button>{/if}
</div>

{#if error}
	<EmptyState tone="error" title={t('admin.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !list}
	<div class="skeleton" style="height:140px" aria-busy="true"></div>
{:else if !list.length}
	<EmptyState title={t('admin.hooksEmpty')} body={t('admin.hooksEmptyBody')}><button class="btn primary" onclick={() => (create = true)}>{t('admin.newHook')}</button></EmptyState>
{:else}
	<div class="card scroll">
		<table class="tbl">
			<caption class="sr-only">{t('admin.webhooks')}</caption>
			<thead><tr><th>{t('admin.hookName')}</th><th>{t('admin.hookHost')}</th><th class="since">{t('admin.created')}</th><th><span class="sr-only">{t('files.actions')}</span></th></tr></thead>
			<tbody>
				{#each list as w (w.id)}
					<tr>
						<td>{w.name}{#if w.allow_private}<span class="muted">&nbsp;·&nbsp;{t('admin.hookPrivate')}</span>{/if}</td>
						<td class="mono muted">{w.host}</td>
						<td class="since muted">{formatDateTime(w.created_at)}</td>
						<td class="r"><button class="btn sm danger" onclick={() => ((delFor = w), (delOpen = true))}>{t('admin.delete')}</button></td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	<p class="hint note-s">{t('admin.hookOnce')}</p>
{/if}

<FormDialog
	bind:open={create}
	title={t('admin.newHook')}
	lead={t('admin.hookFormLead')}
	fields={[
		{ key: 'name', label: t('admin.hookName'), placeholder: 'Discord del servidor' },
		{ key: 'url', label: t('admin.hookUrl'), mono: true, placeholder: 'https://', inputmode: 'url', hint: t('admin.hookUrlHelp') },
		...(can.machine ? [{ key: 'allow_private', label: t('admin.hookAllowPrivate'), type: 'checkbox' as const, value: false, hint: t('admin.hookAllowPrivateHelp') }] : [])
	]}
	submitLabel={t('admin.createHook')}
	validate={(v) => {
		const e: Record<string, string> = {};
		if (!String(v.name).trim()) e.name = t('sched.err.name');
		try {
			if (new URL(String(v.url).trim()).protocol !== 'https:') throw new Error();
		} catch {
			e.url = t('admin.hookUrlInvalid');
		}
		return e;
	}}
	onsubmit={async (v) => {
		await api.createWebhook({ name: String(v.name).trim(), url: String(v.url).trim(), allow_private: !!v.allow_private });
		toast(t('admin.hookCreated'));
		await load();
	}}
/>
<ConfirmDialog
	bind:open={delOpen}
	title={t('admin.hookDeleteTitle', { name: delFor?.name ?? '' })}
	body={t('admin.hookDeleteBody')}
	confirmLabel={t('admin.delete')}
	onconfirm={async () => {
		try {
			if (delFor) await api.deleteWebhook(delFor.id);
			toast(t('admin.hookDeleted'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
		await load();
	}}
/>

<style>
	.head {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 12px;
		flex-wrap: wrap;
	}
	.lead {
		font-size: 14px;
		max-width: 64ch;
	}
	.scroll {
		overflow-x: auto;
	}
	.r {
		text-align: right;
	}
	.note-s {
		margin-top: 8px;
	}
	@media (max-width: 720px) {
		.since {
			display: none;
		}
	}
</style>
