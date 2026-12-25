<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import { pwaState } from '#lib/pwa/state.svelte.ts';
</script>

{#if pwaState.update && !pwaState.dismissed}
	<div class="update" role="status">
		<div class="txt">
			<strong>{t('pwa.updateTitle')}</strong>
			<span class="muted">{t('pwa.updateBody')}</span>
		</div>
		<div class="act">
			<button type="button" class="btn" onclick={() => (pwaState.dismissed = true)}>{t('pwa.later')}</button>
			<button type="button" class="btn primary" onclick={() => pwaState.update?.apply()}>{t('pwa.reload')}</button>
		</div>
	</div>
{/if}

<style>
	/* Por encima de la barra inferior y de las zonas seguras del iPhone. */
	.update {
		position: fixed;
		z-index: var(--z-toast);
		left: max(12px, env(safe-area-inset-left));
		right: max(12px, env(safe-area-inset-right));
		bottom: calc(var(--bottom-nav-h, 0px) + max(12px, env(safe-area-inset-bottom)));
		margin: 0 auto;
		max-width: 520px;
		display: grid;
		gap: 10px;
		padding: 14px 16px;
		border-radius: var(--r-card);
		border: 1px solid var(--edge);
		border-left: 3px solid var(--accent);
		background: var(--card);
		box-shadow: 0 12px 40px rgba(0, 0, 0, 0.5);
		font-size: 14px;
	}
	.txt {
		display: grid;
		gap: 2px;
	}
	.act {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
	}
</style>
