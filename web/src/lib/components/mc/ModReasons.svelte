<script lang="ts">
	import { reasonText } from '#lib/minecraft/packmods.ts';

	/** Lista plegable de mods de un modpack con su archivo y, si lo hay, el motivo de estar ahí. */
	let { title, help = '', mods, open = false }: { title: string; help?: string; mods: { name: string; file: string; why?: string; by?: string[] }[]; open?: boolean } = $props();
</script>

<details {open}>
	<summary>{title}</summary>
	{#if help}<p class="muted small">{help}</p>{/if}
	<!-- svelte-ignore a11y_no_noninteractive_tabindex (una lista con barra propia tiene que poder recorrerse con el teclado) -->
	<ul tabindex="0" aria-label={title}>
		{#each mods as m, i (i)}
			{@const why = reasonText(m)}
			<li><span>{m.name}{#if why}<span class="dim small">{' · '}{why}</span>{/if}</span><span class="mono dim small">{m.file}</span></li>
		{/each}
	</ul>
</details>

<style>
	details {
		border-top: 1px solid var(--rule);
	}
	summary {
		cursor: pointer;
		min-height: var(--ctl-h);
		display: list-item;
		align-content: center;
		font-size: 14px;
	}
	p {
		margin: 0 0 6px;
	}
	ul {
		max-height: 260px;
		overflow-y: auto;
		margin: 0 0 10px;
	}
	li {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 2px 16px;
		padding: 6px 0;
		font-size: 14px;
		overflow-wrap: anywhere;
	}
	li > * {
		min-width: 0;
	}
	.small {
		font-size: 12.5px;
	}
</style>
