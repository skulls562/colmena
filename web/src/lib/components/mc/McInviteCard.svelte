<!-- Refero 96a95e41-7c23-4cf7-85fd-2485e62dbe26 (Linear): fondo atenuado del <dialog>, en Dialog.svelte; botones .btn de Axiom 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 en app.css. Sin otro bloque copiado. -->
<script lang="ts">
	import Copy from 'phosphor-svelte/lib/Copy';
	import ShareNetwork from 'phosphor-svelte/lib/ShareNetwork';
	import { api } from '#lib/api.ts';
	import { focusHeading } from '#lib/focus.ts';
	import { t, tInviteCard, type MessageKey } from '#lib/i18n/index.ts';
	import { INVITE_HOURS, INVITE_LABEL_MAX, inviteLabel } from '#lib/minecraft/access.ts';
	import { clearInvite } from '#lib/minecraft/guards.ts';
	import type { McInviteCard } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import Dialog from '../Dialog.svelte';
	import QrCode from '../QrCode.svelte';

	let { open = $bindable(false), inst }: { open: boolean; inst: Instance } = $props();

	let card = $state<McInviteCard | null>(null);
	let loading = $state(false);
	let error = $state<string | null>(null);
	let label = $state('');
	let hours = $state<number>(168);
	let making = $state(false);

	$effect(() => {
		if (!open) {
			// El código de invitación solo se ve una vez: no se queda en memoria al cerrar el diálogo.
			({ card, error, label } = clearInvite());
			return;
		}
		loading = true;
		error = null;
		let live = true; // si se cierra antes de que llegue la respuesta, no se vuelve a llenar
		api
			.mcInviteGet(inst.id)
			.then((c) => live && (card = c))
			.catch((e) => live && (error = errorMessage(e)))
			.finally(() => live && (loading = false));
		return () => (live = false);
	});

	async function copy(text: string, done = t('mc.copied')) {
		try {
			await navigator.clipboard.writeText(text);
			toast(done);
		} catch {
			toast(t('console.copyFail'), 'error');
		}
	}

	async function makeCode(e: SubmitEvent) {
		e.preventDefault();
		if (making) return;
		making = true;
		try {
			card = await api.mcInviteCreate(inst.id, { ...(inviteLabel(label) ? { label: inviteLabel(label) } : {}), hours });
			label = '';
			toast(t('mc.net.invMade'));
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			making = false;
		}
	}

	const canCode = $derived(card?.mode === 'gate' && card?.scope === 'internet' && can.act(inst, 'players'));
	const scopeLabel = $derived(card ? t(`mc.ic.scope.${['internet', 'playit', 'tailscale'].includes(card.scope) ? card.scope : 'local'}` as MessageKey) : '');
	const shown = $derived(card ? tInviteCard(card) : null);
</script>

<Dialog bind:open label={t('mc.ic.title')}>
	<div class="box">
		<h2 {@attach focusHeading}>{t('mc.ic.title')}</h2>
		{#if loading && !card}
			<div class="skeleton" style="height:180px"></div>
		{:else if error}
			<p class="note bad">{error}</p>
		{:else if card}
			{#if card.invite}
				<p class="note warn">{t('mc.ic.codeOnce')}</p>
			{/if}
			<div class="top">
				<div class="info">
					<p class="dim small">{scopeLabel} · {card.software} {card.mc_version}</p>
					<p class="mono addr" dir="ltr">{card.address}</p>
					<div class="btns">
						<button class="btn sm primary" onclick={() => copy(shown!.text, t('mc.ic.textCopied'))}><ShareNetwork size={16} />{t('mc.ic.copyText')}</button>
						<button class="btn sm" onclick={() => copy(card!.address)}><Copy size={16} />{t('mc.ic.copyAddr')}</button>
					</div>
					{#if card.mods}
						<p class="hint">{t('mc.ic.modsNeed', { mods: card.mods })}</p>
					{/if}
				</div>
				<div class="qr"><QrCode value={card.address} label={t('mc.ov.qr')} /></div>
			</div>

			{#if shown?.steps.length}
				<div class="sec">
					<h3>{t('mc.ic.steps')}</h3>
					<ol>
						{#each shown.steps as s, idx (idx)}<li>{s}</li>{/each}
					</ol>
				</div>
			{/if}

			{#if shown?.warnings.length}
				<div class="note warn">
					<strong>{t('mc.ic.warnings')}</strong>
					<ul>
						{#each shown.warnings as w, idx (idx)}<li>{w}</li>{/each}
					</ul>
				</div>
			{/if}

			{#if canCode}
				<form class="mk" onsubmit={makeCode}>
					<div class="field">
						<label for="ic-label">{t('mc.net.invLabel')}</label>
						<input id="ic-label" class="input" bind:value={label} maxlength={INVITE_LABEL_MAX} placeholder={t('mc.net.invLabelPh')} autocomplete="off" />
					</div>
					<div class="field">
						<label for="ic-hours">{t('mc.net.invDur')}</label>
						<select id="ic-hours" class="input" bind:value={hours}>
							{#each INVITE_HOURS as h (h)}<option value={h}>{t(`mc.net.dur${h}` as MessageKey)}</option>{/each}
						</select>
					</div>
					<button class="btn sm" type="submit" disabled={making}>{t('mc.ic.makeCode')}</button>
				</form>
			{/if}
		{/if}
		<div class="foot">
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.close')}</button>
		</div>
	</div>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 16px;
		padding: 22px;
	}
	.top {
		display: flex;
		gap: 20px;
		align-items: flex-start;
		flex-wrap: wrap;
	}
	.info {
		display: grid;
		gap: 8px;
		flex: 1 1 260px;
		min-width: 0;
	}
	.small {
		font-size: 13px;
	}
	.addr {
		font-size: 18px;
		overflow-wrap: anywhere;
		margin: 0;
	}
	.btns {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
	}
	.qr {
		width: 136px;
		flex: none;
	}
	.sec h3 {
		font-size: 13px;
		color: var(--muted);
		margin-bottom: 6px;
	}
	ol {
		margin: 0;
		padding-left: 20px;
		display: grid;
		gap: 4px;
		font-size: 14px;
	}
	.note ul {
		margin: 4px 0 0;
		padding-left: 18px;
		display: grid;
		gap: 2px;
	}
	.mk {
		display: flex;
		gap: 10px;
		align-items: flex-end;
		flex-wrap: wrap;
		border-top: 1px solid var(--rule);
		padding-top: 12px;
	}
	.mk .field:first-child {
		flex: 1 1 180px;
	}
	.mk .field:nth-child(2) {
		flex: 0 1 120px;
	}
	.foot {
		display: flex;
		justify-content: flex-end;
	}
</style>
