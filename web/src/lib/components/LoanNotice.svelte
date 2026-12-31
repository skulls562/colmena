<script lang="ts">
	/** Por qué un préstamo impide encender este servidor y qué se puede hacer. Sin nada que decidir, no sale. */
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { canDownload, loanStop } from '#lib/loans.ts';
	import { can, loans } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import LoanReview from './LoanReview.svelte';

	let { inst }: { inst: Instance } = $props();
	const s = $derived(loans.map[inst.id]);
	const stop = $derived(loanStop(s));
	const owns = $derived(can.owns(inst));
	const busy = $derived(inst.install.status === 'pending' || inst.install.status === 'installing');
	let open = $state(false);
</script>

<!-- Mientras se recibe, el aviso de la instalación ya cuenta qué pasa. -->
{#if s && stop && !(s.state === 'arriving' && busy)}
	<section class="notice" role="status" aria-labelledby="h-loan-{inst.id}">
		<div>
			{#if stop === 'review'}
				<h2 id="h-loan-{inst.id}">{s.author ? t('loan.stop.review', { friend: s.author }) : t('loan.stop.reviewSomeone')}</h2>
				<p class="muted">{t('loan.stop.reviewBody')}</p>
			{:else if s.state === 'arriving'}
				<h2 id="h-loan-{inst.id}">{t('loan.stop.arriving')}</h2>
				<p class="muted">{t('loan.stop.arrivingBody')}</p>
			{:else}
				<h2 id="h-loan-{inst.id}">{t(`loan.stop.${stop}`)}</h2>
				<p class="muted">{t(`loan.stop.${stop}Body`)}</p>
			{/if}
		</div>
		{#if owns && stop === 'review'}<button type="button" class="btn primary" onclick={() => (open = true)}>{t('loan.review')}</button>{/if}
		{#if owns && canDownload(s)}<button type="button" class="btn" onclick={() => api.download({ kind: 'loan', id: inst.id })}>{t('loan.download')}</button>{/if}
	</section>
	<LoanReview bind:open id={inst.id} status={s} />
{/if}

<style>
	.notice {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px 16px;
		flex-wrap: wrap;
		padding: 14px 16px;
		margin-bottom: 14px;
		border: 1px solid var(--rule);
		border-left: 3px solid var(--accent);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.notice > div {
		flex: 1 1 280px;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.notice p {
		font-size: 13px;
		margin-top: 2px;
	}
</style>
