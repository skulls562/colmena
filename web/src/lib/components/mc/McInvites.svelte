<script lang="ts">
	import Help from '../Help.svelte';
	import Copy from 'phosphor-svelte/lib/Copy';
	import ShareNetwork from 'phosphor-svelte/lib/ShareNetwork';
	import { api } from '#lib/api.ts';
	import { relativeTime } from '#lib/format.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { cleanName, INVITE_HOURS, INVITE_LABEL_MAX, INVITE_MAX_UNUSED, inviteLabel, shareText } from '#lib/minecraft/access.ts';
	import type { McAccess, McInvite } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import QrCode from '../QrCode.svelte';

	let { inst, access, reload }: { inst: Instance; access: McAccess; reload: () => void } = $props();

	let label = $state('');
	let hours = $state<number>(168);
	let busy = $state(false);
	let created = $state<McInvite | null>(null);

	const full = $derived(access.invites.length >= INVITE_MAX_UNUSED);

	async function make(e: SubmitEvent) {
		e.preventDefault();
		if (busy || full) return;
		busy = true;
		try {
			created = await api.mcAccessInvite(inst.id, { ...(inviteLabel(label) ? { label: inviteLabel(label) } : {}), hours });
			label = '';
			toast(t('mc.net.invMade'));
			reload();
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			busy = false;
		}
	}
	async function copy(text: string, done = t('mc.net.copyDone')) {
		try {
			await navigator.clipboard.writeText(text);
			toast(done);
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}
	const share = (c: McInvite) =>
		shareText({ address: c.address ?? '', label: c.label }, { intro: t('mc.net.shareIntro'), how: t('mc.net.shareHow'), wait: t('mc.net.shareWait') });
</script>

<section class="block" aria-labelledby="n-inv">
	<div class="head">
		<div class="shead"><h3 id="n-inv">{t('mc.net.invH')}</h3><Help topic={t('mc.net.invH')} text={t('mc.net.invHelp')} /></div>
		{#if access.mode !== 'gate'}<p class="hint">{t('mc.net.invGateHint')}</p>{/if}
	</div>

	{#if created}
		<div class="card ficha" role="region" aria-labelledby="n-card">
			<h4 id="n-card">{t('mc.net.cardH')}{#if created.label}<span class="dim">{' · '}{cleanName(created.label, '')}</span>{/if}</h4>
			{#if created.address}
				<p class="note warn">{t('mc.net.cardOnce')}</p>
				<div class="grid">
					<div class="addr">
						<span class="lbl">{t('mc.net.cardAddr')}</span>
						<p class="mono big" dir="ltr">{created.address}</p>
						<div class="btns">
							<button class="btn sm" onclick={() => copy(created!.address!)}><Copy size={16} />{t('mc.net.cardCopy')}</button>
							<button class="btn sm" onclick={() => copy(share(created!), t('mc.net.cardShared'))}><ShareNetwork size={16} />{t('mc.net.cardShare')}</button>
						</div>
						<p class="hint">{t('mc.net.cardSteps')}</p>
					</div>
					<div class="qr"><QrCode value={created.address} label={t('mc.net.cardQr')} /></div>
				</div>
			{:else}
				<p class="muted small">{t('mc.net.cardNoAddr')}</p>
			{/if}
			<button class="btn sm ghost close" onclick={() => (created = null)}>{t('mc.net.cardClose')}</button>
		</div>
	{/if}

	<form class="mk" onsubmit={make}>
		<div class="field">
			<label for="inv-label">{t('mc.net.invLabel')}</label>
			<input id="inv-label" class="input" bind:value={label} maxlength={INVITE_LABEL_MAX} placeholder={t('mc.net.invLabelPh')} autocomplete="off" spellcheck="false" />
		</div>
		<div class="field">
			<label for="inv-dur">{t('mc.net.invDur')}</label>
			<select id="inv-dur" class="input" bind:value={hours}>
				{#each INVITE_HOURS as h (h)}<option value={h}>{t(`mc.net.dur${h}` as MessageKey)}</option>{/each}
			</select>
		</div>
		<button class="btn primary" type="submit" disabled={!can.act(inst, 'players') || busy || full}>{t('mc.net.invMake')}</button>
	</form>
	{#if full}<p class="err">{t('mc.net.invMax', { n: INVITE_MAX_UNUSED })}</p>{/if}

	{#if access.invites.length}
		<div>
			<h4 class="sub">{t('mc.net.invOpenH')}</h4>
			<ul class="rows">
				{#each access.invites as i (i.id)}
					<li class="row"><strong dir="auto">{i.label ? cleanName(i.label) : t('mc.net.invNoLabel')}</strong><span class="dim small">{t('mc.net.invExpires', { when: relativeTime(i.expires_at) })}</span></li>
				{/each}
			</ul>
		</div>
	{/if}
</section>

<style>
	.block {
		display: grid;
		gap: 14px;
	}
	.head {
		display: grid;
		gap: 4px;
	}
	h4 {
		margin: 0;
		font-size: 14px;
		font-weight: 500;
	}
	.sub {
		color: var(--muted);
		margin-bottom: 8px;
	}
	.small {
		font-size: 13px;
	}
	.ficha {
		display: grid;
		gap: 14px;
		padding: 18px;
	}
	.grid {
		display: flex;
		gap: 20px;
		align-items: flex-start;
		flex-wrap: wrap;
	}
	.addr {
		display: grid;
		gap: 8px;
		flex: 1 1 280px;
		min-width: 0;
	}
	.lbl {
		font-size: 13px;
		color: var(--muted);
	}
	.big {
		font-size: 17px;
		overflow-wrap: anywhere;
		margin: 0;
	}
	.btns {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
	}
	.qr {
		width: 168px;
		flex: none;
	}
	.close {
		justify-self: start;
	}
	.mk {
		display: flex;
		gap: 12px;
		align-items: flex-end;
		flex-wrap: wrap;
	}
	.mk .field:first-child {
		flex: 1 1 220px;
	}
	.mk .field:nth-child(2) {
		flex: 0 1 150px;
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
		gap: 12px;
		align-items: center;
		padding: 10px 16px;
		min-height: 48px;
		border-bottom: 1px solid var(--rule);
		flex-wrap: wrap;
	}
	.row:last-child {
		border-bottom: 0;
	}
	.row strong {
		font-weight: 500;
		overflow-wrap: anywhere;
	}
</style>
