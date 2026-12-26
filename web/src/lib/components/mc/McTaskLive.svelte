<!-- Refero: sin bloque copiado (usa .progress y .note de app.css). -->
<script lang="ts">
	import { t, tTaskStep } from '#lib/i18n/index.ts';
	import { taskPercent } from '#lib/tasks.ts';
	import type { Task } from '#lib/types.ts';

	/** Tareas de Minecraft de esta instancia que siguen en marcha; vacío no pinta nada. */
	let { tasks }: { tasks: Task[] } = $props();
</script>

<!-- La región existe siempre para que el lector de pantalla anuncie cuando aparece algo. -->
<div class="live" role="status" aria-live="polite">
	{#each tasks as task (task.id)}
		{@const pct = taskPercent(task)}
		<div class="note task">
			<p>{t('mc.task.live', { step: tTaskStep(task) || t('mc.task.working') })}</p>
			<div class="progress" aria-hidden="true"><i style="width:{pct ?? 8}%"></i></div>
			{#if pct !== null}<span class="mono small">{pct} %</span>{/if}
		</div>
	{/each}
</div>

<style>
	.task {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		overflow-wrap: anywhere;
		gap: 6px;
	}
	.small {
		font-size: 13px;
	}
</style>
