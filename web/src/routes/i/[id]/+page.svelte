<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '#lib/api.ts';
	import BackupsTab from '#lib/components/BackupsTab.svelte';
	import ConfirmDialog from '#lib/components/ConfirmDialog.svelte';
	import Console from '#lib/components/Console.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FilesTab from '#lib/components/FilesTab.svelte';
	import InstanceHeader from '#lib/components/InstanceHeader.svelte';
	import InstanceNotices from '#lib/components/InstanceNotices.svelte';
	import McInstance from '#lib/components/mc/McInstance.svelte';
	import McRestartDialog from '#lib/components/mc/McRestartDialog.svelte';
	import Meters from '#lib/components/Meters.svelte';
	import MetricsTab from '#lib/components/MetricsTab.svelte';
	import SchedulerTab from '#lib/components/SchedulerTab.svelte';
	import SettingsTab from '#lib/components/SettingsTab.svelte';
	import { actionsFor } from '#lib/filters.ts';
		import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { can, errorMessage, instances, runAction, toast, upsertInstance } from '#lib/stores.svelte.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { restoring } from '#lib/tasks.ts';
	import { TaskWatcher } from '#lib/tasks.svelte.ts';
	import type { Cap, InstanceAction } from '#lib/types.ts';

	// Jugadores solo existe en Minecraft, que tiene su propia ficha (McInstance).
	const TABS = [
		{ key: 'consola', label: 'tab.console', area: 'console' },
		{ key: 'metricas', label: 'tab.metrics', area: 'view' },
		{ key: 'archivos', label: 'tab.files', area: 'files' },
		{ key: 'copias', label: 'tab.backups', area: 'backups' },
		{ key: 'programador', label: 'tab.scheduler', area: 'power' },
		{ key: 'ajustes', label: 'tab.settings', area: 'view' }
	] as const satisfies readonly { key: string; label: MessageKey; area: Cap }[];
	type TabKey = (typeof TABS)[number]['key'];

	const id = $derived(page.params.id ?? '');
	const inst = $derived(instances.list.find((i) => i.id === id));
	const tabs = $derived(TABS.filter((x) => can.sees(inst, x.area)));
	const asked = $derived(page.url.searchParams.get('tab'));
	const tab = $derived<TabKey>((tabs.find((x) => x.key === asked) ?? tabs[0] ?? TABS[1]).key);
	// Una pestaña sin permiso pedida por la dirección lleva a la primera permitida.
	$effect(() => {
		if (inst && inst.template !== MC_TEMPLATE && asked && asked !== tab) setTab(tab);
	});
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
	// `listed` solo cambia cuando aparece o desaparece: así el sondeo de la lista no vuelve a pedirla ni hace parpadear el aviso.
	const listed = $derived(instances.list.some((i) => i.id === id));
	function load() {
		const current = id;
		missing = false;
		loadError = null;
		api
			.getInstance(current)
			.then(upsertInstance)
			.catch((e) => {
				if (current !== id) return;
				if (e instanceof ApiError && e.status === 404) missing = true;
				else loadError = errorMessage(e);
			});
	}
	$effect(() => {
		if (id && !listed) load();
	});

	function setTab(k: TabKey) {
		const q = new URLSearchParams(page.url.searchParams.toString());
		q.set('tab', k);
		goto(`${page.url.pathname}?${q}`, { replace: true, reset: false });
	}
	function tabKey(e: KeyboardEvent, i: number) {
		let n = i;
		if (e.key === 'ArrowRight') n = (i + 1) % tabs.length;
		else if (e.key === 'ArrowLeft') n = (i - 1 + tabs.length) % tabs.length;
		else if (e.key === 'Home') n = 0;
		else if (e.key === 'End') n = tabs.length - 1;
		else return;
		e.preventDefault();
		const key = tabs[n].key;
		setTab(key);
		queueMicrotask(() => document.getElementById(`tab-${key}`)?.focus());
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
		if (action === 'kill' || ((action === 'stop' || action === 'restart' || action === 'sleep') && inst.players > 0)) confirm = { action, open: true };
		else act(action);
	}
	const confirmBody = $derived(
		confirm.action === 'kill' ? t('confirm.kill') : t(`confirm.${confirm.action}` as MessageKey, { n: inst?.players ?? 0 })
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
	<InstanceHeader {inst} {a} {busy} {act} {ask} {restoringNow}>
		{#snippet meta()}
			<span class="mono muted">{inst.template_name}</span>
			{#each inst.ports as p (p.key)}<span class="mono muted" title={p.label}>:{p.port}/{p.protocol === 'both' ? 'tcp+udp' : p.protocol}</span>{/each}
		{/snippet}
	</InstanceHeader>

	{#key inst.id}
	<div class="page body">
		<InstanceNotices {inst} {restoringNow} />
		<div class="usage"><Meters instance={inst} compact /></div>

		<div class="tabs" role="tablist" aria-label={t('detail.sections')}>
			{#each tabs as x, i (x.key)}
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
		{#if can.sees(inst, 'console')}
			<div id="panel-consola" role="tabpanel" aria-labelledby="tab-consola" hidden={tab !== 'consola'}>
				<Console id={inst.id} state={inst.state} ramMax={inst.ram_max_mb} />
			</div>
		{/if}
		{#if tab === 'metricas'}
			<div id="panel-metricas" role="tabpanel" aria-labelledby="tab-metricas"><MetricsTab instance={inst} /></div>
		{:else if tab === 'archivos'}
			<div id="panel-archivos" role="tabpanel" aria-labelledby="tab-archivos"><FilesTab instance={inst} {watcher} /></div>
		{:else if tab === 'copias'}
			<div id="panel-copias" role="tabpanel" aria-labelledby="tab-copias"><BackupsTab instance={inst} {watcher} /></div>
		{:else if tab === 'programador'}
			<div id="panel-programador" role="tabpanel" aria-labelledby="tab-programador"><SchedulerTab instance={inst} /></div>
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
		<EmptyState tone="error" title={t('detail.loadError')} body={loadError}>
			<button class="btn primary" onclick={load}>{t('common.retry')}</button>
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
	.body {
		padding-top: 16px;
	}
	.usage {
		margin-bottom: 14px;
	}
</style>
