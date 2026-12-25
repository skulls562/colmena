<script lang="ts">
	import { t } from '#lib/i18n/index.ts';

	/**
	 * Aviso de un `429 too_many_requests`: los segundos que faltan, y el botón para reintentar a mano cuando acabe.
	 * Lo que se lee en voz alta es el aviso de arriba y el de «ya puedes»: la cuenta atrás visible no se anuncia cada segundo.
	 */
	let { left, total, onretry, auto = true }: { left: number; total: number; onretry: () => void; auto?: boolean } = $props();
	let announced = $state('');
	$effect(() => {
		announced = left > 0 ? t('rate.wait', { n: total }) : t('rate.done');
	});
</script>

<div class="note warn rate" data-rate-note>
	<p aria-hidden="true">{t('rate.wait', { n: left })}</p>
	<p class="sr-only" role="status">{announced}</p>
	{#if auto}<p class="hint">{t('rate.auto')}</p>{/if}
	<button class="btn sm" onclick={onretry} disabled={left > 0}>{t('rate.again')}</button>
</div>

<style>
	.rate {
		display: grid;
		gap: 8px;
		justify-items: start;
	}
</style>
