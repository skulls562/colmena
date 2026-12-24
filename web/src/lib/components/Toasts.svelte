<script lang="ts">
	import { dismissToast, toasts } from '#lib/stores.svelte.ts';
	import { t } from '#lib/i18n/index.ts';
</script>

<div class="region" role="status" aria-live="polite">
	{#each toasts.list as x (x.id)}
		<div class="toast" data-kind={x.kind}>
			<span>{x.text}</span>
			<button class="btn ghost sm" onclick={() => dismissToast(x.id)} aria-label={t('common.close')}>{t('common.close')}</button>
		</div>
	{/each}
</div>

<style>
	.region {
		position: fixed;
		z-index: var(--z-toast);
		right: 16px;
		bottom: 16px;
		display: grid;
		gap: 8px;
		width: min(380px, calc(100vw - 32px));
		pointer-events: none;
	}
	.toast {
		pointer-events: auto;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		padding: 10px 10px 10px 14px;
		border-radius: var(--r-card);
		border: 1px solid var(--edge);
		border-left: 3px solid var(--accent);
		background: var(--card);
		font-size: 14px;
		box-shadow: 0 12px 40px rgba(0, 0, 0, 0.5);
	}
	.toast[data-kind='error'] {
		border-left-color: var(--bad);
	}
</style>
