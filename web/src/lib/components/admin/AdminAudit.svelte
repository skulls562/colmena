<script lang="ts">
	import { api } from '#lib/api.ts';
	import { actionGroups, actionLabel, auditUsers, filterAudit, groupLabel } from '#lib/audit.ts';
	import { formatDateTime } from '#lib/format.ts';
	import { intlLocale, t } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { AuditEntry } from '#lib/types.ts';
	import EmptyState from '../EmptyState.svelte';

	/** Con `id`, la de ese servidor; sin él, la del equipo. */
	let { id }: { id?: string } = $props();
	let list = $state<AuditEntry[] | null>(null);
	let error = $state<string | null>(null);
	let limit = $state(100);
	let query = $state('');
	let user = $state('');
	let action = $state('');
	let failedOnly = $state(false);
	let seq = 0;

	async function load() {
		const mine = ++seq;
		error = null;
		try {
			const l = await api.audit(limit, id);
			if (mine === seq) list = l;
		} catch (e) {
			if (mine === seq) error = errorMessage(e);
		}
	}
	$effect(() => {
		void limit;
		void id;
		load();
	});

	const shown = $derived(filterAudit(list ?? [], { query, user, action, failedOnly }));
	const filtered = $derived(!!query || !!user || !!action || failedOnly);
	const fmt = (ts: number) => new Date(ts).toLocaleString(intlLocale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' });
	void formatDateTime;
	function clear() {
		query = '';
		user = '';
		action = '';
		failedOnly = false;
	}
</script>

<p class="muted lead">{t(id ? 'share.auditLead' : 'admin.auditLead')}</p>
<div class="filters" role="search" aria-label={t('admin.auditFilters')}>
	<div class="field q">
		<label for="au-q">{t('admin.auditSearch')}</label>
		<input id="au-q" class="input" type="search" bind:value={query} autocomplete="off" />
	</div>
	<div class="field">
		<label for="au-u">{t('admin.auditUser')}</label>
		<select id="au-u" class="input" bind:value={user}>
			<option value="">{t('admin.all')}</option>
			{#each auditUsers(list ?? []) as u (u)}<option value={u}>{u}</option>{/each}
		</select>
	</div>
	<div class="field">
		<label for="au-a">{t('admin.auditAction')}</label>
		<select id="au-a" class="input" bind:value={action}>
			<option value="">{t('admin.all')}</option>
			{#each actionGroups(list ?? []) as a (a)}<option value={a}>{groupLabel(a)}</option>{/each}
		</select>
	</div>
	<div class="field">
		<label for="au-l">{t('admin.auditLimit')}</label>
		<select id="au-l" class="input" value={limit} onchange={(e) => (limit = Number(e.currentTarget.value))}>
			{#each [100, 250, 500] as n (n)}<option value={n}>{t('admin.lastN', { n })}</option>{/each}
		</select>
	</div>
	<label class="check"><input type="checkbox" bind:checked={failedOnly} />{t('admin.failedOnly')}</label>
	{#if filtered}<button class="btn sm ghost" onclick={clear}>{t('lib.clear')}</button>{/if}
</div>

{#if error}
	<EmptyState tone="error" title={t('admin.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !list}
	<div class="skeleton" style="height:240px" aria-busy="true"></div>
{:else if !shown.length}
	<EmptyState title={filtered ? t('lib.noneTitle') : t('admin.auditEmpty')} body={filtered ? t('admin.auditNone') : ''} />
{:else}
	<p class="count muted" aria-live="polite">{t('console.count', { shown: shown.length, total: list.length })}</p>
	<div class="card scroll">
		<table class="tbl audit">
			<caption class="sr-only">{t('admin.audit')}</caption>
			<thead><tr><th>{t('admin.when')}</th><th>{t('auth.username')}</th><th>{t('admin.what')}</th><th class="det">{t('admin.detail')}</th><th class="ip">IP</th><th>{t('admin.result')}</th></tr></thead>
			<tbody>
				{#each shown as e (e.id)}
					<tr class:fail={!e.ok}>
						<td class="mono muted nw">{fmt(e.ts)}</td>
						<td class="mono">{e.user || '—'}</td>
						<td title={e.action}>{actionLabel(e.action)}</td>
						<td class="det">{e.target}{#if e.target && e.detail}&nbsp;·&nbsp;{/if}<span class="muted">{e.detail}</span></td>
						<td class="mono muted ip">{e.ip || '—'}</td>
						<td>{#if e.ok}<span class="muted">{t('admin.ok')}</span>{:else}<span class="bad">{t('admin.failed')}</span>{/if}</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

<style>
	.lead {
		font-size: 14px;
		margin-bottom: 12px;
		max-width: 64ch;
	}
	.filters {
		display: flex;
		flex-wrap: wrap;
		gap: 10px 14px;
		align-items: flex-end;
		margin-bottom: 14px;
	}
	.filters .q {
		flex: 1 1 220px;
	}
	.filters .field:not(.q) {
		flex: 0 1 160px;
	}
	.count {
		font-size: 13px;
		margin-bottom: 6px;
	}
	.scroll {
		overflow-x: auto;
	}
	.audit {
		font-size: 13px;
		min-width: 640px;
	}
	.nw {
		white-space: nowrap;
	}
	.bad {
		color: var(--bad-text);
	}
	.fail td:first-child {
		box-shadow: inset 3px 0 0 var(--bad);
	}
	@media (max-width: 720px) {
		.ip,
		.det {
			display: none;
		}
		.audit {
			min-width: 0;
		}
	}
</style>
