<script lang="ts">
	import { textParagraphs } from '#lib/minecraft/assistant.ts';

	/**
	 * Lo que escribió el modelo, como TEXTO PLANO no confiable. Svelte escapa cada trozo: una etiqueta HTML se ve como letras, un enlace
	 * Markdown queda como está y nada se vuelve enlace ni se ejecuta. Solo se dibujan **negritas** y `código`, como elementos propios.
	 */
	let { text }: { text: string } = $props();
	const paragraphs = $derived(textParagraphs(text));
</script>

<div class="txt">
	{#each paragraphs as p, i (i)}
		<p>{#each p as s, j (j)}{#if s.kind === 'bold'}<strong>{s.text}</strong>{:else if s.kind === 'code'}<code class="mono">{s.text}</code>{:else}{s.text}{/if}{/each}</p>
	{/each}
</div>

<style>
	.txt {
		display: grid;
		gap: 10px;
		min-width: 0;
	}
	p {
		margin: 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		font-size: 14.5px;
		line-height: 1.6;
		color: var(--text);
	}
	strong {
		font-weight: 600;
	}
	code {
		font-size: 12.5px;
		padding: 1px 5px;
		border: 1px solid var(--edge);
		border-radius: 4px;
		background: var(--canvas);
	}
</style>
