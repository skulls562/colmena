<!-- Refero: sin bloque copiado (usa .seg, .btn y .note de app.css, que ya llevan sus UUID de Refero). -->
<script lang="ts">
	import { api } from '#lib/api.ts';
	import { focusHeading } from '#lib/focus.ts';
	import { t } from '#lib/i18n/index.ts';
	import { setRestartOp } from '#lib/minecraft/restartState.svelte.ts';
	import type { McRestartAction, McRestartMode } from '#lib/minecraft/types.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import Dialog from '../Dialog.svelte';

	let {
		open = $bindable(false),
		inst,
		action = 'restart',
		onimmediate
	}: {
		open: boolean;
		inst: Instance;
		action: 'restart' | 'stop';
		onimmediate: (a: 'restart' | 'stop') => void;
	} = $props();

	let kind = $state<McRestartAction>('restart');
	let mode = $state<McRestartMode>('countdown');
	let seconds = $state(60);
	let alwaysCount = $state(false);
	let waitMin = $state(60);
	let onTimeout = $state<'force' | 'cancel'>('force');
	let busy = $state(false);

	// Sin nadie dentro el servidor corta la cuenta atrás por sí solo (salvo «contar aunque no haya nadie»): no se ofrece una larga.
	const empty = $derived(inst.players === 0);
	const showSeconds = $derived(mode === 'when_empty' || !empty || alwaysCount);

	$effect(() => {
		if (open) {
			kind = action;
			mode = 'countdown';
			alwaysCount = false;
			seconds = inst.players > 0 ? 60 : 10;
		}
	});

	const title = $derived(kind === 'stop' ? t('mc.rs.titleStop') : t('mc.rs.titleRestart'));

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		try {
			const opts =
				mode === 'countdown'
					? { action: kind, mode, seconds: Math.min(3600, Math.max(5, Math.round(seconds))), always_count: alwaysCount }
					: { action: kind, mode, max_wait_s: Math.min(86400, Math.max(60, Math.round(waitMin * 60))), on_timeout: onTimeout, seconds: Math.min(3600, Math.max(5, Math.round(seconds))) };
			const r = await api.mcRestartStart(inst.id, opts);
			setRestartOp(inst.id, r.operation);
			toast(t('mc.rs.started'));
			open = false;
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			busy = false;
		}
	}

	function runNow() {
		const a = kind === 'stop' ? 'stop' : 'restart';
		open = false;
		onimmediate(a);
	}
</script>

<Dialog bind:open label={title}>
	<form class="box" onsubmit={submit}>
		<h2 {@attach focusHeading}>{title}</h2>
		<p class="hint">{t('mc.rs.players', { n: inst.players })}</p>
		{#if empty && mode === 'countdown'}<p class="hint" role="status">{t('mc.rs.emptyHint')}</p>{/if}

		<div class="field">
			<span class="lbl">{t('mc.rs.action')}</span>
			<div class="seg" role="group" aria-label={t('mc.rs.action')}>
				<button type="button" class="btn sm" class:on={kind === 'restart'} aria-pressed={kind === 'restart'} onclick={() => (kind = 'restart')}>{t('mc.rs.actRestart')}</button>
				<button type="button" class="btn sm" class:on={kind === 'stop'} aria-pressed={kind === 'stop'} onclick={() => (kind = 'stop')}>{t('mc.rs.actStop')}</button>
			</div>
		</div>

		<div class="field">
			<span class="lbl">{t('mc.rs.mode')}</span>
			<div class="seg" role="group" aria-label={t('mc.rs.mode')}>
				<button type="button" class="btn sm" class:on={mode === 'countdown'} aria-pressed={mode === 'countdown'} onclick={() => (mode = 'countdown')}>{t('mc.rs.modeCountdown')}</button>
				<button type="button" class="btn sm" class:on={mode === 'when_empty'} aria-pressed={mode === 'when_empty'} onclick={() => (mode = 'when_empty')}>{t('mc.rs.modeEmpty')}</button>
			</div>
		</div>

		{#if mode === 'when_empty'}
			<div class="row2">
				<div class="field">
					<label for="rs-wait">{t('mc.rs.maxWait')}</label>
					<input id="rs-wait" class="input mono" type="number" min="1" max="1440" bind:value={waitMin} />
				</div>
				<div class="field">
					<label for="rs-timeout">{t('mc.rs.onTimeout')}</label>
					<select id="rs-timeout" class="input" bind:value={onTimeout}>
						<option value="force">{t('mc.rs.timeoutForce')}</option>
						<option value="cancel">{t('mc.rs.timeoutCancel')}</option>
					</select>
				</div>
			</div>
		{/if}

		{#if showSeconds}
			<div class="field">
				<label for="rs-sec">{t('mc.rs.seconds')}</label>
				<input id="rs-sec" class="input mono" type="number" min="5" max="3600" bind:value={seconds} />
				<p class="hint">{t('mc.rs.secondsHelp')}</p>
			</div>
		{/if}

		{#if mode === 'countdown'}
			<label class="check">
				<input type="checkbox" bind:checked={alwaysCount} />
				<span>{t('mc.rs.alwaysCount')}</span>
			</label>
		{/if}

		<div class="acts">
			<button type="button" class="btn ghost" onclick={runNow}>{t('mc.rs.now')}</button>
			<span class="spacer"></span>
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn primary" disabled={busy}>{t('mc.rs.schedule')}</button>
		</div>
	</form>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.lbl {
		font-size: 13px;
		color: var(--muted);
	}
	.row2 {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 12px;
	}
	@media (max-width: 520px) {
		.row2 {
			grid-template-columns: 1fr;
		}
	}
	.acts {
		display: flex;
		align-items: center;
		gap: 8px;
		margin-top: 4px;
		flex-wrap: wrap;
	}
	.spacer {
		flex: 1;
	}
</style>
