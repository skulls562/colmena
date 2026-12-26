<script lang="ts">
	import Archive from 'phosphor-svelte/lib/Archive';
	import ArrowClockwise from 'phosphor-svelte/lib/ArrowClockwise';
	import CheckCircle from 'phosphor-svelte/lib/CheckCircle';
	import Copy from 'phosphor-svelte/lib/Copy';
	import Play from 'phosphor-svelte/lib/Play';
	import Stop from 'phosphor-svelte/lib/Stop';
	import UserPlus from 'phosphor-svelte/lib/UserPlus';
	import WarningCircle from 'phosphor-svelte/lib/WarningCircle';
	import XCircle from 'phosphor-svelte/lib/XCircle';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { shareAddresses } from '#lib/minecraft/access.ts';
	import McAskSwitch from './McAskSwitch.svelte';
	import McRules from './McRules.svelte';
	import Dialog from '../Dialog.svelte';
	import PlayitCard from '../PlayitCard.svelte';
	import Broadcast from 'phosphor-svelte/lib/Broadcast';
	import PaintBrush from 'phosphor-svelte/lib/PaintBrush';
	import ArrowSquareOut from 'phosphor-svelte/lib/ArrowSquareOut';
	import { accessAlerts } from '#lib/minecraft/accessAlerts.svelte.ts';
	import { dismissRestartOp, isRestartActive, isRestartCancelable, restartState, setRestartOp } from '#lib/minecraft/restartState.svelte.ts';
	import { formatBytes, formatMb, relativeTime } from '#lib/format.ts';
	import { t, tCheck, type MessageKey } from '#lib/i18n/index.ts';
	import type { McOverview, McPreflightItem } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance, InstanceAction } from '#lib/types.ts';
	import EmptyState from '../EmptyState.svelte';
	import Meters from '../Meters.svelte';
	import QrCode from '../QrCode.svelte';
	import IncidentsPanel from './IncidentsPanel.svelte';
	import McInviteCard from './McInviteCard.svelte';
	import McPerformance from './McPerformance.svelte';

	let {
		inst,
		a,
		busy,
		act,
		ask,
		restoringNow
	}: {
		inst: Instance;
		a: { start: boolean; stop: boolean; restart: boolean; kill: boolean } | null;
		busy: InstanceAction | null;
		act: (a: InstanceAction) => void | Promise<void>;
		ask: (a: InstanceAction) => void;
		restoringNow: boolean;
	} = $props();

	let ov = $state<McOverview | null>(null);
	let checks = $state<McPreflightItem[] | null>(null);
	let error = $state<string | null>(null);
	let rechecking = $state(false);
	let backingUp = $state(false);
	let inviteOpen = $state(false);
	let perfOpen = $state(false);
	let playitOpen = $state(false);

	/** Texto para WhatsApp o Discord con la dirección que sirve desde fuera, la versión y el software. */
	async function copyInvite() {
		try {
			const c = await api.mcInviteGet(inst.id);
			const text = t('invite.text', { name: c.name, address: c.address, version: c.mc_version, software: c.software });
			await navigator.clipboard.writeText(c.scope === 'local' ? `${text}\n${t('invite.local')}` : text);
			toast(t('invite.copied'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	let cancelingRestart = $state(false);

	const op = $derived(restartState.byId[inst.id] ?? null);
	const opActive = $derived(isRestartActive(op));
	const opCancelable = $derived(isRestartCancelable(op));

	async function load() {
		try {
			ov = await api.mcOverview(inst.id);
			checks = checks ?? ov.preflight;
			error = null;
		} catch (e) {
			error = errorMessage(e);
		}
		api
			.mcRestartGet(inst.id)
			.then((r) => setRestartOp(inst.id, r.operation))
			.catch(() => {});
	}
	async function cancelOp() {
		cancelingRestart = true;
		try {
			const r = await api.mcRestartCancel(inst.id);
			setRestartOp(inst.id, r.operation);
			dismissRestartOp(inst.id); // lo canceló la propia persona: ya lo sabe, no hace falta banner
			toast(t('mc.rs.canceled'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			cancelingRestart = false;
		}
	}
	onMount(() => {
		load();
		const timer = setInterval(() => document.visibilityState === 'visible' && load(), 10_000);
		return () => clearInterval(timer);
	});

	async function recheck() {
		rechecking = true;
		try {
			checks = await api.mcPreflight(inst.id);
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			rechecking = false;
		}
	}
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast(t('mc.copied'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
	async function backup() {
		backingUp = true;
		try {
			await api.createBackup(inst.id, { name: t('mc.ov.backupName') });
			toast(t('mc.ov.backupStarted'));
			goto('?tab=copias', { replaceState: true });
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			backingUp = false;
		}
	}

	const shared = $derived(ov ? shareAddresses(ov.address) : []);
	const main = $derived(shared[0]);

	const waiting = $derived(accessAlerts.pending[inst.id] ?? 0);
	const running = $derived(inst.state === 'running');
	const ramMax = $derived(ov?.health.ram_max_mb || inst.ram_max_mb || inst.limits.ram_mb);
	const ramUsed = $derived(running ? (ov?.health.ram_mb || inst.ram_mb) : 0);
	const ramPct = $derived(ramMax ? Math.min(100, Math.round((ramUsed / ramMax) * 100)) : 0);
	const tps = $derived(ov?.health.tps);
	const tpsTone = $derived(tps === undefined ? '' : tps >= 18 ? 'ok' : tps >= 15 ? 'warn' : 'bad');
	const worst = $derived((checks ?? []).some((c) => c.state === 'bad') ? 'bad' : (checks ?? []).some((c) => c.state === 'warn') ? 'warn' : 'ok');
	const problems = $derived((checks ?? []).filter((c) => c.state !== 'ok'));
	const okChecks = $derived((checks ?? []).filter((c) => c.state === 'ok'));
	const headline = $derived(
		inst.install.status !== 'ready'
			? t('mc.ov.installing')
			: inst.asleep
				? t('state.asleep')
			: inst.state === 'running'
				? t('mc.ov.running')
				: inst.state === 'starting'
					? t('mc.ov.starting')
					: inst.state === 'stopping'
						? t('mc.ov.stopping')
						: inst.state === 'crashed'
							? t('mc.ov.crashed')
							: t('mc.ov.stopped')
	);
	const sub = $derived(
		inst.asleep ? t('sleep.hint') : inst.state === 'running' ? t('mc.ov.runningSub') : inst.state === 'crashed' ? t('mc.ov.crashedSub') : inst.state === 'stopped' ? t('mc.ov.stoppedSub') : ''
	);
</script>

{#if error && !ov}
	<EmptyState tone="error" title={t('mc.ov.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else}
	<div class="ov">
		<div class="main">
			<section class="status" data-state={inst.state} aria-labelledby="ov-h">
				<h3 id="ov-h" class="big">{headline}</h3>
				{#if sub}<p class="muted sub">{sub}</p>{/if}
				<div class="cta">
					{#if a?.stop}
						<button class="btn halt lg" disabled={busy !== null || !can.operate} onclick={() => ask('stop')}><Stop size={18} weight="fill" />{t('action.stop')}</button>
					{:else}
						<button class="btn primary lg" disabled={!a?.start || busy !== null || !can.operate || restoringNow} onclick={() => act('start')}><Play size={18} weight="fill" />{t('action.start')}</button>
					{/if}
					{#if a?.restart}<button class="btn again lg" disabled={busy !== null || !can.operate} onclick={() => ask('restart')}><ArrowClockwise size={18} />{t('action.restart')}</button>{/if}
				</div>
			</section>

			<McAskSwitch {inst} />

			<!-- Caído: la explicación y sus arreglos van aquí arriba, no escondidos en la columna de salud. -->
			{#if inst.state === 'crashed'}
				<section aria-label={t('mc.ov.alerts')}><IncidentsPanel {inst} variant="card" /></section>
			{/if}

			{#if op && opActive}
				<section class="wait" role="status" aria-label={t('mc.rs.titleRestart')}>
					<ArrowClockwise size={20} />
					<p>
						{t('mc.rs.banner', {
							phase: t(`mc.rs.phase.${op.phase}` as MessageKey),
							action: op.action === 'stop' ? t('mc.rs.actStop') : t('mc.rs.actRestart')
						})}
						{#if op.until} · <span class="dim">{t('mc.rs.until', { when: relativeTime(op.until) })}</span>{/if}
						{#if op.players > 0} · <span class="dim">{t('mc.rs.players', { n: op.players })}</span>{/if}
					</p>
					{#if opCancelable && can.operate}
						<button class="btn sm" disabled={cancelingRestart} onclick={cancelOp}>{t('mc.rs.cancel')}</button>
					{/if}
				</section>
			{/if}

			{#if waiting > 0}
				<section class="wait" role="status" aria-label={t('mc.net.reqH')}>
					<UserPlus size={20} />
					<p>{t('mc.net.banner', { n: waiting })}</p>
					<a class="btn sm" href="?tab=red" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.net.review')}</a>
				</section>
			{/if}

			<Meters instance={inst} />

			<section class="addr" aria-labelledby="addr-h">
				<div class="addrtxt">
					<h3 id="addr-h">{t('mc.ov.address')}</h3>
					{#if main}
						<strong class="label">{t(`mc.ov.addr.${main.k}` as MessageKey)}</strong>
						<p class="mono code">{main.v}</p>
						<p class="hint">{main.k === 'local' ? t('mc.ov.addressHelp') : `${t('mc.ov.addr.paste')} ${t(`mc.ov.addr.${main.k}Help` as MessageKey)}`}</p>
						{#if inst.state === 'stopped' || inst.state === 'crashed'}<p class="hint">{t('mc.ov.addr.off')}</p>{/if}
						<div class="addrbtns">
							<button class="btn sm" onclick={() => copy(main.v)}><Copy size={16} />{t('mc.ov.copy')}</button>
							<button class="btn sm primary" onclick={copyInvite}><Copy size={16} />{t('invite.copy')}</button>
							<button class="btn sm ghost" onclick={() => (inviteOpen = true)}><UserPlus size={16} />{t('mc.ic.open')}</button>
						</div>
						{#each shared.slice(1) as o (o.k)}
							<div class="outside">
								<strong>{t(`mc.ov.addr.${o.k}` as MessageKey)}</strong>
								<span class="mono">{o.v}</span>
								<button class="btn sm ghost" onclick={() => copy(o.v)}><Copy size={16} />{t('mc.ov.copy')}</button>
								{#if o.k !== 'local'}<p class="hint">{t(`mc.ov.addr.${o.k}Help` as MessageKey)}</p>{/if}
							</div>
						{/each}
						{#if main.k === 'local'}<p class="hint"><a href="?tab=red" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.ov.addr.none')}</a></p>{/if}
					{:else}
						<div class="skeleton" style="height:28px;width:220px"></div>
					{/if}
				</div>
				{#if main}<div class="qr"><QrCode value={main.v} label={t('mc.ov.qr')} /><span class="hint">{t('mc.ov.qrHelp')}</span></div>{/if}
			</section>

			<section class="more" aria-label={t('mc.ov.shortcuts')}>
				<button class="line" disabled={backingUp || !can.operate} onclick={backup}>
					<Archive size={20} /><span><strong>{t('mc.ov.backupNow')}</strong><small>{ov?.last_backup_at ? t('mc.ov.lastBackup', { when: relativeTime(ov.last_backup_at) }) : t('mc.ov.noBackup')}</small></span>
				</button>
				<a class="line" href="?tab=red" data-sveltekit-replacestate data-sveltekit-noscroll>
					<UserPlus size={20} /><span><strong>{t('mc.ov.invite')}</strong><small>{t('mc.ov.inviteSub')}</small></span>
				</a>
				<button class="line" onclick={() => (playitOpen = true)}>
					<Broadcast size={20} /><span><strong>{t('playit.home')}</strong><small>{t('playit.homeSub')}</small></span>
				</button>
				<a class="line" href="?tab=ajustes&modo=decorar" data-sveltekit-replacestate data-sveltekit-noscroll>
					<PaintBrush size={20} /><span><strong>{t('decor.open')}</strong><small>{t('decor.openSub')}</small></span>
				</a>
			</section>

			<McRules {inst} />

			<section class="world" aria-labelledby="w-h">
				<h3 id="w-h">{t('mc.ov.world')}</h3>
				{#if ov}
					<dl>
						<div><dt>{t('mc.ov.worldName')}</dt><dd class="mono">{ov.world.name}</dd></div>
						<div><dt>{t('mc.ov.size')}</dt><dd class="mono">{formatBytes(ov.world.size_bytes)}</dd></div>
						<div><dt>{t('mc.ov.difficulty')}</dt><dd>{t(`mc.diff.${ov.world.difficulty}` as MessageKey)}</dd></div>
						<div><dt>{t('mc.ov.mode')}</dt><dd>{t(`mc.mode.${ov.world.gamemode}` as MessageKey)}</dd></div>
						{#if ov.world.seed}<div><dt>{t('mc.ov.seed')}</dt><dd class="mono seed">{ov.world.seed} <button class="btn sm icon ghost" aria-label={t('mc.ov.copySeed')} onclick={() => copy(ov!.world.seed!)}><Copy size={14} /></button></dd></div>{/if}
						<div><dt>{t('mc.ov.software')}</dt><dd class="mono">{ov.software.id} {ov.software.mc_version} <span class="dim">{ov.software.build}</span></dd></div>
					</dl>
				{:else}
					<div class="skeleton" style="height:120px"></div>
				{/if}
			</section>
		</div>

		<aside class="side matrix" aria-label={t('mc.ov.health')}>
			<section class="cell">
				<div class="chead">
					<h3>{t('mc.ov.health')}</h3>
					<button class="btn sm ghost" onclick={() => (perfOpen = true)}>{t('mc.pf.open')}</button>
				</div>
				<div class="meter" role="meter" aria-label={t('field.ram')} aria-valuemin="0" aria-valuemax={ramMax} aria-valuenow={ramUsed}>
					<div class="mhead"><span>{t('field.ram')}</span><span class="mono">{running ? formatMb(ramUsed) : '-'} / {formatMb(ramMax)}</span></div>
					<div class="progress"><i style="width:{ramPct}%"></i></div>
				</div>
				<dl class="kv">
					<div><dt>{t('mc.ov.playersNow')}</dt><dd class="mono">{running ? inst.players : 0}{inst.players_max ? ` / ${inst.players_max}` : ''}</dd></div>
					<!-- El servidor real aún no manda TPS ni MSPT: sin dato no se enseña la fila (un guion parecería un valor). -->
					{#if tps !== undefined}<div><dt>TPS</dt><dd class="mono {tpsTone}">{tps.toFixed(1)}</dd></div>{/if}
					{#if ov?.health.mspt !== undefined}<div><dt>MSPT</dt><dd class="mono">{ov.health.mspt.toFixed(0)} ms</dd></div>{/if}
				</dl>
				{#if running && inst.player_names.length}<p class="names muted">{inst.player_names.join(', ')}</p>{/if}
			</section>

			<section class="cell" aria-labelledby="pf-h">
				<div class="chead">
					<h3 id="pf-h">{t('mc.ov.preflight')}</h3>
					<button class="btn sm ghost" disabled={rechecking} onclick={recheck}>{rechecking ? t('mc.ov.rechecking') : t('mc.ov.recheck')}</button>
				</div>
				{#if !checks}
					<div class="skeleton" style="height:90px"></div>
				{:else}
					<p class="verdict {worst}" role="status">
						{#if worst === 'ok'}<CheckCircle size={18} weight="fill" />{t('mc.ov.allGood')}{:else if worst === 'warn'}<WarningCircle size={18} weight="fill" />{t('mc.ov.someWarn', { n: problems.length })}{:else}<XCircle size={18} weight="fill" />{t('mc.ov.someBad', { n: problems.length })}{/if}
					</p>
					<ul class="checks">
						{#each problems as c (c.id)}
							{@const ct = tCheck(c)}
							<li data-st={c.state}>
								<div class="ct">{#if c.state === 'bad'}<XCircle size={16} weight="fill" />{:else}<WarningCircle size={16} weight="fill" />{/if}<strong>{ct.title}</strong></div>
								<p class="muted">{ct.detail}</p>
								{#if ct.fix}<p class="fix"><span class="dim">{t('mc.ov.fix')}</span> {ct.fix}</p>{/if}
							</li>
						{/each}
					</ul>
					{#if okChecks.length}
						<details class="okd">
							<summary>{t('mc.ov.okCount', { n: okChecks.length })}</summary>
							<ul class="checks">
								{#each okChecks as c (c.id)}
									{@const ct = tCheck(c)}
									<li data-st="ok"><div class="ct"><CheckCircle size={16} weight="fill" /><strong>{ct.title}</strong></div><p class="muted">{ct.detail}</p></li>
								{/each}
							</ul>
						</details>
					{/if}
				{/if}
			</section>

			{#if inst.state !== 'crashed'}
				<section class="cell" aria-labelledby="al-h">
					<h3 id="al-h">{t('mc.ov.alerts')}</h3>
					<IncidentsPanel {inst} variant="card" />
				</section>
			{/if}
		</aside>
	</div>
	<McInviteCard bind:open={inviteOpen} {inst} />
	<Dialog bind:open={playitOpen} label={t('playit.home')}>
		<div class="playbox">
			<h2>{t('playit.home')}</h2>
			<p>{t('playit.homeSub')}</p>
			{#if can.admin}<PlayitCard id={inst.id} port={inst.port ?? 25565} />{/if}
			<a class="btn sm" href="https://playit.gg" target="_blank" rel="noopener noreferrer">{t('playit.site')}<ArrowSquareOut size={14} /></a>
			<a href="?tab=red" data-sveltekit-replacestate data-sveltekit-noscroll onclick={() => (playitOpen = false)}>{t('playit.manual')}</a>
			<button class="btn sm ghost" onclick={() => (playitOpen = false)}>{t('common.close')}</button>
		</div>
	</Dialog>
	<McPerformance bind:open={perfOpen} {inst} />
{/if}

<style>
	.playbox {
		display: grid;
		gap: 12px;
		padding: 22px;
		justify-items: start;
	}
	/* Aviso de solicitudes: tinte ámbar de la marca muy bajo, sin icono grande ni animación. */
	.wait {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 12px 16px;
		border: 1px solid color-mix(in srgb, var(--ready) 28%, transparent);
		border-radius: var(--r-card);
		background: color-mix(in srgb, var(--ready) 6%, transparent);
		flex-wrap: wrap;
	}
	.wait :global(svg) {
		color: var(--ready);
		flex: none;
	}
	.wait p {
		flex: 1 1 200px;
		font-size: 14px;
	}
	.ov {
		display: grid;
		grid-template-columns: minmax(0, 1.4fr) minmax(300px, 1fr);
		gap: 40px;
		align-items: start;
	}
	@media (max-width: 1080px) {
		.ov {
			grid-template-columns: minmax(0, 1fr);
			gap: 28px;
		}
	}
	.main {
		display: grid;
		gap: 36px;
	}
	h3 {
		font-size: 13px;
		font-weight: 500;
		color: var(--muted);
		margin-bottom: 10px;
	}
	.status {
		padding: 4px 0 0 18px;
		border-left: 3px solid var(--state, var(--edge));
	}
	.big {
		font-size: 30px;
		font-weight: 500;
		letter-spacing: -0.02em;
		line-height: 1.15;
		color: var(--text);
		margin: 0;
	}
	.sub {
		margin-top: 6px;
		max-width: 52ch;
	}
	.cta {
		display: flex;
		flex-wrap: wrap;
		gap: 10px;
		margin-top: 18px;
	}
	.btn.lg {
		min-height: 48px;
		padding: 0 20px;
		font-size: 14px;
	}
	.addr {
		display: flex;
		justify-content: space-between;
		gap: 24px;
		flex-wrap: wrap;
		align-items: flex-start;
	}
	.label {
		font-size: 14px;
		font-weight: 500;
	}
	.code {
		font-size: 22px;
		letter-spacing: -0.01em;
		margin: 0 0 4px;
		overflow-wrap: anywhere;
	}
	.addrtxt .btn {
		margin-top: 10px;
	}
	.addrbtns {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		margin-top: 10px;
	}
	.addrbtns .btn {
		margin-top: 0;
	}
	.outside {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 10px;
		margin-top: 12px;
		font-size: 14px;
		overflow-wrap: anywhere;
	}
	.outside strong {
		font-weight: 500;
	}
	.addrtxt .outside .btn {
		margin-top: 0;
	}
	.outside p {
		flex-basis: 100%;
		max-width: 60ch;
	}
	.qr {
		display: grid;
		gap: 6px;
		justify-items: start;
		width: 132px;
	}
	.qr :global(.qr) {
		width: 132px;
	}
	.qr .hint {
		font-size: 12px;
	}
	.more {
		display: grid;
		border-top: 1px solid var(--rule);
	}
	.line {
		display: flex;
		align-items: center;
		gap: 14px;
		min-height: 64px;
		padding: 0 4px;
		border: 0;
		border-bottom: 1px solid var(--rule);
		background: none;
		color: var(--text);
		text-align: left;
		cursor: pointer;
		transition: background var(--t), padding var(--t);
	}
	.line:hover:not(:disabled) {
		background: var(--well);
		padding-left: 12px;
		text-decoration: none;
	}
	.line:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}
	.line span {
		display: grid;
		gap: 2px;
	}
	.line strong {
		font-weight: 500;
		font-size: 14px;
	}
	.line small {
		color: var(--dim);
		font-size: 13px;
	}
	.world dl,
	.kv {
		display: grid;
		gap: 0;
		margin: 0;
	}
	.world dl {
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0 28px;
	}
	@media (max-width: 560px) {
		.world dl {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	dl > div {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		padding: 8px 0;
		border-bottom: 1px solid var(--rule);
		font-size: 14px;
	}
	dt {
		color: var(--dim);
	}
	dd {
		margin: 0;
		text-align: right;
		overflow-wrap: anywhere;
	}
	.seed {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		font-size: 12px;
	}
	/* Refero 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 – Axiom: «Shared border matrix» (ver app.css, .matrix): la salud, la
	   comprobación y las alertas son tres celdas de un solo marco con divisores finos, no tarjetas sueltas. */
	.side.matrix {
		grid-template-columns: minmax(0, 1fr);
	}
	.cell {
		padding: 18px;
	}
	.chead {
		display: flex;
		justify-content: space-between;
		align-items: center;
		margin-bottom: 8px;
	}
	.chead h3 {
		margin: 0;
	}
	.meter {
		display: grid;
		gap: 8px;
		margin-bottom: 6px;
	}
	.mhead {
		display: flex;
		justify-content: space-between;
		font-size: 13px;
		color: var(--muted);
	}
	.mono.ok {
		color: var(--ok);
	}
	.mono.warn {
		color: var(--warn-text);
	}
	.mono.bad {
		color: var(--bad-text);
	}
	.names {
		margin-top: 8px;
		font-size: 13px;
	}
	.verdict {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 14px;
		margin-bottom: 10px;
	}
	.verdict.ok {
		color: var(--ok);
	}
	.verdict.warn {
		color: var(--warn-text);
	}
	.verdict.bad {
		color: var(--bad-text);
	}
	.checks {
		display: grid;
		gap: 12px;
	}
	.checks li {
		font-size: 13px;
	}
	.ct {
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.ct strong {
		font-weight: 500;
		font-size: 14px;
	}
	[data-st='bad'] .ct {
		color: var(--bad-text);
	}
	[data-st='warn'] .ct {
		color: var(--warn-text);
	}
	[data-st='ok'] .ct {
		color: var(--ok);
	}
	[data-st] .ct strong {
		color: var(--text);
	}
	.checks p {
		margin: 2px 0 0 24px;
	}
	.fix {
		color: var(--text);
	}
	.okd {
		margin-top: 12px;
		font-size: 13px;
		color: var(--muted);
	}
	.okd summary {
		cursor: pointer;
		min-height: var(--ctl-h);
		display: flex;
		align-items: center;
	}
	.okd .checks {
		margin-top: 8px;
	}
</style>
