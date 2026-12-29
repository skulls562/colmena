<script lang="ts">
	import CaretRight from 'phosphor-svelte/lib/CaretRight';
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { cleanAddr, cleanName, durationText } from '#lib/minecraft/access.ts';
	import type { AccessAllowed, AccessList, AccessSession } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from '../ConfirmDialog.svelte';

	let { inst, list, sessions, reload }: { inst: Instance; list: AccessList; sessions: AccessSession[]; reload: () => void } = $props();

	const SESSIONS_SHOWN = 6;
	let moreSessions = $state(false);
	let target = $state<AccessAllowed | null>(null);
	let confirmOpen = $state(false);

	const shownSessions = $derived(moreSessions ? sessions : sessions.slice(0, SESSIONS_SHOWN));

	async function revoke() {
		if (!target) return;
		try {
			await api.mcAccessRevoke(inst.id, target.name);
			toast(t('mc.net.revoked'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
		reload();
	}
	async function forgive(name: string) {
		try {
			await api.mcAccessForgive(inst.id, name);
			toast(t('mc.net.forgiven'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
		reload();
	}
	function sessionText(s: AccessSession): string {
		if (s.online) return t('mc.net.sessionNow');
		if (!s.ended_at) return t('mc.net.sessionUnknown');
		const d = durationText(s.started_at, s.ended_at);
		return d ? t('mc.net.sessionLasted', { d }) : t('mc.net.sessionUnknown');
	}
</script>

<section class="block" aria-labelledby="n-ok">
	<h3 id="n-ok">{t('mc.net.allowedH')}</h3>
	{#if list.allowed.length === 0}
		<p class="muted small">{t('mc.net.allowedNone')}</p>
	{:else}
		<ul class="rows">
			{#each list.allowed as a (a.name)}
				<li class="row">
					<div class="who">
						<strong dir="auto" class="nm">{cleanName(a.name)}{#if a.online}<span class="on">{t('mc.net.online')}</span>{/if}</strong>
						<span class="meta dim">
							{#each a.addresses as ip (ip)}<span class="mono addr" dir="ltr">{cleanAddr(ip)}</span>{/each}
						</span>
						<span class="dim small">{t('mc.net.since', { when: relativeTime(a.since) })}{a.approved_by ? ` · ${t('mc.net.approvedBy', { who: cleanName(a.approved_by) })}` : ''}</span>
					</div>
					<button
						class="btn sm"
						disabled={!can.act(inst, 'players')}
						onclick={() => {
							target = a;
							confirmOpen = true;
						}}>{t('mc.net.revoke')}</button
					>
				</li>
			{/each}
		</ul>
	{/if}

	{#if list.denied.length}
		<details class="denied">
			<summary><CaretRight size={14} class="car" />{t('mc.net.deniedH', { n: list.denied.length })}</summary>
			<p class="hint">{t('mc.net.forgiveHelp')}</p>
			<ul class="rows">
				{#each list.denied as d (d.name + d.ip)}
					<li class="row">
						<div class="who">
							<strong dir="auto" class="nm">{cleanName(d.name)}</strong>
							<span class="dim small"><span class="mono addr" dir="ltr">{cleanAddr(d.ip)}</span> · {relativeTime(d.at)}</span>
						</div>
						<button class="btn sm" disabled={!can.act(inst, 'players')} onclick={() => forgive(d.name)}>{t('mc.net.forgive')}</button>
					</li>
				{/each}
			</ul>
		</details>
	{/if}
</section>

<section class="block" aria-labelledby="n-ses">
	<h3 id="n-ses">{t('mc.net.sessionsH')}</h3>
	{#if sessions.length === 0}
		<p class="muted small">{t('mc.net.sessionsNone')}</p>
	{:else}
		<ul class="rows">
			{#each shownSessions as s (s.name + s.started_at)}
				<li class="row slim">
					<div class="who">
						<strong dir="auto" class="nm">{cleanName(s.name)}{#if s.online}<span class="on">{t('mc.net.online')}</span>{/if}</strong>
						<span class="meta dim"><span class="mono addr" dir="ltr">{cleanAddr(s.ip)}</span><span>{t(`mc.net.via.${s.via === 'tunnel' ? 'tunnel' : 'direct'}`)}</span></span>
					</div>
					<span class="dim small rt">{relativeTime(s.started_at)} · {sessionText(s)}</span>
				</li>
			{/each}
		</ul>
		{#if sessions.length > SESSIONS_SHOWN}
			<button class="btn sm ghost more" aria-expanded={moreSessions} onclick={() => (moreSessions = !moreSessions)}>{moreSessions ? t('mc.net.showLess') : t('mc.net.sessionsMore')}</button>
		{/if}
	{/if}
</section>

<ConfirmDialog
	bind:open={confirmOpen}
	title={t('mc.net.revokeTitle', { name: target ? cleanName(target.name) : '' })}
	body={`${t('mc.net.revokeBody')}${target?.online ? ` ${t('mc.net.revokeOnline')}` : ''}`}
	confirmLabel={t('mc.net.revoke')}
	onconfirm={revoke}
/>

<style>
	.block {
		display: grid;
		gap: 12px;
	}
	.small {
		font-size: 13px;
	}
	.rows {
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
		padding: 12px 16px;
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
		min-width: 0;
		flex: 1 1 220px;
	}
	.nm {
		display: flex;
		align-items: center;
		gap: 10px;
		flex-wrap: wrap;
		font-weight: 500;
		overflow-wrap: anywhere;
		unicode-bidi: isolate;
	}
	.on {
		font-size: 12px;
		font-weight: 400;
		color: var(--ok);
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 2px 12px;
		font-size: 13px;
	}
	.addr {
		overflow-wrap: anywhere;
		min-width: 0;
	}
	.rt {
		text-align: right;
	}
	.denied summary {
		gap: 8px;
		cursor: pointer;
		list-style: none;
		min-height: 44px;
		display: flex;
		align-items: center;
		font-size: 14px;
		color: var(--muted);
	}
	.denied summary::-webkit-details-marker {
		display: none;
	}
	.denied summary :global(.car) {
		color: var(--dim);
		transition: transform var(--t);
	}
	.denied[open] summary :global(.car) {
		transform: rotate(90deg);
	}
	@media (prefers-reduced-motion: reduce) {
		.denied summary :global(.car) {
			transition: none;
		}
	}
	.denied .hint {
		margin-bottom: 8px;
	}
	.more {
		justify-self: start;
	}
</style>
