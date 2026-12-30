<script lang="ts">
	// «Pedir permiso para entrar» a la vista: es la portería de «Red y túnel», en un interruptor. Apagarlo deja
	// entrar a cualquiera que tenga la dirección.
	import ArrowClockwise from 'phosphor-svelte/lib/ArrowClockwise';
	import { api } from '#lib/api.ts';
	import Help from '../Help.svelte';
	import { t } from '#lib/i18n/index.ts';
	import type { McAccess } from '#lib/minecraft/types.ts';
	import { can, errorMessage, runAction, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';

	let { inst }: { inst: Instance } = $props();

	let access = $state<McAccess | null>(null);
	let saving = $state(false);
	const running = $derived(inst.state === 'running');
	// Con túnel o con una dirección de Playit, «la dirección» la puede usar cualquiera de Internet.
	const outside = $derived(access?.mode === 'open' && (access.tunnel.enabled || !!access.playit));

	// Sin permiso o con el servidor a medio instalar no hay nada que enseñar.
	async function load(id: string) {
		if (!can.sees(inst, 'players')) return void (access = null);
		try {
			const a = await api.mcAccess(id);
			if (id === inst.id) access = a;
		} catch {
			access = null;
		}
	}
	$effect(() => {
		inst.state;
		load(inst.id);
	});

	async function toggle(box: HTMLInputElement) {
		saving = true;
		try {
			access = await api.mcAccessMode(inst.id, box.checked ? 'gate' : 'open');
			toast(t('mc.net.modeSet'));
		} catch (e) {
			box.checked = !box.checked;
			toast(errorMessage(e), 'error');
		} finally {
			saving = false;
		}
	}
</script>

{#if access}
	<section class="asksw" aria-label={t('ask.label')}>
		<div class="shead">
			<label class="check">
				<input type="checkbox" role="switch" checked={access.mode === 'gate'} disabled={!can.owns(inst) || saving} onchange={(e) => toggle(e.currentTarget)} />
				<strong>{t('ask.label')}</strong>
			</label>
			<Help topic={t('ask.label')}>
				<p>{access.mode === 'gate' ? t('ask.on') : access.mode === 'whitelist' ? t('mc.net.mode.whitelist.help') : t('ask.off')}</p>
				{#if !can.owns(inst)}<p>{t('mc.net.onlyAdmin')}</p>{/if}
			</Help>
		</div>
		{#if outside}<p class="note warn">{t('ask.risk')}</p>{/if}
		{#if access.restart_required}
			<div class="note warn restart" role="status">
				<span>{t('mc.net.restartNeeded')}</span>
				{#if running && can.act(inst, 'power') && inst.players === 0}<button class="btn sm" onclick={() => runAction(inst.id, 'restart')}><ArrowClockwise size={16} />{t('mc.net.restartNow')}</button>{/if}
			</div>
		{/if}
	</section>
{/if}

<style>
	.asksw {
		display: grid;
		gap: 6px;
	}
	.restart {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		flex-wrap: wrap;
	}
</style>
