<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import EmptyState from './EmptyState.svelte';
</script>

<!-- Sin datos inventados: la lista de jugadores, los permitidos y los bloqueos dependen de la plantilla de cada juego. -->
<EmptyState title={t('players.title')} body={t('players.body')} />
