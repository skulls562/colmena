<script lang="ts">
	import Check from 'phosphor-svelte/lib/Check';
	import Copy from 'phosphor-svelte/lib/Copy';
	import X from 'phosphor-svelte/lib/X';
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import type { McAccess } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ComingSoon from '../ComingSoon.svelte';
	import EmptyState from '../EmptyState.svelte';

	let { inst }: { inst: Instance } = $props();
	let data = $state<McAccess | null>(null);
	let address = $state('');
	let soon = $state(false);
	let error = $state<string | null>(null);
	let busy = $state<string | null>(null);

	async function load() {
		api.mcOverview(inst.id).then((o) => (address = o.address.java)).catch(() => {});
		try {
			data = await api.mcAccess(inst.id);
		} catch (e) {
			const status = (e as { status?: number }).status;
			if (status === 404 || status === 501) soon = true;
			else error = errorMessage(e);
		}
	}
	onMount(() => {
		load();
		const timer = setInterval(() => !soon && document.visibilityState === 'visible' && api.mcAccess(inst.id).then((d) => (data = d)).catch(() => {}), 8000);
		return () => clearInterval(timer);
	});

	async function decide(id: string, allow: boolean) {
		busy = id;
		try {
			data = await api.mcAccessDecide(inst.id, id, allow);
			toast(allow ? t('mc.net.approved') : t('mc.net.denied'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = null;
		}
	}
	async function invite() {
		try {
			data = await api.mcAccessInvite(inst.id);
		} catch (e) {
			toast(errorMessage(e), 'error');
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
</script>

{#if soon}
	<ComingSoon title={t('mc.net.soonTitle')} body={t('mc.net.soonBody')}>
		{#if address}<p class="mono">{address}</p><button class="btn sm" onclick={() => copy(address)}><Copy size={16} />{t('mc.ov.copy')}</button>{/if}
	</ComingSoon>
{:else if error && !data}
	<EmptyState tone="error" title={t('mc.net.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !data}
	<div class="skeleton" style="height:240px"></div>
{:else}
	<div class="net">
		<section class="block" aria-labelledby="n-addr">
			<h3 id="n-addr">{t('mc.net.address')}</h3>
			<div class="addrrow">
				<p class="mono code">{address || '…'}</p>
				{#if address}<button class="btn sm" onclick={() => copy(address)}><Copy size={16} />{t('mc.ov.copy')}</button>{/if}
			</div>
			<p class="hint">{t(`mc.net.mode.${data.mode}.help` as MessageKey)}</p>
			<dl class="kv">
				<div><dt>{t('mc.net.how')}</dt><dd>{t(`mc.net.mode.${data.mode}` as MessageKey)}</dd></div>
				<div>
					<dt>{t('mc.net.tunnel')}</dt>
					<dd>{#if data.tunnel.state === 'on'}<span class="ok">{t('mc.net.tunnelOn')}</span> <span class="mono">{data.tunnel.address}</span>{:else}<span class="dim">{t('mc.net.tunnelSoon')}</span>{/if}</dd>
				</div>
			</dl>
		</section>

		<section class="block" aria-labelledby="n-req">
			<h3 id="n-req">{t('mc.net.requests')}</h3>
			<p class="hint">{t('mc.net.requestsHelp')}</p>
			{#if data.requests.length === 0}
				<p class="muted small">{t('mc.net.noRequests')}</p>
			{:else}
				<ul class="rows" aria-live="polite">
					{#each data.requests as r (r.id)}
						<li class="row">
							<div class="who">
								<strong>{r.name}</strong>
								<span class="dim small"><span class="mono">{r.ip}</span> · {relativeTime(r.at)}{r.attempts > 1 ? ` · ${t('mc.net.attempts', { n: r.attempts })}` : ''}</span>
							</div>
							<div class="rt">
								<button class="btn sm" disabled={!can.operate || busy === r.id} onclick={() => decide(r.id, false)}><X size={14} />{t('mc.net.deny')}</button>
								<button class="btn sm primary" disabled={!can.operate || busy === r.id} onclick={() => decide(r.id, true)}><Check size={14} weight="bold" />{t('mc.net.approve')}</button>
							</div>
						</li>
					{/each}
				</ul>
			{/if}
		</section>

		<section class="block" aria-labelledby="n-inv">
			<h3 id="n-inv">{t('mc.net.invite')}</h3>
			<p class="hint">{t('mc.net.inviteHelp')}</p>
			{#if data.invite_code}
				<div class="addrrow"><p class="mono code">{data.invite_code}</p><button class="btn sm" onclick={() => copy(data!.invite_code!)}><Copy size={16} />{t('mc.ov.copy')}</button></div>
			{/if}
			<button class="btn" disabled={!can.operate} onclick={invite}>{data.invite_code ? t('mc.net.newCode') : t('mc.net.makeCode')}</button>
		</section>

		<section class="block" aria-labelledby="n-ok">
			<h3 id="n-ok">{t('mc.net.allowed')}</h3>
			<ul class="rows">
				{#each data.allowed as a (a.name)}
					<li class="row"><div class="who"><strong>{a.name}</strong><span class="dim small"><span class="mono">{a.ip}</span> · {t('mc.net.since', { when: relativeTime(a.since) })}</span></div></li>
				{/each}
			</ul>
		</section>
	</div>
{/if}

<style>
	.net {
		display: grid;
		gap: 32px;
		max-width: 760px;
	}
	.block {
		display: grid;
		gap: 10px;
		justify-items: start;
	}
	h3 {
		font-size: 15px;
	}
	.addrrow {
		display: flex;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.code {
		font-size: 20px;
		margin: 0;
		overflow-wrap: anywhere;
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
	}
	.ok {
		color: var(--ok);
	}
	.small {
		font-size: 13px;
	}
	.rows {
		width: 100%;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.row {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		padding: 10px 14px;
		border-bottom: 1px solid var(--rule);
		min-height: 56px;
		flex-wrap: wrap;
	}
	.row:last-child {
		border-bottom: 0;
	}
	.who {
		display: grid;
		gap: 2px;
	}
	.who strong {
		font-weight: 500;
	}
	.rt {
		display: flex;
		gap: 6px;
	}
</style>
