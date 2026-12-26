<script lang="ts">
	/** Aviso de una línea: si el texto es largo, se ve el principio y se despliega al pulsar. Lo que habla de perder datos sale entero. */
	let { text, tone = 'warn' }: { text: string; tone?: 'warn' | 'bad' } = $props();
	const keep = $derived(text.length <= 70 || /perd|borr|datos|disco|espacio|lost|lose|delet|space|disk/i.test(text));
</script>

{#if keep}
	<p class="note {tone} short" role="status">{text}</p>
{:else}
	<details class="note {tone} short">
		<summary>{text}</summary>
	</details>
{/if}

<style>
	.short {
		margin: 0 0 8px;
		padding: 8px 12px;
		font-size: 13px;
		color: var(--text);
		overflow-wrap: anywhere;
	}
	summary {
		cursor: pointer;
	}
	details:not([open]) summary {
		display: -webkit-box;
		-webkit-line-clamp: 1;
		line-clamp: 1;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}
</style>
