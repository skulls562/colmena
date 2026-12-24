<script lang="ts">
	import Play from 'phosphor-svelte/lib/Play';
	import Stop from 'phosphor-svelte/lib/Stop';
	import { actionsFor } from '#lib/filters.ts';
	import { t } from '#lib/i18n/index.ts';
	import { can, runAction } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';

	let { instance, glass = false }: { instance: Instance; glass?: boolean } = $props();
	const a = $derived(actionsFor(instance));
	const busy = $derived(instance.state === 'starting' || instance.state === 'stopping');
	const stopping = $derived(a.stop);
	const label = $derived(stopping ? t('action.stop') : t('action.start'));
	const name = $derived(`${label}: ${instance.name}`);
</script>

<button
	type="button"
	class="btn icon"
	class:glass
	aria-label={name}
	title={label}
	disabled={busy || (!a.start && !a.stop) || !can.operate}
	onclick={(e) => {
		e.preventDefault();
		e.stopPropagation();
		runAction(instance.id, stopping ? 'stop' : 'start');
	}}
>
	{#if stopping}<Stop size={16} weight="fill" />{:else}<Play size={16} weight="fill" />{/if}
</button>
