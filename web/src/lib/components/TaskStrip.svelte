<script lang="ts">
	import X from 'phosphor-svelte/lib/X';
	import { formatBytes } from '#lib/format.ts';
	import { t, tSavedError, tTaskMessage, tTaskStep, type MessageKey } from '#lib/i18n/index.ts';
	import { canCancel, isActive, taskPercent } from '#lib/tasks.ts';
	import type { Task } from '#lib/types.ts';
	import { session } from '#lib/stores.svelte.ts';

	let {
		tasks,
		oncancel,
		ondismiss
	}: { tasks: Task[]; oncancel: (t: Task) => void; ondismiss: (t: Task) => void } = $props();
	const kindLabel = (k: string) => t(`task.${k}` as MessageKey);
	const statusLabel = (s: Task['status']) => t(`task.status.${s}` as MessageKey);
</script>

{#if tasks.length}
	<ul class="strip" aria-label={t('task.list')}>
		{#each tasks as task (task.id)}
			{@const pct = taskPercent(task)}
			<li class="item" data-status={task.status}>
				<div class="head">
					<span class="what">{kindLabel(task.kind)}</span>
					<span class="step muted" role={isActive(task) ? 'status' : undefined}>
						{#if isActive(task)}{tTaskStep(task) || statusLabel(task.status)}{#if pct !== null}<span class="mono pct">{pct}%{#if task.total > 0}&nbsp;·&nbsp;{formatBytes(task.done)} / {formatBytes(task.total)}{/if}</span>{/if}
						{:else}{statusLabel(task.status)}{/if}
					</span>
					<span class="end">
						{#if canCancel(task, session.user?.role, session.user?.can_modify)}
							<button class="btn sm" onclick={() => oncancel(task)}>{t('common.cancel')}</button>
						{:else if isActive(task) && task.kind === 'backup_restore'}
							<span class="dim why">{t('task.restoreAdmin')}</span>
						{/if}
						{#if !isActive(task)}
							<button class="btn sm ghost icon" aria-label={t('common.close')} onclick={() => ondismiss(task)}><X size={16} /></button>
						{/if}
					</span>
				</div>
				{#if isActive(task)}
					<div class="progress" class:indet={pct === null} role="progressbar" aria-label={kindLabel(task.kind)} aria-valuemin="0" aria-valuemax="100" aria-valuenow={pct ?? undefined}><i style={pct === null ? '' : `width:${pct}%`}></i></div>
				{/if}
				{#if task.error}<p class="err" role="alert">{tSavedError(task)}</p>{/if}
				{#if task.message && !task.error}<p class="muted msg">{tTaskMessage(task)}</p>{/if}
			</li>
		{/each}
	</ul>
{/if}

<style>
	.strip {
		display: grid;
		gap: 8px;
		margin-bottom: 12px;
	}
	.item {
		display: grid;
		gap: 8px;
		grid-template-columns: minmax(0, 1fr);
		overflow-wrap: anywhere;
		padding: 10px 12px;
		border: 1px solid var(--rule);
		border-left: 3px solid var(--accent);
		border-radius: var(--r-ctl);
		background: var(--card);
	}
	.item[data-status='done'] {
		border-left-color: var(--ok);
	}
	.item[data-status='failed'] {
		border-left-color: var(--bad);
	}
	.item[data-status='canceled'] {
		border-left-color: var(--edge);
	}
	.head {
		display: flex;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.what {
		font-weight: 500;
		font-size: 14px;
	}
	.step {
		font-size: 13px;
		flex: 1 1 200px;
		min-width: 0;
	}
	.pct {
		margin-left: 10px;
	}
	.end {
		display: flex;
		align-items: center;
		gap: 6px;
		margin-left: auto;
	}
	.why {
		font-size: 12px;
	}
	.msg,
	.err {
		font-size: 13px;
	}
</style>
