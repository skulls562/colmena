<script lang="ts">
	import ArrowRight from 'phosphor-svelte/lib/ArrowRight';
	import Check from 'phosphor-svelte/lib/Check';
	import Power from 'phosphor-svelte/lib/Power';
	import Warning from 'phosphor-svelte/lib/Warning';
	import X from 'phosphor-svelte/lib/X';
	import { onMount, tick } from 'svelte';
	import { api } from '#lib/api.ts';
	import ConfirmDialog from '#lib/components/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import StateLabel from '#lib/components/StateLabel.svelte';
	import { actionsFor } from '#lib/filters.ts';
	import { formatBytes, relativeTime } from '#lib/format.ts';
	import { defaultSelected, hasGate, keepFailed, lastLines, summarizeBackups, type BackupSummary } from '#lib/hoy.ts';
	import { t, tSystemLine } from '#lib/i18n/index.ts';
	import { cleanAddr, cleanName, needsConfirm } from '#lib/minecraft/access.ts';
	import type { AccessRequest } from '#lib/minecraft/types.ts';
	import { can, errorMessage, instances, refreshInstances, runAction, toast } from '#lib/stores.svelte.ts';
	import type { ConsoleConnection, Instance, LogLine } from '#lib/types.ts';

	const POLL_MS = 8000;
	const BACKUP_POLL_MS = 60000;

	/* ---------- Servidores ---------- */
	let busy = $state<string | null>(null);
	let stopFor = $state<Instance | null>(null);
	let stopOpen = $state(false);
	let now = $state(Date.now());

	async function toggle(i: Instance) {
		if (i.state === 'running' || i.state === 'starting') {
			if (i.players > 0) {
				stopFor = i;
				stopOpen = true;
				return;
			}
			await act(i.id, 'stop');
		} else await act(i.id, 'start');
	}
	async function act(id: string, a: 'start' | 'stop') {
		busy = id;
		try {
			await runAction(id, a);
		} finally {
			busy = null;
		}
	}

	/* ---------- Solicitudes de entrada ---------- */
	interface Group {
		inst: Instance;
		requests: AccessRequest[];
	}
	let groups = $state<Group[]>([]);
	let reqError = $state(false);
	let reqLoaded = $state(false);
	let reqBusy = $state<string | null>(null);
	let sure = $state<{ inst: Instance; req: AccessRequest } | null>(null);
	let sureOpen = $state(false);
	let showAll = $state<Record<string, boolean>>({});
	const SHOWN = 5; // la cola no debe tapar el resto de la pantalla
	const gated = (i: Instance) => hasGate(i) && can.sees(i, 'players');
	const gateCount = $derived(instances.list.filter(gated).length);
	const total = $derived(groups.reduce((n, g) => n + g.requests.length, 0));

	async function loadRequests() {
		const mine = instances.list.filter(gated);
		const out: Group[] = [];
		const failed: string[] = [];
		await Promise.all(
			mine.map(async (inst) => {
				try {
					const a = await api.mcAccess(inst.id);
					if (a.mode !== 'gate' || a.pending < 1) return;
					const requests = await api.mcAccessRequests(inst.id);
					if (requests.length) out.push({ inst, requests });
				} catch {
					failed.push(inst.id);
				}
			})
		);
		groups = keepFailed(groups, out, failed, mine.map((m) => m.id));
		reqError = failed.length > 0;
		reqLoaded = true;
	}
	const reload = () => refreshInstances().then(() => (instances.loaded ? loadRequests() : undefined));

	async function decide(inst: Instance, r: AccessRequest, allow: boolean) {
		reqBusy = r.id;
		try {
			const rest = await api.mcAccessDecide(inst.id, r.id, allow);
			groups = groups.map((g) => (g.inst.id === inst.id ? { ...g, requests: rest } : g)).filter((g) => g.requests.length > 0);
			toast(t(allow ? 'mc.net.accepted' : 'mc.net.rejected', { name: cleanName(r.name) }));
		} catch (e) {
			if ((e as { status?: number }).status === 404) {
				toast(t('mc.net.gone'), 'error');
				loadRequests();
			} else toast(errorMessage(e), 'error');
		} finally {
			reqBusy = null;
		}
	}
	function accept(inst: Instance, r: AccessRequest) {
		if (needsConfirm(r)) {
			sure = { inst, req: r };
			sureOpen = true;
		} else decide(inst, r, true);
	}

	/* ---------- Consola de la instancia elegida (solo lectura) ---------- */
	let chosen = $state('');
	const watchable = $derived(instances.list.filter((i) => can.sees(i, 'console') || can.sees(i, 'backups')));
	const selId = $derived(watchable.some((i) => i.id === chosen) ? chosen : defaultSelected(watchable));
	const sel = $derived(instances.list.find((i) => i.id === selId));
	const mayRead = $derived(!!sel && can.sees(sel, 'console'));
	const mayCopies = $derived(!!sel && can.sees(sel, 'backups'));
	let lines = $state<LogLine[]>([]);
	let conn: ConsoleConnection | null = null;
	let connStatus = $state('connecting');
	let logEl = $state<HTMLDivElement>();
	let nextId = 0;
	const live = $derived(sel?.state === 'running' || sel?.state === 'starting');

	function stopConsole() {
		conn?.close();
		conn = null;
	}
	$effect(() => {
		const id = selId;
		const on = live && mayRead;
		stopConsole();
		lines = [];
		connStatus = 'connecting';
		if (!id || !on) return;
		let pending: LogLine[] = [];
		const timer = setInterval(() => {
			if (!pending.length) return;
			lines = lastLines([...lines, ...pending]);
			pending = [];
			tick().then(() => logEl && (logEl.scrollTop = logEl.scrollHeight));
		}, 400);
		conn = api.openConsole(id, {
			onMessage: (m) => {
				if (m.type === 'line') pending.push({ id: nextId++, ts: m.ts, level: m.level, text: m.level === 'system' ? tSystemLine(m.text) : m.text });
			},
			onStatus: (s) => (connStatus = s)
		});
		return () => {
			clearInterval(timer);
			stopConsole();
		};
	});

	/* ---------- Copias y espacio ---------- */
	let backups = $state<BackupSummary | null>(null);
	let backupError = $state(false);
	async function loadBackups(id: string) {
		if (!id) {
			backups = null;
			return;
		}
		try {
			const s = summarizeBackups(await api.listBackups(id));
			if (id === selId) {
				backups = s;
				backupError = false;
			}
		} catch {
			if (id === selId) backupError = true;
		}
	}
	$effect(() => {
		const id = mayCopies ? selId : '';
		backups = null;
		backupError = false;
		loadBackups(id);
		const timer = setInterval(() => loadBackups(id), BACKUP_POLL_MS);
		return () => clearInterval(timer);
	});

	onMount(() => {
		reload();
		const poll = setInterval(() => {
			// Sin la lista, pedir solicitudes diría «no hay» sin haber preguntado.
			if (document.visibilityState === 'visible' && instances.loaded) loadRequests();
		}, POLL_MS);
		const clock = setInterval(() => (now = Date.now()), 10000);
		return () => {
			clearInterval(poll);
			clearInterval(clock);
			stopConsole();
		};
	});
</script>

<svelte:head><title>{t('hoy.title')} · Colmena</title></svelte:head>

<div class="page hoy">
	<header class="head">
		<h1>{t('hoy.title')}</h1>
		{#if instances.updatedAt}<p class="muted"><span class="dim stamp">{t('hoy.refreshed', { when: relativeTime(instances.updatedAt, now) })}</span></p>{/if}
	</header>

	{#if !instances.loaded && !instances.error}
		<div class="cols" aria-busy="true" aria-label={t('common.loading')}>
			<div class="col"><div class="skeleton" style="height:172px"></div><div class="skeleton" style="height:88px"></div></div>
			<div class="col"><div class="skeleton" style="height:300px"></div></div>
		</div>
	{:else if !instances.loaded}
		<EmptyState tone="error" title={t('hoy.loadError')} body={instances.error ?? ''}>
			<button class="btn" onclick={reload}>{t('common.retry')}</button>
		</EmptyState>
	{:else}
	{#if instances.error}
		<p class="note warn stale" role="alert">{t('hoy.stale')} <button type="button" class="btn sm" onclick={reload}>{t('common.retry')}</button></p>
	{/if}

	<div class="cols">
		<div class="col">
			<!-- Refero 7e197bf9-e28c-45ad-b7a0-51ad33699eb7 – Kann «Sync Status» (reconstruido de la imagen): tarjeta oscura redondeada,
			     punto de estado con halo, control a la derecha y fondos interiores un tono más oscuros. -->
			<section aria-labelledby="h-srv" class="blk">
				<h2 id="h-srv">{t('hoy.servers')}</h2>
				{#if instances.list.length === 0}
					<p class="muted">{t('hoy.noServers')}</p>
				{:else}
					<ul class="srv-list">
						{#each instances.list as i (i.id)}
							{@const a = actionsFor(i)}
							{@const on = i.state === 'running' || i.state === 'starting'}
							<li class="srv" data-state={i.state}>
								<span class="glow" aria-hidden="true"></span>
								<div class="who">
									<a class="nm" href="/i/{i.id}" aria-label={t('hoy.open', { name: i.name })}>{i.name}</a>
									<div class="meta">
										<StateLabel state={i.state} install={i.install.status} asleep={i.asleep} />
										{#if i.state === 'running'}
											<span class="dim">{i.players > 0 ? t('hoy.players', { n: i.players }) : t('hoy.nobody')}</span>
										{/if}
									</div>
								</div>
								{#if can.act(i, 'power')}
									<button
										type="button"
										class="btn big {on ? 'danger' : 'primary'}"
										disabled={busy === i.id || (on ? !a.stop : !a.start)}
										aria-label={t(on ? 'hoy.stopAria' : 'hoy.startAria', { name: i.name })}
										onclick={() => toggle(i)}
									>
										<Power size={18} weight="bold" />
										{busy === i.id ? t('hoy.working') : t(on ? 'hoy.stop' : 'hoy.start')}
									</button>
								{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</section>

			<section aria-labelledby="h-req" class="blk">
				<h2 id="h-req">{t('hoy.requests')}{#if total}<span class="count mono">{t('hoy.requestsCount', { n: total })}</span>{/if}</h2>
				{#if reqError}
					<p class="note warn" role="alert">{t('hoy.requestsError')} <button type="button" class="btn sm" onclick={loadRequests}>{t('common.retry')}</button></p>
				{/if}
				{#if !reqLoaded}
					<div class="skeleton" style="height:44px" aria-busy="true"></div>
				{:else if total === 0}
					<!-- Con un fallo no se puede afirmar que no hay ninguna. -->
					{#if !reqError}<p class="muted">{gateCount === 0 ? t('hoy.requestsNoGate') : t('hoy.requestsNone')}</p>{/if}
				{:else}
					{#if groups.some((g) => !can.act(g.inst, 'players'))}<p class="note">{t('console.viewerOnly')}</p>{/if}
					{#each groups as g (g.inst.id)}
						<h3 class="of">{t('hoy.requestsFor', { name: g.inst.name })}</h3>
						<ul class="reqs" aria-label={t('hoy.requestsFor', { name: g.inst.name })}>
							{#each showAll[g.inst.id] ? g.requests : g.requests.slice(0, SHOWN) as r (r.id)}
								<li class="req" class:known={r.name_known}>
									<div class="rwho">
										<strong dir="auto" class="rnm">{cleanName(r.name)}</strong>
										<span class="dim rmeta"><span class="mono" dir="ltr">{cleanAddr(r.ip)}</span> · {relativeTime(r.last_at || r.at, now)}</span>
										{#if r.name_known}<span class="warnline"><Warning size={14} weight="fill" />{t('mc.net.nameKnown')}</span>{/if}
									</div>
									<div class="ract">
										<button type="button" class="btn big" disabled={!can.act(g.inst, 'players') || reqBusy === r.id} onclick={() => decide(g.inst, r, false)}><X size={16} />{t('mc.net.reject')}</button>
										<button type="button" class="btn big primary" disabled={!can.act(g.inst, 'players') || reqBusy === r.id} onclick={() => accept(g.inst, r)}><Check size={16} weight="bold" />{t('mc.net.accept')}</button>
									</div>
								</li>
							{/each}
						</ul>
						{#if g.requests.length > SHOWN}
							<button type="button" class="btn ghost" aria-expanded={!!showAll[g.inst.id]} onclick={() => (showAll = { ...showAll, [g.inst.id]: !showAll[g.inst.id] })}>{showAll[g.inst.id] ? t('mc.net.showLess') : t('mc.net.showMore', { n: g.requests.length - SHOWN })}</button>
						{/if}
					{/each}
				{/if}
			</section>
		</div>

		<div class="col">
			{#if watchable.length || !instances.list.length}
			<section aria-labelledby="h-con" class="blk">
				<h2 id="h-con">{t('hoy.console')}</h2>
				{#if watchable.length > 1}
					<div class="field">
						<label for="hoy-inst">{t('hoy.consoleInstance')}</label>
						<select id="hoy-inst" class="input" value={selId} onchange={(e) => (chosen = e.currentTarget.value)}>
							{#each watchable as i (i.id)}<option value={i.id}>{i.name}</option>{/each}
						</select>
					</div>
				{/if}
				<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
				<div class="log mono" bind:this={logEl} role="log" aria-live="off" aria-label={t('hoy.console')} tabindex="0">
					{#if sel && !mayRead}
						<p class="empty">{t('perm.noArea')}</p>
					{:else if !live}
						<p class="empty">{t('hoy.consoleOff')}</p>
					{:else if lines.length === 0}
						<p class="empty">{connStatus === 'open' ? t('hoy.consoleEmpty') : t('hoy.consoleConnecting')}</p>
					{:else}
						{#each lines as l (l.id)}<div class="ln" data-level={l.level}>{l.text}</div>{/each}
					{/if}
				</div>
				{#if mayRead && sel}<a class="more" href="/i/{sel.id}?tab=consola">{t('hoy.consoleFull')} <ArrowRight size={14} /></a>{/if}
			</section>

			<section aria-labelledby="h-bk" class="blk">
				<h2 id="h-bk">{t('hoy.backups')}</h2>
				{#if !sel}
					<p class="muted">{t('hoy.noServers')}</p>
				{:else if !mayCopies}
					<p class="muted">{t('perm.noArea')}</p>
				{:else if backupError}
					<p class="note warn" role="alert">{t('hoy.backupError')} <button type="button" class="btn sm" onclick={() => loadBackups(selId)}>{t('common.retry')}</button></p>
				{:else if backups === null}
					<p class="muted">{t('common.loading')}…</p>
				{:else}
					<div class="tile">
						<strong class="tnm">{sel.name}</strong>
						{#if backups.count === 0 && !backups.lastFailed}
							<p class="muted">{t('hoy.backupNone')}</p>
						{:else}
							{#if backups.lastOkAt}<p>{t('hoy.backupLast', { when: relativeTime(backups.lastOkAt, now) })}</p>{/if}
							<p class="muted">{t('hoy.backupCount', { n: backups.count, size: formatBytes(backups.totalBytes) })}</p>
							{#if backups.lastFailed}<p class="warnline"><Warning size={14} weight="fill" />{t('hoy.backupFailed')}</p>{/if}
						{/if}
					</div>
					<a class="more" href="/i/{sel.id}?tab=copias">{t('hoy.backupGo')} <ArrowRight size={14} /></a>
				{/if}
			</section>
			{/if}
		</div>
	</div>
	{/if}
</div>

<ConfirmDialog
	bind:open={stopOpen}
	title={t('hoy.stopTitle', { name: stopFor?.name ?? '' })}
	body={t('hoy.stopBody', { n: stopFor?.players ?? 0 })}
	confirmLabel={t('hoy.stopGo')}
	onconfirm={() => (stopFor ? act(stopFor.id, 'stop') : undefined)}
/>
<ConfirmDialog
	bind:open={sureOpen}
	title={t('mc.net.confirmName', { name: sure ? cleanName(sure.req.name) : '' })}
	body={t('mc.net.confirmNameBody', { name: sure ? cleanName(sure.req.name) : '' })}
	confirmLabel={t('mc.net.confirmNameGo')}
	onconfirm={() => (sure ? decide(sure.inst, sure.req, true) : undefined)}
/>

<style>
	.head {
		display: grid;
		gap: 4px;
		margin-bottom: 20px;
	}
	.stale {
		margin: 0 0 16px;
	}
	.stamp {
		font-size: 12px;
		white-space: nowrap;
	}
	.cols {
		display: grid;
		gap: 28px;
		align-items: start;
	}
	@media (min-width: 900px) {
		.cols {
			grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr);
		}
	}
	.col {
		display: grid;
		gap: 28px;
		min-width: 0;
	}
	.blk {
		display: grid;
		gap: 12px;
		min-width: 0;
	}
	h2 {
		display: flex;
		align-items: baseline;
		gap: 10px;
	}
	.count {
		font-size: 12px;
		font-weight: 400;
		color: var(--ready);
	}
	.of {
		color: var(--muted);
		font-weight: 450;
		margin-top: 4px;
	}
	/* Tarjetas de servidor: Kann 7e197bf9 (ver arriba). Estado = color del halo + texto; nunca solo color. */
	.srv-list {
		display: grid;
		gap: 10px;
	}
	.srv {
		position: relative;
		display: flex;
		align-items: center;
		gap: 14px;
		padding: 14px 14px 14px 18px;
		min-height: 76px;
		border: 1px solid var(--rule);
		border-radius: var(--r-frame);
		background: linear-gradient(180deg, color-mix(in srgb, var(--text) 3.5%, transparent), color-mix(in srgb, var(--text) 1.5%, transparent)), var(--card);
		overflow: hidden;
	}
	.glow {
		position: absolute;
		left: 0;
		top: 14px;
		bottom: 14px;
		width: 3px;
		border-radius: 0 3px 3px 0;
		background: var(--state, var(--edge));
		box-shadow: 0 0 14px 1px var(--state, transparent);
	}
	.who {
		display: grid;
		gap: 4px;
		min-width: 0;
		flex: 1;
	}
	.nm {
		color: var(--text);
		font-size: 16px;
		font-weight: 500;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		display: inline-flex;
		align-items: center;
		min-height: 24px;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 12px;
		font-size: 13px;
	}
	.btn.big {
		min-height: 44px;
		min-width: 44px;
		padding: 0 16px;
		font-size: 14px;
	}
	.srv .btn.big {
		min-width: 124px;
	}
	/* Solicitudes: lista de aprobaciones con Aceptar/Rechazar de 44 px. */
	.reqs {
		display: grid;
		gap: 8px;
	}
	.req {
		display: grid;
		gap: 12px;
		padding: 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
	}
	.req.known {
		border-color: color-mix(in srgb, var(--warn-text) 45%, transparent);
	}
	.rwho {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.rnm {
		font-size: 16px;
		font-weight: 500;
		overflow-wrap: anywhere;
	}
	.rmeta {
		font-size: 12px;
	}
	.ract {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 8px;
	}
	.warnline {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-size: 12px;
		color: var(--warn-text);
	}
	/* Consola de solo lectura: ~20 líneas, mono 12 px, sin saturar. */
	.log {
		height: 260px;
		overflow-y: auto;
		padding: 10px 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
		font-size: 12px;
		line-height: 1.55;
		overscroll-behavior: none;
	}
	.ln {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		color: var(--muted);
	}
	.ln[data-level='warn'] {
		color: var(--warn-text);
	}
	.ln[data-level='error'] {
		color: var(--bad-text);
	}
	.empty {
		color: var(--dim);
		font-family: var(--font);
		font-size: 13px;
	}
	.tile {
		display: grid;
		gap: 4px;
		padding: 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
		font-size: 14px;
	}
	.tnm {
		font-weight: 500;
	}
	.more {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		min-height: 44px;
		font-size: 13px;
	}
	@media (max-width: 640px) {
		.srv {
			padding-right: 12px;
		}
		.srv .btn.big {
			min-width: 112px;
		}
	}
</style>
