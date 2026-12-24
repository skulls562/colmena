<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import type { InstallStatus, InstanceState } from '#lib/types.ts';

	let { state, install = 'ready' }: { state: InstanceState; install?: InstallStatus } = $props();
	// Mientras instala o si falló, eso importa más que «detenida».
	const key = $derived(
		install === 'pending' || install === 'installing' ? 'state.installing' : install === 'failed' ? 'state.installFailed' : (`state.${state}` as const)
	);
	const tone = $derived(install === 'failed' ? 'crashed' : install === 'ready' ? state : 'starting');
	const pulse = $derived(tone === 'starting' || state === 'stopping');
</script>

<span class="st" data-state={tone}>
	<span class="bar" class:pulse></span>
	{t(key)}
</span>

<style>
	.st {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		font-size: 13px;
		color: var(--muted);
		white-space: nowrap;
	}
	.bar {
		width: 3px;
		height: 14px;
		border-radius: 2px;
		background: var(--state);
		flex: none;
	}
	[data-state='running'] {
		color: #6fd6a3;
	}
	[data-state='crashed'] {
		color: var(--bad-text);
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
