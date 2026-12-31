<script lang="ts">
	import Archive from 'phosphor-svelte/lib/Archive';
	import ArrowClockwise from 'phosphor-svelte/lib/ArrowClockwise';
	import CheckCircle from 'phosphor-svelte/lib/CheckCircle';
	import Copy from 'phosphor-svelte/lib/Copy';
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
	import { formatBytes, relativeTime } from '#lib/format.ts';
	import { t, tCheck, tInstanceError, type MessageKey } from '#lib/i18n/index.ts';
	import type { McOverview, McPreflightItem } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import EmptyState from '../EmptyState.svelte';
	import Help from '../Help.svelte';
	import Meters from '../Meters.svelte';
	import QrCode from '../QrCode.svelte';
	import IncidentsPanel from './IncidentsPanel.svelte';
	import McInviteCard from './McInviteCard.svelte';
	import McPerformance from './McPerformance.svelte';

	let { inst }: { inst: Instance } = $props();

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

	let restartError = $state<string | null>(null);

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
			.then((r) => {
				setRestartOp(inst.id, r.operation);
				restartError = null;
			})
			.catch((e) => (restartError = errorMessage(e)));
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
	const tps = $derived(ov?.health.tps);
	const tpsTone = $derived(tps === undefined ? '' : tps >= 18 ? 'ok' : tps >= 15 ? 'warn' : 'bad');
	const worst = $derived((checks ?? []).some((c) => c.state === 'bad') ? 'bad' : (checks ?? []).some((c) => c.state === 'warn') ? 'warn' : 'ok');
	const problems = $derived((checks ?? []).filter((c) => c.state !== 'ok'));
	const okChecks = $derived((checks ?? []).filter((c) => c.state === 'ok'));
</script>

{#if error && !ov}
	<EmptyState tone="error" title={t('mc.ov.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else}
	<div class="ov">
		<!-- El estado y los botones viven arriba, en la cabecera: aquí no se repiten. Primero, lo que pide atención. -->
		<div class="top">
			<!-- Caído: la explicación y sus arreglos van aquí arriba, no escondidos en la tarjeta de salud. -->
			{#if inst.state === 'crashed'}
				<section aria-label={t('mc.ov.alerts')}>
					<IncidentsPanel {inst} variant="card" emptyText={tInstanceError(inst) || t('detail.exitCode', { n: inst.exit_code ?? 0 })} />
				</section>
			{/if}

			{#if restartError}<p class="note bad" role="alert">{t('mc.fail.restart')} {restartError} <button class="btn sm" onclick={load}>{t('common.retry')}</button></p>{/if}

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
					{#if opCancelable && can.act(inst, 'power')}
						<button class="btn sm" disabled={cancelingRestart} onclick={cancelOp}>{t('mc.rs.cancel')}</button>
					{/if}
				</section>
			{/if}

			{#if waiting > 0}
				<section class="wait" role="status" aria-label={t('mc.net.reqH')}>
					<UserPlus size={20} />
					<p>{t('mc.net.banner', { n: waiting })}</p>
					<a class="btn sm" href="?tab=jugadores" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.net.review')}</a>
				</section>
			{/if}
		</div>

		<div class="main">
			<section class="box" data-tone="accent" aria-labelledby="addr-h">
				<div class="shead">
					<h3 id="addr-h">{t('mc.ov.address')}</h3>
					{#if main}<Help topic={t('mc.ov.address')} text={main.k === 'local' ? t('mc.ov.addressHelp') : `${t('mc.ov.addr.paste')} ${t(`mc.ov.addr.${main.k}Help` as MessageKey)}`} />{/if}
				</div>
				{#if main}
					<div class="addr">
						<div class="addrtxt">
							<span class="label">{t(`mc.ov.addr.${main.k}` as MessageKey)}</span>
							<p class="mono code">{main.v}</p>
							{#if inst.state === 'stopped' || inst.state === 'crashed'}<p class="hint">{t('mc.ov.addr.off')}</p>{/if}
							<div class="addrbtns">
								<button class="btn sm primary" onclick={() => copy(main.v)}><Copy size={16} />{t('mc.ov.copy')}</button>
								{#if can.sees(inst, 'players')}
									<button class="btn sm" onclick={copyInvite}><Copy size={16} />{t('invite.copy')}</button>
									<button class="btn sm ghost" onclick={() => (inviteOpen = true)}><UserPlus size={16} />{t('mc.ic.open')}</button>
								{/if}
							</div>
						</div>
						<div class="qr" title={t('mc.ov.qrHelp')}><QrCode value={main.v} label={t('mc.ov.qr')} /></div>
					</div>
					{#each shared.slice(1) as o (o.k)}
						<div class="outside">
							<span class="label">{t(`mc.ov.addr.${o.k}` as MessageKey)}</span>
							<span class="mono">{o.v}</span>
							<button class="btn sm icon ghost" aria-label="{t('mc.ov.copy')}: {o.v}" onclick={() => copy(o.v)}><Copy size={16} /></button>
							{#if o.k !== 'local'}<Help topic={t(`mc.ov.addr.${o.k}` as MessageKey)} text={t(`mc.ov.addr.${o.k}Help` as MessageKey)} />{/if}
						</div>
					{/each}
					{#if main.k === 'local' && can.sees(inst, 'players')}<p class="hint"><a href="?tab=red" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.ov.addr.none')}</a></p>{/if}
				{:else}
					<div class="skeleton" style="height:96px"></div>
				{/if}
			</section>

			<section class="box" data-tone="blue" aria-labelledby="pl-h">
				<div class="shead">
					<h3 id="pl-h">{t('field.players')}</h3>
					<strong class="mono count">{running ? inst.players : 0}{inst.players_max ? ` / ${inst.players_max}` : ''}</strong>
					{#if can.sees(inst, 'players')}<a class="end more-link" href="?tab=jugadores" data-sveltekit-replacestate data-sveltekit-noscroll>{t('mc.ov.managePlayers')}</a>{/if}
				</div>
				{#if running && inst.player_names.length}
					<ul class="names">{#each inst.player_names as n (n)}<li>{n}</li>{/each}</ul>
				{/if}
				<McAskSwitch {inst} />
			</section>

			<nav class="more" aria-label={t('mc.ov.shortcuts')}>
				{#if can.sees(inst, 'backups')}
					<button class="tile" disabled={backingUp || !can.act(inst, 'backups')} onclick={backup}>
						<span class="ico" data-tone="blue"><Archive size={22} /></span><strong>{t('mc.ov.backupNow')}</strong><small>{ov?.last_backup_at ? t('mc.ov.lastBackup', { when: relativeTime(ov.last_backup_at) }) : t('mc.ov.noBackup')}</small>
					</button>
				{/if}
				{#if can.sees(inst, 'players')}
				<a class="tile" href="?tab=red" data-sveltekit-replacestate data-sveltekit-noscroll>
					<span class="ico" data-tone="accent"><UserPlus size={22} /></span><strong>{t('mc.ov.invite')}</strong>
				</a>
				<button class="tile" onclick={() => (playitOpen = true)}>
					<span class="ico" data-tone="red"><Broadcast size={22} /></span><strong>{t('playit.home')}</strong>
				</button>
				{/if}
				{#if can.sees(inst, 'files')}
					<a class="tile" href="?tab=ajustes&modo=decorar" data-sveltekit-replacestate data-sveltekit-noscroll>
						<span class="ico" data-tone="amber"><PaintBrush size={22} /></span><strong>{t('decor.open')}</strong>
					</a>
				{/if}
			</nav>
		</div>

		<div class="side">
			<Meters instance={inst} compact noPlayers>
				<div class="perf">
					<!-- El servidor real aún no manda TPS ni MSPT: sin dato no se enseña (un guion parecería un valor). -->
					{#if tps !== undefined}<span class="dim">TPS <b class="mono {tpsTone}">{tps.toFixed(1)}</b></span>{/if}
					{#if ov?.health.mspt !== undefined}<span class="dim">MSPT <b class="mono">{ov.health.mspt.toFixed(0)} ms</b></span>{/if}
					<button class="btn sm ghost end" onclick={() => (perfOpen = true)}>{t('mc.pf.open')}</button>
				</div>
			</Meters>

			<section class="box" data-tone={worst === 'bad' ? 'red' : worst === 'warn' ? 'amber' : 'green'} aria-labelledby="pf-h">
				<div class="shead">
					<h3 id="pf-h">{t('mc.ov.health')}</h3>
					<button class="btn sm ghost end" disabled={rechecking} onclick={recheck}>{rechecking ? t('mc.ov.rechecking') : t('mc.ov.recheck')}</button>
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
								<div class="ct">
									{#if c.state === 'bad'}<XCircle size={16} weight="fill" />{:else}<WarningCircle size={16} weight="fill" />{/if}<strong>{ct.title}</strong>
									<Help topic={ct.title}><p>{ct.detail}</p>{#if ct.fix}<p>{t('mc.ov.fix')} {ct.fix}</p>{/if}</Help>
								</div>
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
				{#if inst.state !== 'crashed'}
					<IncidentsPanel {inst} variant="card" limit={1} />
				{/if}
			</section>
		</div>

		<div class="foot">
			{#if can.sees(inst, 'console') || can.sees(inst, 'files')}
				<details class="fold">
					<summary><h3>{t('rules.title')}</h3></summary>
					<McRules {inst} bare />
				</details>
			{/if}

			<details class="fold">
				<summary><h3>{t('mc.ov.world')}</h3></summary>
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
			</details>
		</div>
	</div>
	<McInviteCard bind:open={inviteOpen} {inst} />
	<Dialog bind:open={playitOpen} label={t('playit.home')}>
		<div class="playbox">
			<h2>{t('playit.home')}</h2>
			<p>{t('playit.homeSub')}</p>
			{#if can.owns(inst)}<PlayitCard id={inst.id} port={inst.port ?? 25565} />{/if}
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
		border: 1px solid var(--c-blue);
		border-radius: var(--r-card);
		background: color-mix(in srgb, var(--c-blue) 14%, transparent);
		flex-wrap: wrap;
	}
	.wait :global(svg) {
		color: var(--text);
		flex: none;
	}
	.wait p {
		flex: 1 1 200px;
		font-size: 14px;
	}
	.ov {
		display: grid;
		grid-template-columns: minmax(0, 1.3fr) minmax(300px, 1fr);
		grid-template-areas: 'top top' 'main side' 'foot foot';
		gap: 16px;
		align-items: start;
		max-width: 1200px;
	}
	@media (max-width: 1180px) {
		.ov {
			grid-template-columns: minmax(0, 1fr);
			grid-template-areas: 'top' 'main' 'side' 'foot';
		}
	}
	.top {
		grid-area: top;
	}
	.main {
		grid-area: main;
	}
	.side {
		grid-area: side;
	}
	.foot {
		grid-area: foot;
	}
	.top,
	.main,
	.side,
	.foot {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 16px;
	}
	.top:not(:has(*)) {
		display: none;
	}
	.box,
	.fold {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-content: start;
		gap: 12px;
		padding: 16px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
	}
	/* Cada tarjeta lleva su color arriba; la de salud, el de su estado. */
		[data-tone='green'] {
			--tone: var(--c-green);
		}
		[data-tone='accent'] {
			--tone: var(--accent);
		}
		[data-tone='blue'] {
			--tone: var(--c-blue);
		}
		[data-tone='red'] {
			--tone: var(--c-red);
		}
		[data-tone='amber'] {
			--tone: var(--c-amber);
		}
		.box[data-tone] {
			border-top: 3px solid var(--tone);
		}
		.ico {
			display: grid;
			place-items: center;
			width: 36px;
			height: 36px;
			border-radius: var(--r-ctl);
			background: var(--tone);
			color: #fff;
			box-shadow: var(--bevel);
		}
		.ico[data-tone='accent'] {
			background: var(--accent-fill);
			color: var(--on-accent);
		}
		.fold {
			display: block;
		padding: 0 16px;
	}
	.fold summary {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 48px;
		cursor: pointer;
	}
	.fold summary::after {
		content: '+';
		margin-left: auto;
		color: var(--muted);
		font-size: 18px;
	}
	.fold[open] summary::after {
		content: '−';
	}
	.fold[open] {
		padding-bottom: 14px;
	}
	h3 {
		font-size: 19px;
		margin: 0;
	}
	.addr {
		display: flex;
		justify-content: space-between;
		gap: 16px;
		align-items: flex-start;
	}
	.addrtxt {
		display: grid;
		gap: 4px;
		min-width: 0;
	}
	.label {
		font-size: 13px;
		color: var(--muted);
	}
	.code {
		font-size: 22px;
		letter-spacing: -0.01em;
		overflow-wrap: anywhere;
	}
	.addrbtns {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		margin-top: 8px;
	}
	.outside {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 10px;
		padding-top: 10px;
		border-top: 1px solid var(--rule);
		font-size: 14px;
		overflow-wrap: anywhere;
	}
	.qr {
		flex: none;
		width: 96px;
	}
	.qr :global(.qr) {
		width: 96px;
	}
	@media (max-width: 480px) {
		.qr {
			display: none;
		}
	}
	.count {
		font-size: 16px;
	}
	.more-link {
		font-size: 13px;
	}
	.names {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.names li {
		padding: 2px 8px;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		background: var(--well);
		font-size: 13px;
		overflow-wrap: anywhere;
	}
	.more {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 8px;
	}
	.tile {
		display: grid;
		justify-items: center;
		align-content: center;
		gap: 4px;
		min-height: 96px;
		padding: 10px 8px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
		color: var(--text);
		text-align: center;
		cursor: pointer;
		transition: background var(--t);
	}
	.tile:hover:not(:disabled) {
		background: var(--well);
		text-decoration: none;
	}
	.tile:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}
	.tile strong {
		font-weight: 500;
		font-size: 13px;
	}
	.tile small {
		color: var(--dim);
		font-size: 12px;
	}
	.perf {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 14px;
		font-size: 13px;
	}
	.perf .end {
		margin-left: auto;
	}
	.perf b {
		font-weight: 600;
		color: var(--text);
	}
	dl {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0 28px;
		margin: 0;
	}
	@media (max-width: 560px) {
		dl {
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
	.mono.ok {
			color: var(--ok-text);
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
			color: var(--ok-text);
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
