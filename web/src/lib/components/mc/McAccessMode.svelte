<script lang="ts">
	import Help from '../Help.svelte';
	import ArrowClockwise from 'phosphor-svelte/lib/ArrowClockwise';
	import Door from 'phosphor-svelte/lib/Door';
	import Globe from 'phosphor-svelte/lib/Globe';
	import ListChecks from 'phosphor-svelte/lib/ListChecks';
	import type { Component } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, tAccessWarning, type MessageKey } from '#lib/i18n/index.ts';
	import { ACCESS_MODES, hasOfflineWarning, modeChanges } from '#lib/minecraft/access.ts';
	import type { McAccess, McAccessMode } from '#lib/minecraft/types.ts';
	import { can, errorMessage, runAction, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from '../ConfirmDialog.svelte';
		import ShortNote from '../ShortNote.svelte';

	let { inst, access, onaccess }: { inst: Instance; access: McAccess; onaccess: (a: McAccess) => void } = $props();

	const ICONS: Record<McAccessMode, Component> = { open: Globe, whitelist: ListChecks, gate: Door };
	let target = $state<McAccessMode | null>(null);
	let confirmOpen = $state(false);
	let restarting = $state(false);
	let savingIp = $state(false);
	let savingWake = $state(false);

	const running = $derived(inst.state === 'running');
	const modeName = (m: McAccessMode) => t(`mc.net.mode.${m}` as MessageKey);
	/** Lo que pasa al elegir ese modo, en frases cortas. */
	const consequences = $derived.by(() => {
		if (!target) return [];
		const c = modeChanges(access.mode, target);
		const lines: MessageKey[] = [`mc.net.chg.${target}` as MessageKey];
		if (c.offWhitelist) lines.push('mc.net.chg.offWhitelist');
		if (c.leavesGate) lines.push('mc.net.chg.leaveGate');
		lines.push(running ? 'mc.net.chg.restartRunning' : 'mc.net.chg.restartStopped');
		return lines;
	});

	function choose(m: McAccessMode) {
		if (m === access.mode || !can.owns(inst)) return;
		target = m;
		confirmOpen = true;
	}
	async function apply() {
		if (!target) return;
		try {
			onaccess(await api.mcAccessMode(inst.id, target));
			toast(t('mc.net.modeSet'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	async function setRealIp(box: HTMLInputElement) {
		savingIp = true;
		try {
			onaccess(await api.mcAccessMode(inst.id, 'gate', box.checked));
			toast(t('mc.net.realIpSaved'));
		} catch (e) {
			box.checked = access.real_ip;
			toast(errorMessage(e), 'error');
		} finally {
			savingIp = false;
		}
	}
	async function setWake(on: boolean, idle?: number, undo?: () => void) {
		savingWake = true;
		try {
			onaccess(await api.mcWake(inst.id, on, idle));
			toast(t('mc.net.wakeSaved'));
		} catch (e) {
			undo?.();
			toast(errorMessage(e), 'error');
		} finally {
			savingWake = false;
		}
	}
	async function restart() {
		restarting = true;
		try {
			if (await runAction(inst.id, 'restart')) toast(t('mc.net.restartAsked'));
		} finally {
			restarting = false;
		}
	}
</script>

<section class="block" aria-labelledby="n-mode">
	<div class="head">
		<div class="shead"><h3 id="n-mode">{t('mc.net.modeH')}</h3><Help topic={t('mc.net.modeH')} text={t('mc.net.modeHelp')} /></div>
	</div>

	<div class="modes" role="group" aria-labelledby="n-mode">
		{#each ACCESS_MODES as m (m)}
			{@const Icon = ICONS[m]}
			<button class="mode" class:on={access.mode === m} aria-pressed={access.mode === m} disabled={!can.owns(inst) && access.mode !== m} aria-disabled={!can.owns(inst) ? 'true' : undefined} onclick={() => choose(m)}>
				<span class="ic"><Icon size={20} /></span>
				<span class="tx">
					<strong>{modeName(m)}</strong>
					<span class="dim">{t(`mc.net.mode.${m}.help` as MessageKey)}</span>
				</span>
			</button>
		{/each}
	</div>
	{#if !can.owns(inst)}<p class="hint">{t('mc.net.onlyAdmin')}</p>{/if}

	{#if access.mode === 'gate' && access.real_ip_supported}
		<div class="realip">
			<div>
				<div class="shead"><p id="n-realip">{t('mc.net.realIp')}</p><Help topic={t('mc.net.realIp')} text={t('mc.net.realIpHelp')} /></div>
				{#if access.real_ip}<p class="hint">{t('mc.net.realIpRisk')}</p>{/if}
			</div>
			<label class="check">
				<input type="checkbox" role="switch" checked={access.real_ip} disabled={!can.owns(inst) || savingIp} aria-labelledby="n-realip" onchange={(e) => setRealIp(e.currentTarget)} />
				<span>{access.real_ip ? t('mc.net.realIpOn') : t('mc.net.realIpOff')}</span>
			</label>
		</div>
	{/if}

	<div class="realip">
		<div>
			<div class="shead"><p id="n-wake">{t('mc.net.wake')}</p><Help topic={t('mc.net.wake')} text={t('mc.net.wakeHelp')} /></div>
		</div>
		<label class="check">
			<input type="checkbox" role="switch" checked={access.wake?.on} disabled={!can.owns(inst) || savingWake} aria-labelledby="n-wake" onchange={(e) => { const box = e.currentTarget; setWake(box.checked, undefined, () => (box.checked = !box.checked)); }} />
			<span>{access.wake?.on ? t('mc.net.realIpOn') : t('mc.net.realIpOff')}</span>
		</label>
		{#if access.wake?.on}
			<label class="check">
				<span>{t('mc.net.wakeIdle')}</span>
				<input type="number" class="idle" min="0" max="1440" value={access.wake.idle_minutes} disabled={!can.owns(inst) || savingWake} onchange={(e) => { const box = e.currentTarget; setWake(true, Math.floor(Number(box.value) || 0), () => (box.value = String(access.wake?.idle_minutes))); }} />
			</label>
		{/if}
	</div>

	<dl class="stats">
		<div><dt>{t('mc.net.stat.inside')}</dt><dd class="mono">{access.inside}</dd></div>
		<div><dt>{t('mc.net.stat.allowed')}</dt><dd class="mono">{access.allowed}</dd></div>
		<div><dt>{t('mc.net.stat.waiting')}</dt><dd class="mono">{access.pending}</dd></div>
	</dl>

	{#if access.restart_required}
		<div class="note warn restart" role="status">
			<span>{t('mc.net.restartNeeded')}</span>
			{#if running && can.act(inst, 'power')}<button class="btn sm" disabled={restarting} onclick={restart}><ArrowClockwise size={16} />{t('mc.net.restartNow')}</button>{/if}
		</div>
	{/if}
	{#if access.offline_mode && !hasOfflineWarning(access.warnings)}<p class="note warn">{t('mc.net.offlineWarn')}</p>{/if}
	{#each access.warnings as w, i (w)}<ShortNote text={tAccessWarning(w, access.warning_codes?.[i])} />{/each}
</section>

<ConfirmDialog
	bind:open={confirmOpen}
	title={t('mc.net.confirmMode', { mode: target ? modeName(target) : '' })}
	body={consequences.map((k) => t(k)).join(' ')}
	confirmLabel={t('mc.net.confirmModeGo')}
	onconfirm={apply}
/>

<style>
	.block {
		display: grid;
		gap: 14px;
	}
	.head {
		display: grid;
		gap: 4px;
	}
	.modes {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 10px;
	}
	.mode {
		display: flex;
		gap: 12px;
		align-items: flex-start;
		text-align: left;
		padding: 14px;
		min-height: 44px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
		color: var(--muted);
		cursor: pointer;
		transition:
			border-color var(--t),
			background var(--t),
			color var(--t);
	}
	.mode:hover:not(:disabled) {
		border-color: var(--edge-hover);
		color: var(--text);
	}
	.mode.on {
		background: var(--card);
		border-color: var(--edge);
		color: var(--text);
		box-shadow: inset 0 2px 0 var(--accent);
	}
	.mode:disabled:not(.on) {
		opacity: 0.55;
		cursor: not-allowed;
	}
	.ic {
		display: grid;
		place-items: center;
		width: 36px;
		height: 36px;
		flex: none;
		border-radius: var(--r-ctl);
		background: var(--control);
		color: var(--muted);
	}
	.mode.on .ic {
		color: var(--accent-text);
	}
	.tx {
		display: grid;
		gap: 4px;
		min-width: 0;
		font-size: 13px;
		line-height: 1.45;
	}
	.tx strong {
		font-size: 14px;
		font-weight: 500;
		color: var(--text);
	}
	.realip {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 12px 24px;
		flex-wrap: wrap;
	}
	.realip > div {
		display: grid;
		gap: 4px;
		flex: 1 1 280px;
	}
	.realip p {
		margin: 0;
	}
	.idle {
		width: 6em;
	}
	.stats {
		display: flex;
		gap: 0;
		margin: 0;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.stats > div {
		flex: 1;
		display: grid;
		gap: 2px;
		padding: 10px 14px;
		border-right: 1px solid var(--rule);
	}
	.stats > div:last-child {
		border-right: 0;
	}
	dt {
		font-size: 12px;
		color: var(--dim);
	}
	dd {
		margin: 0;
		font-size: 18px;
	}
	.restart {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		flex-wrap: wrap;
	}
	@media (max-width: 700px) {
		.modes {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.mode {
			transition: none;
		}
	}
</style>
