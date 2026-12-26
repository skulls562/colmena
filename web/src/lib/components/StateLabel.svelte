<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import type { InstallStatus, InstanceState } from '#lib/types.ts';

	let { state, install = 'ready', asleep = false }: { state: InstanceState; install?: InstallStatus; asleep?: boolean } = $props();
	const dormant = $derived(asleep && state === 'stopped' && install === 'ready');
	// Mientras instala o si falló, eso importa más que «detenida».
	const key = $derived(
		install === 'pending' || install === 'installing' ? 'state.installing' : install === 'failed' ? 'state.installFailed' : dormant ? 'state.asleep' : (`state.${state}` as const)
	);
	const tone = $derived(install === 'failed' ? 'crashed' : install === 'ready' ? (dormant ? 'asleep' : state) : 'starting');
	const pulse = $derived(tone === 'starting' || state === 'stopping');
</script>

<span class="st" data-state={tone}>
	<span class="bar" class:pulse></span>
	{t(key)}
</span>

<style>
	/* Refero 5b6fe855-d622-4ed8-a989-5062996487dd – IFTTT: «Outcome badge» (etiqueta redondeada del color de su estado). */
	.st {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		padding: 3px 12px 3px 10px;
		border-radius: var(--r-ctl);
		background: color-mix(in srgb, var(--state) 18%, transparent);
		font-size: 13px;
		font-weight: 700;
		color: var(--text);
		white-space: nowrap;
	}
	.bar {
		width: 9px;
		height: 9px;
		border-radius: 2px;
		background: var(--state);
		flex: none;
	}
	[data-state='stopped'] {
		background: var(--control);
		color: var(--muted);
	}
	/* Dormido: apagado pero atento. Ni el gris de «detenida» ni el verde de «en marcha». */
	[data-state='asleep'] {
		--state: #8c7ae6;
		background: color-mix(in srgb, var(--state) 22%, transparent);
	}
	@keyframes breathe {
		50% {
			opacity: 0.35;
		}
	}
	.pulse {
		animation: breathe 1.2s var(--ease) infinite;
	}
</style>
