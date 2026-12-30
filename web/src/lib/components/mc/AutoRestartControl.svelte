<script lang="ts">
	import { api } from '#lib/api.ts';
	import Help from '../Help.svelte';
	import { relativeTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { autoRestartState, windowMinutes } from '#lib/minecraft/doctor.ts';
	import type { McAutoRestart } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';

	/** El interruptor del autoencendido: apagado por defecto y solo un administrador lo cambia. */
	let { inst, status, onchange }: { inst: Instance; status: McAutoRestart; onchange: (a: McAutoRestart) => void } = $props();
	let busy = $state(false);
	const st = $derived(autoRestartState(status));
	const mins = $derived(windowMinutes(status));
	const uid = $props.id();

	async function change(enabled: boolean) {
		busy = true;
		try {
			onchange(await api.mcAutoRestart(inst.id, enabled));
			toast(enabled ? t('mc.ar.onToast') : t('mc.ar.offToast'));
		} catch (e) {
			toast(errorMessage(e), 'error');
			onchange({ ...status });
		} finally {
			busy = false;
		}
	}
</script>

<section class="ar" aria-labelledby="{uid}-h">
	<div class="head">
		<div class="shead">
			<p class="title" id="{uid}-h">{t('mc.ar.title')}</p>
			<Help topic={t('mc.ar.title')} text={t('mc.ar.help', { max: status.max, min: mins })} />
		</div>
		<label class="check" for="{uid}-s">
			<input id="{uid}-s" type="checkbox" role="switch" checked={status.enabled} disabled={!can.owns(inst) || busy}	aria-describedby="{uid}-st" onchange={(e) => change(e.currentTarget.checked)} />
			<span>{status.enabled ? t('mc.ar.on') : t('mc.ar.off')}</span>
		</label>
	</div>
	<p class="state" id="{uid}-st" data-st={st} role="status">
		{#if st === 'off'}{t('mc.ar.stOff')}
		{:else if st === 'watching'}{t('mc.ar.stWatching')}
		{:else if st === 'retrying'}{t('mc.ar.stRetrying', { n: status.attempts, max: status.max, min: mins })}{#if status.last_attempt_at}{' '}{t('mc.ar.last', { when: relativeTime(status.last_attempt_at) })}{/if}
		{:else}{t('mc.ar.stGaveUp', { max: status.max, min: mins })}{/if}
	</p>
	{#if !can.owns(inst)}<p class="hint">{t('mc.ar.adminOnly')}</p>{/if}
</section>

<style>
	.ar {
		display: grid;
		gap: 6px;
		padding-top: 12px;
		border-top: 1px solid var(--rule);
	}
	.head {
		display: flex;
		justify-content: space-between;
		gap: 12px;
		align-items: flex-start;
	}
	.title {
		font-size: 14px;
		font-weight: 500;
	}
	.hint {
		margin: 0;
	}
	.title {
		margin: 0;
	}
	.state {
		margin: 0;
		font-size: 13px;
		color: var(--muted);
	}
	.state[data-st='gave_up'] {
		color: var(--bad-text);
	}
	.state[data-st='retrying'] {
		color: var(--warn-text);
	}
	.check {
		flex: none;
	}
</style>
