<script lang="ts">
	import Help from '../Help.svelte';
	import Check from 'phosphor-svelte/lib/Check';
	import Warning from 'phosphor-svelte/lib/Warning';
	import X from 'phosphor-svelte/lib/X';
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { cleanAddr, cleanName, needsConfirm } from '#lib/minecraft/access.ts';
	import type { AccessRequest, McAccess } from '#lib/minecraft/types.ts';
	import { can, errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from '../ConfirmDialog.svelte';

	let {
		inst,
		access,
		requests,
		onrequests,
		reload
	}: { inst: Instance; access: McAccess; requests: AccessRequest[]; onrequests: (r: AccessRequest[]) => void; reload: () => void } = $props();

	const SHOWN = 8;
	let busy = $state<string | null>(null);
	let all = $state(false);
	let sure = $state<AccessRequest | null>(null);
	let sureOpen = $state(false);

	const shown = $derived(all ? requests : requests.slice(0, SHOWN));
	const viewer = $derived(!can.on(inst, 'players', 'operator').ok);

	async function decide(r: AccessRequest, allow: boolean) {
		busy = r.id;
		try {
			onrequests(await api.mcAccessDecide(inst.id, r.id, allow));
			toast(t(allow ? 'mc.net.accepted' : 'mc.net.rejected', { name: cleanName(r.name) }));
			reload();
		} catch (e) {
			if ((e as { status?: number }).status === 404) {
				toast(t('mc.net.gone'), 'error');
				reload();
			} else toast(errorMessage(e), 'error');
		} finally {
			busy = null;
		}
	}
	function accept(r: AccessRequest) {
		if (needsConfirm(r)) {
			sure = r;
			sureOpen = true;
		} else decide(r, true);
	}
</script>

<section class="block" aria-labelledby="n-req">
	<div class="head">
		<div class="shead">
					<h3 id="n-req">{t('mc.net.reqH')}{#if requests.length}<span class="count mono">{t('mc.net.reqCount', { n: requests.length })}</span>{/if}</h3>
					<Help topic={t('mc.net.reqH')} text={t('mc.net.reqHelp')} />
				</div>
				{#if access.mode !== 'gate'}<p class="hint">{t('mc.net.reqNotGate')}</p>{/if}
	</div>

	{#if requests.length === 0}
		{#if access.mode === 'gate'}<p class="muted small">{t('mc.net.reqNone')}</p>{/if}
	{:else}
		{#if !can.act(inst, 'players')}<p class="note">{t('console.viewerOnly')}</p>{/if}
		<ul class="rows" aria-live="polite" aria-label={t('mc.net.reqH')}>
			{#each shown as r (r.id)}
				<li class="req" class:known={r.name_known}>
					<div class="who">
						<strong dir="auto" class="nm">{cleanName(r.name)}</strong>
						<span class="meta dim">
							<span class="mono addr" dir="ltr">{cleanAddr(r.ip)}</span>
							<span>{t(`mc.net.via.${r.via === 'tunnel' ? 'tunnel' : 'direct'}`)}</span>
							<span>{relativeTime(r.last_at || r.at)}</span>
							{#if r.attempts > 1}<span>{t('mc.net.attempts', { n: r.attempts })}</span>{/if}
						</span>
						{#if r.invited}<span class="tag"><span class="dot"></span>{r.invite ? t('mc.net.invitedLabel', { label: cleanName(r.invite, '') }) : t('mc.net.invitedNoLabel')}</span>{/if}
						{#if r.name_known}<p class="warnline"><Warning size={16} weight="fill" />{t('mc.net.nameKnown')}</p>{/if}
					</div>
					<div class="act">
						<button class="btn big" disabled={!can.act(inst, 'players') || busy === r.id} onclick={() => decide(r, false)}><X size={16} />{t('mc.net.reject')}</button>
						<button class="btn big primary" disabled={!can.act(inst, 'players') || busy === r.id} onclick={() => accept(r)}><Check size={16} weight="bold" />{t('mc.net.accept')}</button>
					</div>
				</li>
			{/each}
		</ul>
		{#if requests.length > SHOWN}
			<button class="btn sm ghost more" onclick={() => (all = !all)} aria-expanded={all}>{all ? t('mc.net.showLess') : t('mc.net.showMore', { n: requests.length - SHOWN })}</button>
		{/if}
		{#if viewer}<p class="hint">{t('mc.net.ipTrimmed')}</p>{/if}
	{/if}
</section>

<ConfirmDialog
	bind:open={sureOpen}
	title={t('mc.net.confirmName', { name: sure ? cleanName(sure.name) : '' })}
	body={t('mc.net.confirmNameBody', { name: sure ? cleanName(sure.name) : '' })}
	confirmLabel={t('mc.net.confirmNameGo')}
	onconfirm={() => (sure ? decide(sure, true) : undefined)}
/>

<style>
	.block {
		display: grid;
		gap: 12px;
	}
	.head {
		display: grid;
		gap: 4px;
	}
	h3 {
		display: flex;
		align-items: baseline;
		gap: 10px;
	}
	.count {
		font-size: 12px;
		font-weight: 400;
		color: var(--ready);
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
	.req {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 16px;
		padding: 14px 16px;
		border-bottom: 1px solid var(--rule);
		flex-wrap: wrap;
	}
	.req:last-child {
		border-bottom: 0;
	}
	.req.known {
		box-shadow: inset 3px 0 0 var(--warn-text);
	}
	.who {
		display: grid;
		gap: 4px;
		min-width: 0;
		flex: 1 1 260px;
	}
	.nm {
		font-weight: 500;
		font-size: 15px;
		overflow-wrap: anywhere;
		unicode-bidi: isolate;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 2px 12px;
		font-size: 13px;
		min-width: 0;
	}
	.addr {
		overflow-wrap: anywhere;
		min-width: 0;
	}
	.tag {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		font-size: 13px;
		color: var(--accent-text);
		overflow-wrap: anywhere;
	}
	.dot {
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: var(--accent);
		flex: none;
	}
	.warnline {
		display: flex;
		gap: 8px;
		align-items: flex-start;
		font-size: 13px;
		color: var(--warn-text);
	}
	.warnline :global(svg) {
		flex: none;
		margin-top: 2px;
	}
	.act {
		display: flex;
		gap: 8px;
		flex: none;
	}
	.btn.big {
		min-height: 44px;
		min-width: 112px;
		padding: 0 18px;
		font-size: 14px;
	}
	.more {
		justify-self: start;
	}
	@media (max-width: 560px) {
		.act {
			width: 100%;
		}
		.btn.big {
			flex: 1;
		}
	}
</style>
