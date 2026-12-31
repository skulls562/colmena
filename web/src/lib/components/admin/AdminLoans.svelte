<script lang="ts">
	// Permitir que las cuentas se presten servidores con gente de fuera (solo la cuenta dueña): viene apagado.
	import HandWaving from 'phosphor-svelte/lib/HandWaving';
	import Panel from '#lib/components/Panel.svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, refreshLoans, toast } from '#lib/stores.svelte.ts';

	let on = $state<boolean | null>(null);
	let busy = $state(false);
	let error = $state('');

	$effect(() => {
		api.getLoansSetting().then((r) => (on = r.on), (e) => (error = errorMessage(e)));
	});

	async function toggle(e: Event & { currentTarget: HTMLInputElement }) {
		const box = e.currentTarget;
		busy = true;
		error = '';
		try {
			on = (await api.putLoansSetting(box.checked)).on;
			toast(t('settings.saved'));
			await refreshLoans();
		} catch (er) {
			box.checked = !box.checked;
			error = errorMessage(er);
		} finally {
			busy = false;
		}
	}
</script>

<Panel id="h-loans" title={t('loan.adminTitle')} icon={HandWaving} hue="orchid" badge={t('loan.beta')} badgeHue="orchid">
	<p class="muted lead">{t('loan.adminLead')}</p>
	<p class="note warn" role="note">{t('loan.adminRisk')}</p>
	{#if on !== null}
		<label class="check"><input type="checkbox" checked={on} disabled={busy} onchange={toggle} />{t('loan.adminLabel')}</label>
	{/if}
	{#if error}<p class="err" role="alert">{error}</p>{/if}
</Panel>

<style>
	.lead {
		font-size: 14px;
		margin-bottom: 6px;
	}
</style>
