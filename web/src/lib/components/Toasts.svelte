<script lang="ts">
	import { dismissToast, pauseToast, resumeToast, toasts, type Toast } from '#lib/stores.svelte.ts';
	import { t } from '#lib/i18n/index.ts';
</script>

<!-- Las dos zonas existen siempre: un lector de pantalla solo anuncia lo que entra en una zona que ya estaba. -->
<div class="region">
	<div class="list" role="status" aria-live="polite">{@render items('info')}</div>
	<div class="list" role="alert" aria-atomic="false">{@render items('error')}</div>
</div>

{#snippet items(kind: Toast['kind'])}
	{#each toasts.list.filter((x) => x.kind === kind) as x (x.id)}
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div class="toast" data-kind={x.kind} onpointerenter={() => pauseToast(x.id)} onpointerleave={() => resumeToast(x.id)} onfocusin={() => pauseToast(x.id)} onfocusout={() => resumeToast(x.id)}>
			<span>{x.text}</span>
			<button class="btn ghost sm" onclick={() => dismissToast(x.id)} aria-label={t('common.close')}>{t('common.close')}</button>
		</div>
	{/each}
{/snippet}

<style>
	.region {
		position: fixed;
		z-index: var(--z-toast);
		right: 16px;
		/* --bottom-nav-h es la barra general del móvil (0 en pantallas anchas). */
		bottom: calc(16px + var(--section-bar, 0px) + var(--bottom-nav-h, 0px) + env(safe-area-inset-bottom));
		display: grid;
		gap: 8px;
		width: min(380px, calc(100vw - 32px));
		pointer-events: none;
	}
	/* Un servidor de Minecraft tiene además su barra de secciones. */
	@media (min-width: 721px) and (max-width: 900px) {
		:global(:root:has(.page.mc)) .region {
			--section-bar: 57px;
		}
	}
	.list {
		display: grid;
		gap: 8px;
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
