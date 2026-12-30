<script lang="ts">
	import Help from '../Help.svelte';
	import ArrowSquareOut from 'phosphor-svelte/lib/ArrowSquareOut';
	import CaretRight from 'phosphor-svelte/lib/CaretRight';
	import Copy from 'phosphor-svelte/lib/Copy';
	import { onDestroy } from 'svelte';
	import { api } from '#lib/api.ts';
	import { formatBytes, relativeTime } from '#lib/format.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { latencyText, pairCodeLooksValid, suggestTunnelName, tunnelNameError } from '#lib/minecraft/access.ts';
	import type { McAccess, McTunnel } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from '../ConfirmDialog.svelte';

	let { inst, access, onaccess }: { inst: Instance; access: McAccess; onaccess: (a: McAccess) => void } = $props();

	const DOCS = 'https://github.com/skulls562/colmena/blob/main/docs/RELAY.md';

	let open = $state(false);
	let tun = $state<McTunnel | null>(null);
	let loadError = $state<string | null>(null);
	let code = $state('');
	let codeError = $state<string | null>(null);
	let pairing = $state(false);
	let name = $state('');
	let nameError = $state<string | null>(null);
	let busy = $state(false);
	let unpairOpen = $state(false);
	let timer: ReturnType<typeof setInterval> | undefined;

	/** El relay es de todo el equipo; publicar en él, de cada servidor. */
	const manages = $derived(can.machine && can.owns(inst));
	const paired = $derived(!!tun && tun.phase !== 'off');
	const pub = $derived(access.tunnel);

	async function load() {
		try {
			tun = await api.mcTunnel();
			loadError = null;
		} catch (e) {
			loadError = errorMessage(e);
		}
	}
	function ontoggle(e: Event) {
		open = (e.currentTarget as HTMLDetailsElement).open;
		clearInterval(timer);
		if (!open || !manages) return;
		load();
		name = pub.name || suggestTunnelName(inst.name);
		timer = setInterval(() => document.visibilityState === 'visible' && load(), 6000);
	}
	onDestroy(() => clearInterval(timer));

	async function pair(e: SubmitEvent) {
		e.preventDefault();
		codeError = null;
		const c = code.trim();
		if (!pairCodeLooksValid(c)) {
			codeError = t('mc.net.rl.badCode');
			return;
		}
		pairing = true;
		try {
			tun = await api.mcTunnelPair(c);
			code = '';
			toast(t('mc.net.rl.paired'));
		} catch (err) {
			const f = err as { field?: string };
			if (f.field === 'code') codeError = errorMessage(err);
			else toast(errorMessage(err), 'error');
		} finally {
			pairing = false;
		}
	}
	async function pause() {
		if (!tun) return;
		const next = tun.phase !== 'paused';
		try {
			tun = await api.mcTunnelPause(next);
			toast(t(next ? 'mc.net.rl.paused' : 'mc.net.rl.resumed'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	async function unpair() {
		try {
			await api.mcTunnelUnpair();
			toast(t('mc.net.rl.unpaired'));
			await load();
			onaccess(await api.mcAccess(inst.id));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	}
	async function publish(enabled: boolean) {
		nameError = null;
		if (enabled) {
			const bad = tunnelNameError(name);
			if (bad) {
				nameError = t(`mc.net.rl.name${bad === 'short' ? 'Short' : bad === 'long' ? 'Long' : 'Chars'}` as MessageKey);
				return;
			}
		}
		busy = true;
		try {
			const p = await api.mcTunnelPublish(inst.id, { enabled, ...(enabled ? { name: name.trim() } : {}) });
			onaccess({ ...access, tunnel: p });
			toast(t(enabled ? 'mc.net.rl.published' : 'mc.net.rl.unpublished'));
		} catch (e) {
			if ((e as { field?: string }).field === 'name' || (e as { status?: number }).status === 409) nameError = errorMessage(e);
			else toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast(t('mc.net.copyDone'));
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
</script>

<details class="relay" {open} {ontoggle}>
	<summary>
		<CaretRight size={16} class="car" />
		<span class="ttl">{t('mc.net.rl.h')}</span>
		<span class="opt">{t('mc.net.rl.opt')}</span>
	</summary>

	<div class="body">
		<div class="shead"><span>{t('mc.net.rl.short')}</span><Help topic={t('mc.net.rl.short')} text={t('mc.net.rl.honest')} /></div>
		<a class="btn sm ext" href={DOCS} target="_blank" rel="noopener noreferrer">{t('mc.net.rl.docs')}<ArrowSquareOut size={14} /></a>

		{#if !manages}
			<p class="hint">{t('mc.net.rl.adminOnly')}</p>
		{:else if loadError && !tun}
			<p class="err" role="alert">{t('mc.net.rl.err')} {loadError}</p>
			<button class="btn sm" onclick={load}>{t('common.retry')}</button>
		{:else if !tun}
			<div class="skeleton" style="height:96px"></div>
		{:else if !paired}
			<form class="pair" onsubmit={pair}>
				<div class="field">
					<label for="rl-code">{t('mc.net.rl.codeL')}</label>
					<input id="rl-code" class="input mono" bind:value={code} placeholder={t('mc.net.rl.codePh')} autocomplete="off" spellcheck="false" aria-invalid={codeError ? 'true' : undefined} aria-describedby={codeError ? 'rl-code-e' : 'rl-code-h'} oninput={() => (codeError = null)} />
					<p class="hint" id="rl-code-h">{t('mc.net.rl.codeHelp')}</p>
					{#if codeError}<p class="err" id="rl-code-e" role="alert">{codeError}</p>{/if}
				</div>
				<button class="btn primary" type="submit" disabled={pairing || !code.trim()}>{t('mc.net.rl.pair')}</button>
				{#if pairing}<p class="hint" role="status">{t('mc.net.rl.pairing')}</p>{/if}
			</form>
		{:else}
			<dl class="kv">
				<div><dt>{t('mc.net.rl.kvState')}</dt><dd><span class:ok={tun.phase === 'connected'}>{t(`mc.net.rl.phase.${tun.phase}` as MessageKey)}</span></dd></div>
				<div><dt>{t('mc.net.rl.kvRelay')}</dt><dd class="mono">{tun.relay}</dd></div>
				<div><dt>{t('mc.net.rl.kvDomain')}</dt><dd class="mono">{tun.domain}</dd></div>
				<div><dt>{t('mc.net.rl.kvAccount')}</dt><dd class="mono">{tun.account}</dd></div>
				<div><dt>{t('mc.net.rl.kvMax')}</dt><dd class="mono">{tun.max_tunnels}</dd></div>
				{#if tun.since}<div><dt>{t('mc.net.rl.kvSince')}</dt><dd>{relativeTime(tun.since)}</dd></div>{/if}
				<div><dt>{t('mc.net.rl.kvLatency')}</dt><dd class="mono">{latencyText(tun.latency_ms)}</dd></div>
				<div><dt>{t('mc.net.rl.kvPlayers')}</dt><dd class="mono">{tun.players}</dd></div>
				<div><dt>{t('mc.net.rl.kvTraffic')}</dt><dd class="mono">{formatBytes(tun.bytes_in)} / {formatBytes(tun.bytes_out)}</dd></div>
			</dl>
			{#if tun.error}<p class="note bad" role="alert">{tun.error}</p>{/if}
			<div class="btns">
				<button class="btn sm" onclick={pause}>{tun.phase === 'paused' ? t('mc.net.rl.resume') : t('mc.net.rl.pause')}</button>
				<button class="btn sm danger" onclick={() => (unpairOpen = true)}>{t('mc.net.rl.unpair')}</button>
			</div>

			<div class="pub">
				<h4>{t('mc.net.rl.pubH')}</h4>
				{#if access.mode === 'open'}<p class="note warn">{t('mc.net.rl.pubOpenMode')}</p>{/if}
				<div class="field">
					<label for="rl-name">{t('mc.net.rl.pubName')}</label>
					<div class="nameRow">
						<input id="rl-name" class="input mono" bind:value={name} maxlength="40" autocomplete="off" autocapitalize="off" spellcheck="false" disabled={pub.enabled} aria-invalid={nameError ? 'true' : undefined} aria-describedby={nameError ? 'rl-name-e' : 'rl-name-h'} oninput={() => (nameError = null)} />
						<span class="dim sfx mono">.{tun.domain}</span>
					</div>
					<p class="hint" id="rl-name-h">{t('mc.net.rl.pubHelp', { domain: tun.domain })}</p>
					{#if nameError}<p class="err" id="rl-name-e" role="alert">{nameError}</p>{/if}
				</div>
				{#if pub.enabled}
					<button class="btn" disabled={busy} onclick={() => publish(false)}>{t('mc.net.rl.pubOff')}</button>
				{:else}
					<button class="btn primary" disabled={busy} onclick={() => publish(true)}>{t('mc.net.rl.pubOn')}</button>
				{/if}
				{#if pub.enabled && pub.address}
					<div class="addr">
						<span class="lbl">{t('mc.net.rl.pubAddr')}</span>
						<div class="addrrow"><span class="mono big" dir="ltr">{pub.address}</span><button class="btn sm" onclick={() => copy(pub.address!)}><Copy size={16} />{t('mc.ov.copy')}</button></div>
						{#if !pub.open}<p class="note warn">{pub.error || t('mc.net.rl.pubClosed')}</p>{/if}
					</div>
				{/if}
			</div>
		{/if}
	</div>
</details>

<ConfirmDialog bind:open={unpairOpen} title={t('mc.net.rl.unpairTitle')} body={t('mc.net.rl.unpairBody')} confirmLabel={t('mc.net.rl.unpair')} onconfirm={unpair} />

<style>
	.relay {
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
	}
	summary {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 52px;
		padding: 0 16px;
		cursor: pointer;
		list-style: none;
		border-radius: var(--r-card);
	}
	summary::-webkit-details-marker {
		display: none;
	}
	summary :global(.car) {
		color: var(--dim);
		transition: transform var(--t);
	}
	.relay[open] summary :global(.car) {
		transform: rotate(90deg);
	}
	.ttl {
		font-size: 14px;
		font-weight: 500;
	}
	.opt {
		margin-left: auto;
		font-size: 12px;
		color: var(--dim);
	}
	.body {
		display: grid;
		gap: 14px;
		padding: 4px 16px 18px;
		justify-items: start;
	}
	.body > * {
		max-width: 100%;
	}
	.ext {
		text-decoration: none;
	}
	.pair {
		display: grid;
		gap: 12px;
		width: min(100%, 460px);
		justify-items: start;
	}
	.pair .field {
		width: 100%;
	}
	.kv {
		margin: 0;
		display: grid;
		width: 100%;
		border-top: 1px solid var(--rule);
	}
	.kv > div {
		display: flex;
		justify-content: space-between;
		gap: 16px;
		padding: 9px 0;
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
	.ok {
		color: var(--ok);
	}
	.btns {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
	}
	.pub {
		display: grid;
		gap: 12px;
		width: 100%;
		padding-top: 14px;
		border-top: 1px solid var(--rule);
		justify-items: start;
	}
	h4 {
		margin: 0;
		font-size: 14px;
		font-weight: 500;
	}
	.pub .field {
		width: min(100%, 460px);
	}
	.nameRow {
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.nameRow .input {
		flex: 1 1 120px;
		min-width: 0;
	}
	.sfx {
		font-size: 13px;
		overflow-wrap: anywhere;
	}
	.lbl {
		font-size: 13px;
		color: var(--muted);
	}
	.addr {
		display: grid;
		gap: 6px;
		width: 100%;
	}
	.addrrow {
		display: flex;
		gap: 12px;
		align-items: center;
		flex-wrap: wrap;
	}
	.big {
		font-size: 16px;
		overflow-wrap: anywhere;
	}
	@media (prefers-reduced-motion: reduce) {
		summary :global(.car) {
			transition: none;
		}
	}
</style>
