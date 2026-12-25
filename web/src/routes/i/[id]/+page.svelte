<script lang="ts">
	import ArrowLeft from 'phosphor-svelte/lib/ArrowLeft';
	import ArrowClockwise from 'phosphor-svelte/lib/ArrowClockwise';
	import Play from 'phosphor-svelte/lib/Play';
	import Skull from 'phosphor-svelte/lib/Skull';
	import Stop from 'phosphor-svelte/lib/Stop';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '#lib/api.ts';
	import BackupsTab from '#lib/components/BackupsTab.svelte';
	import ConfirmDialog from '#lib/components/ConfirmDialog.svelte';
	import Console from '#lib/components/Console.svelte';
	import Cover from '#lib/components/Cover.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FilesTab from '#lib/components/FilesTab.svelte';
	import InstanceNotices from '#lib/components/InstanceNotices.svelte';
	import McInstance from '#lib/components/mc/McInstance.svelte';
	import McRestartDialog from '#lib/components/mc/McRestartDialog.svelte';
	import MetricsTab from '#lib/components/MetricsTab.svelte';
	import PlayersTab from '#lib/components/PlayersTab.svelte';
	import SchedulerTab from '#lib/components/SchedulerTab.svelte';
	import SettingsTab from '#lib/components/SettingsTab.svelte';
	import StateLabel from '#lib/components/StateLabel.svelte';
	import { actionsFor } from '#lib/filters.ts';
	import { formatLimit, formatMb } from '#lib/format.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { can, errorMessage, instances, runAction, toast, upsertInstance } from '#lib/stores.svelte.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { restoring } from '#lib/tasks.ts';
	import { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { InstanceAction } from '#lib/types.ts';

	const TABS = [
		{ key: 'consola', label: 'tab.console' },
		{ key: 'metricas', label: 'tab.metrics' },
		{ key: 'archivos', label: 'tab.files' },
		{ key: 'copias', label: 'tab.backups' },
		{ key: 'programador', label: 'tab.scheduler' },
		{ key: 'jugadores', label: 'tab.players' },
		{ key: 'ajustes', label: 'tab.settings' }
	] as const satisfies readonly { key: string; label: MessageKey }[];
	type TabKey = (typeof TABS)[number]['key'];

	const id = $derived(page.params.id ?? '');
	const inst = $derived(instances.list.find((i) => i.id === id));
	const tab = $derived<TabKey>((TABS.find((x) => x.key === page.url.searchParams.get('tab'))?.key ?? 'consola') as TabKey);
	const a = $derived(inst ? actionsFor(inst) : null);

	let missing = $state(false);
	let loadError = $state<string | null>(null);
	let confirm = $state<{ action: InstanceAction; open: boolean }>({ action: 'kill', open: false });
	let mcRestart = $state<{ action: 'restart' | 'stop'; open: boolean }>({ action: 'restart', open: false });
	let busy = $state<InstanceAction | null>(null);

	// Una sola vigilancia de tareas por instancia: Archivos y Copias comparten el avance que llega por el WebSocket.
	let watcher = $state<TaskWatcher | null>(null);
	$effect(() => {
		if (!id) return;
		const w = new TaskWatcher(id);
		watcher = w;
		return () => {
			w.destroy();
			watcher = null;
		};
	});
	const restoringNow = $derived(!!watcher && restoring(watcher.list));

	// Si se entra directo por enlace, la lista aún puede no tenerla: se pide sola.
	$effect(() => {
		const current = id;
		if (!current || instances.list.some((i) => i.id === current)) return;
		missing = false;
		loadError = null;
		api
			.getInstance(current)
			.then(upsertInstance)
			.catch((e) => {
				if (e instanceof ApiError && e.status === 404) missing = true;
				else loadError = errorMessage(e);
			});
	});

	function setTab(k: TabKey) {
		const q = new URLSearchParams(page.url.searchParams.toString());
		q.set('tab', k);
		goto(`${page.url.pathname}?${q}`, { replace: true, reset: false });
	}
	function tabKey(e: KeyboardEvent, i: number) {
		let n = i;
		if (e.key === 'ArrowRight') n = (i + 1) % TABS.length;
		else if (e.key === 'ArrowLeft') n = (i - 1 + TABS.length) % TABS.length;
		else if (e.key === 'Home') n = 0;
		else if (e.key === 'End') n = TABS.length - 1;
		else return;
		e.preventDefault();
		setTab(TABS[n].key);
		queueMicrotask(() => document.getElementById(`tab-${TABS[n].key}`)?.focus());
	}

	async function act(action: InstanceAction) {
		if (!inst) return;
		busy = action;
		await runAction(inst.id, action);
		busy = null;
	}
	function ask(action: InstanceAction) {
		if (!inst) return;
		if (inst.template === MC_TEMPLATE && inst.state === 'running' && (action === 'stop' || action === 'restart')) {
			mcRestart = { action, open: true };
			return;
		}
		// Parar y reiniciar solo piden confirmación si hay gente conectada; forzar, siempre.
		if (action === 'kill' || ((action === 'stop' || action === 'restart') && inst.players > 0)) confirm = { action, open: true };
		else act(action);
	}
	const confirmBody = $derived(
		confirm.action === 'kill' ? t('confirm.kill') : t(confirm.action === 'stop' ? 'confirm.stop' : 'confirm.restart', { n: inst?.players ?? 0 })
	);
</script>

<svelte:head><title>{inst?.name ?? t('detail.title')} · Colmena</title></svelte:head>

{#if inst && inst.template === MC_TEMPLATE}
	<McInstance {inst} {watcher} {restoringNow} {a} {busy} {act} {ask} />
	<McRestartDialog bind:open={mcRestart.open} {inst} action={mcRestart.action} onimmediate={(x) => act(x)} />
	<ConfirmDialog
		bind:open={confirm.open}
		title={t(`confirm.${confirm.action}.title` as MessageKey)}
		body={confirmBody}
		confirmLabel={t(`action.${confirm.action}`)}
		onconfirm={() => act(confirm.action)}
	/>
{:else if inst}
	<div class="hero" data-state={inst.state}>
		<div class="art"><Cover cover={inst.art} /></div>
		<div class="fade"></div>
		<div class="page in">
			<a class="btn sm glass back" href="/"><ArrowLeft size={16} />{t('nav.library')}</a>
			<div class="title">
				<div class="tcol">
					<h1>{inst.name}</h1>
					<p class="meta">
						<StateLabel state={inst.state} install={inst.install.status} />
						<span class="mono muted">{inst.template_name}</span>
						{#each inst.ports as p (p.key)}<span class="mono muted" title={p.label}>:{p.port}/{p.protocol === 'both' ? 'tcp+udp' : p.protocol}</span>{/each}
						{#if inst.state === 'running'}
							<span class="mono muted">{inst.players}{inst.players_max ? `/${inst.players_max}` : ''} {t('unit.players')}</span>
							<span class="mono muted">{Math.round(inst.cpu)}% CPU</span>
							<span class="mono muted">{formatMb(inst.ram_mb)}{inst.ram_max_mb ? `/${formatMb(inst.ram_max_mb)}` : ''}</span>
						{:else}
							<span class="mono muted">{t('field.ramLimit', { size: formatLimit(inst.limits.ram_mb, t('common.noLimit')) })}</span>
						{/if}
					</p>
				</div>
				<div class="actions" role="group" aria-label={t('detail.actions')}>
					<button class="btn primary" disabled={!a?.start || busy !== null || !can.operate || restoringNow} onclick={() => act('start')}><Play size={16} weight="fill" />{t('action.start')}</button>
					<button class="btn glass" disabled={!a?.stop || busy !== null || !can.operate} onclick={() => ask('stop')}><Stop size={16} weight="fill" />{t('action.stop')}</button>
					<button class="btn glass" disabled={!a?.restart || busy !== null || !can.operate || restoringNow} onclick={() => ask('restart')}><ArrowClockwise size={16} />{t('action.restart')}</button>
					<button class="btn glass danger" disabled={!a?.kill || busy !== null || !can.operate} onclick={() => ask('kill')}><Skull size={16} />{t('action.kill')}</button>
				</div>
			</div>
		</div>
	</div>

	{#key inst.id}
	<div class="page body">
		<InstanceNotices {inst} {restoringNow} />

		<div class="tabs" role="tablist" aria-label={t('detail.sections')}>
			{#each TABS as x, i (x.key)}
				<button
					id="tab-{x.key}"
					role="tab"
					class="tab"
					aria-selected={tab === x.key}
					aria-controls="panel-{x.key}"
					tabindex={tab === x.key ? 0 : -1}
					onclick={() => setTab(x.key)}
					onkeydown={(e) => tabKey(e, i)}
				>
					{t(x.label)}
				</button>
			{/each}
		</div>

		<!-- La consola se mantiene montada para no perder el búfer ni la conexión al cambiar de pestaña. -->
		<div id="panel-consola" role="tabpanel" aria-labelledby="tab-consola" hidden={tab !== 'consola'}>
			<Console id={inst.id} state={inst.state} ramMax={inst.ram_max_mb} />
		</div>
		{#if tab === 'metricas'}
			<div id="panel-metricas" role="tabpanel" aria-labelledby="tab-metricas"><MetricsTab instance={inst} /></div>
		{:else if tab === 'archivos'}
			<div id="panel-archivos" role="tabpanel" aria-labelledby="tab-archivos"><FilesTab instance={inst} {watcher} /></div>
		{:else if tab === 'copias'}
			<div id="panel-copias" role="tabpanel" aria-labelledby="tab-copias"><BackupsTab instance={inst} {watcher} /></div>
		{:else if tab === 'programador'}
			<div id="panel-programador" role="tabpanel" aria-labelledby="tab-programador"><SchedulerTab instance={inst} /></div>
		{:else if tab === 'jugadores'}
			<div id="panel-jugadores" role="tabpanel" aria-labelledby="tab-jugadores"><PlayersTab /></div>
		{:else if tab === 'ajustes'}
			<div id="panel-ajustes" role="tabpanel" aria-labelledby="tab-ajustes"><SettingsTab instance={inst} /></div>
		{/if}
	</div>
	{/key}

	<ConfirmDialog
		bind:open={confirm.open}
		title={t(`confirm.${confirm.action}.title` as MessageKey)}
		body={confirmBody}
		confirmLabel={t(`action.${confirm.action}`)}
		onconfirm={() => act(confirm.action)}
	/>
{:else if missing}
	<div class="page">
		<EmptyState title={t('detail.missingTitle')} body={t('detail.missingBody')}>
			<a class="btn" href="/">{t('nav.library')}</a>
		</EmptyState>
	</div>
{:else if loadError}
	<div class="page">
		<EmptyState tone="error" title={t('lib.errorTitle')} body={loadError}>
			<a class="btn" href="/">{t('nav.library')}</a>
		</EmptyState>
	</div>
{:else}
	<div class="page" aria-busy="true">
		<div class="skeleton" style="height:140px;margin-bottom:16px"></div>
		<div class="skeleton" style="height:360px"></div>
	</div>
{/if}

<style>
	.hero {
		position: relative;
		border-bottom: 1px solid var(--rule);
		overflow: hidden;
	}
	.art {
		position: absolute;
		inset: 0;
		opacity: 0.85;
	}
	.fade {
		position: absolute;
		inset: 0;
		background: linear-gradient(color-mix(in srgb, var(--canvas) 10%, transparent), var(--canvas) 96%);
	}
	.in {
		position: relative;
		display: grid;
		gap: 36px;
		padding-top: 16px;
		padding-bottom: 20px;
	}
	.back {
		justify-self: start;
	}
	.title {
		display: flex;
		justify-content: space-between;
		align-items: flex-end;
		gap: 16px;
		flex-wrap: wrap;
	}
	h1 {
		font-size: 26px;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 16px;
		align-items: center;
		margin-top: 6px;
		font-size: 13px;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.btn.glass.danger {
		color: var(--bad-text);
		border-color: color-mix(in srgb, var(--bad) 40%, transparent);
	}
	@media (max-width: 640px) {
		.actions {
			width: 100%;
			display: grid;
			grid-template-columns: 1fr 1fr;
		}
		.in {
			gap: 20px;
		}
		h1 {
			font-size: 22px;
		}
	}
	.body {
		padding-top: 16px;
	}
	.tabs {
		display: flex;
		gap: 2px;
		margin-bottom: 16px;
		border-bottom: 1px solid var(--rule);
		overflow-x: auto;
		overflow-y: hidden;
		scrollbar-width: thin;
	}
	.tab {
		min-height: 44px;
		padding: 0 14px;
		background: none;
		border: 0;
		border-bottom: 2px solid transparent;
		color: var(--muted);
		font-size: 14px;
		cursor: pointer;
		white-space: nowrap;
		transition: color var(--t), border-color var(--t);
		margin-bottom: -1px;
	}
	.tab:hover {
		color: var(--text);
	}
	.tab[aria-selected='true'] {
		color: var(--text);
		border-bottom-color: var(--accent);
	}
	.tab:focus-visible {
		outline-offset: -2px;
	}
</style>
