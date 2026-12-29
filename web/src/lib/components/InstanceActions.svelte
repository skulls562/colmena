<script lang="ts">
	// Los botones de un servidor en la biblioteca, con los colores de la franja grande: Encender/Apagar (o Despertar),
	// Dormir, Reiniciar y, en «más», lo peligroso. La confirmación la pone quien los usa.
	import ArrowClockwise from 'phosphor-svelte/lib/ArrowClockwise';
	import Moon from 'phosphor-svelte/lib/Moon';
	import Play from 'phosphor-svelte/lib/Play';
	import Stop from 'phosphor-svelte/lib/Stop';
	import Sun from 'phosphor-svelte/lib/Sun';
	import { actionsFor } from '#lib/filters.ts';
	import { t } from '#lib/i18n/index.ts';
	import { can } from '#lib/stores.svelte.ts';
	import type { Instance, InstanceAction } from '#lib/types.ts';
	import Menu from './Menu.svelte';

	let { instance, onaction }: { instance: Instance; onaction?: (i: Instance, a: InstanceAction) => void } = $props();
	const a = $derived(actionsFor(instance));
	const busy = $derived(instance.state === 'starting' || instance.state === 'stopping');
	const main = $derived<InstanceAction>(a.stop && !instance.asleep ? 'stop' : 'start');
	const ask = (x: InstanceAction) => onaction?.(instance, x);
</script>

{#if can.act(instance, 'power')}
	<div class="acts" role="group" aria-label="{t('detail.actions')}: {instance.name}">
		<button type="button" class="btn sm main" class:primary={main === 'start'} class:halt={main === 'stop'} disabled={busy || (main === 'start' ? !a.start : !a.stop)} onclick={() => ask(main)}>
			{#if main === 'stop'}<Stop size={14} weight="fill" />{t('lib.powerOff')}{:else if instance.asleep}<Sun size={16} />{t('action.wake')}{:else}<Play size={14} weight="fill" />{t('lib.powerOn')}{/if}
		</button>
		{#if instance.can_sleep && a.sleep && !instance.asleep}
			<button type="button" class="btn sm nap" disabled={busy} onclick={() => ask('sleep')}><Moon size={16} />{t('action.sleep')}</button>
		{/if}
		{#if a.restart && !instance.asleep}
			<button type="button" class="btn sm again" onclick={() => ask('restart')}><ArrowClockwise size={16} />{t('action.restart')}</button>
		{/if}
		{#if a.kill}
			<Menu items={[{ key: 'kill', label: t('action.kill'), danger: true }]} label="{t('mc.moreActions')}: {instance.name}" onpick={() => ask('kill')} />
		{/if}
	</div>
{/if}

<style>
	.acts {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.main {
		min-width: 116px;
	}
	/* En el teléfono, todos en una fila. */
	@container library (max-width: 520px) {
		.acts {
			flex-wrap: nowrap;
			gap: 6px;
		}
		.acts :global(.btn.sm:not(.icon)) {
			flex: 1 1 auto;
			min-width: 0;
			padding: 0 6px;
		}
	}
</style>
