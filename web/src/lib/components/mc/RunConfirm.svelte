<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import { cancelPending, confirmPending, confirmState, hasPending } from '#lib/minecraft/runflow.svelte.ts';
	import CommandConfirm from '../CommandConfirm.svelte';

	/** Un solo diálogo para todas las acciones peligrosas de la instancia: enseña el comando exacto y, al confirmar, manda ese mismo texto. */
	$effect(() => {
		if (!confirmState.open && hasPending()) cancelPending();
	});
</script>

<CommandConfirm bind:open={confirmState.open} title={confirmState.title} command={confirmState.command} warning={confirmState.warning} confirmLabel={t('mc.console.run')} onconfirm={confirmPending} />
