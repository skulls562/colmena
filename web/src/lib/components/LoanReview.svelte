<script lang="ts">
	/** Decidir qué programas de los que mandó otra persona entran en el servidor. Nada viene marcado. */
	import { untrack } from 'svelte';
	import { api } from '#lib/api.ts';
	import { formatBytes } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { approvals, ifRejected } from '#lib/loans.ts';
	import { errorMessage, refreshLoans, toast } from '#lib/stores.svelte.ts';
	import type { LoanStatus } from '#lib/types.ts';
	import Dialog from './Dialog.svelte';

	let { open = $bindable(false), id, status }: { open: boolean; id: string; status: LoanStatus } = $props();
	let picked = $state<Record<string, boolean>>({});
	let busy = $state(false);
	let error = $state('');
	// Lo que se está mirando: si la lista cambia debajo, el servidor rechaza lo marcado en vez de poner otra cosa.
	let items = $state<LoanStatus['review']>([]);
	$effect(() => {
		if (!open) return;
		// Solo al abrir: el sondeo trae la misma lista cada poco y borraría lo marcado.
		untrack(() => {
			items = status.review;
			picked = {};
			error = '';
		});
	});
	const chosen = $derived(approvals(items, new Set(Object.keys(picked).filter((p) => picked[p]))));
	const title = $derived(t('loan.reviewTitle', { friend: status.author ?? '' }));

	async function apply(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		error = '';
		try {
			await api.reviewLoan(id, chosen);
			toast(t('loan.reviewed'));
			open = false;
		} catch (er) {
			error = errorMessage(er);
		} finally {
			busy = false;
			await refreshLoans();
		}
	}
</script>

<Dialog bind:open label={title} wide>
	<form class="box" onsubmit={apply}>
		<h2>{title}</h2>
		<p>{t('loan.reviewLead')}</p>
		<p class="muted">{t('loan.reviewUnsure')}</p>
		<div class="bulk">
			<button type="button" class="btn sm" onclick={() => (picked = Object.fromEntries(items.map((i) => [i.path, true])))}>{t('loan.all')}</button>
			<button type="button" class="btn sm" onclick={() => (picked = {})}>{t('loan.none')}</button>
		</div>
		<ul>
			{#each items as i (i.path)}
				<li>
					<label>
						<input type="checkbox" checked={!!picked[i.path]} onchange={(e) => (picked = { ...picked, [i.path]: e.currentTarget.checked })} />
						<span class="txt">
							<strong class="mono">{i.path}</strong>
							<span class="muted">{t(`loan.kind.${i.kind}`)} · {t(`loan.change.${i.change}`)}{#if i.change !== 'removed'}{' '}· {formatBytes(i.size)}{/if}</span>
							<span class="muted">{t(ifRejected(i))}{#if i.kind === 'secret'}{' '}{t('loan.secretNote')}{/if}</span>
						</span>
					</label>
				</li>
			{/each}
		</ul>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		<div class="acts">
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
			<button class="btn primary" disabled={busy}>{chosen.length ? t('loan.apply', { n: chosen.length }) : t('loan.applyNone')}</button>
		</div>
	</form>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 12px;
		padding: 20px;
	}
	p {
		margin: 0;
		max-width: 68ch;
	}
	.bulk,
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.acts {
		justify-content: flex-end;
	}
	ul {
		display: grid;
		gap: 6px;
		max-height: min(50vh, 420px);
		margin: 0;
		padding: 0;
		overflow-y: auto;
		list-style: none;
	}
	li {
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
	}
	label {
		display: flex;
		align-items: flex-start;
		gap: 12px;
		padding: 10px 12px;
		cursor: pointer;
	}
	input {
		width: 18px;
		height: 18px;
		margin-top: 2px;
		flex: none;
		accent-color: var(--accent);
	}
	.txt {
		display: grid;
		gap: 2px;
		min-width: 0;
		font-size: 13px;
		overflow-wrap: anywhere;
	}
	.txt strong {
		font-size: 14px;
		font-weight: 500;
	}
</style>
