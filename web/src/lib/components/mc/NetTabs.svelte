<script lang="ts">
	/** Pestañas accesibles (flechas, Inicio, Fin) con la misma barra segmentada del resto. El panel lo pinta quien lo usa con `role="tabpanel"`. */
	let {
		items,
		value = $bindable(),
		label,
		prefix
	}: { items: { key: string; label: string; badge?: string; badgeLabel?: string }[]; value: string; label: string; prefix: string } = $props();

	let list: HTMLDivElement | undefined = $state();

	function key(e: KeyboardEvent, i: number) {
		const last = items.length - 1;
		const to = e.key === 'ArrowRight' ? (i === last ? 0 : i + 1) : e.key === 'ArrowLeft' ? (i === 0 ? last : i - 1) : e.key === 'Home' ? 0 : e.key === 'End' ? last : -1;
		if (to < 0) return;
		e.preventDefault();
		value = items[to].key;
		list?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[to]?.focus();
	}
</script>

<div class="seg tabs" role="tablist" aria-label={label} bind:this={list}>
	{#each items as it, i (it.key)}
		<button
			id="{prefix}-{it.key}"
			class="btn"
			class:on={value === it.key}
			role="tab"
			aria-selected={value === it.key}
			aria-controls="{prefix}-panel"
			tabindex={value === it.key ? 0 : -1}
			onclick={() => (value = it.key)}
			onkeydown={(e) => key(e, i)}
		>
			{it.label}{#if it.badge}<span class="pill" aria-hidden="true">{it.badge}</span>{#if it.badgeLabel}<span class="sr-only"> {it.badgeLabel}</span>{/if}{/if}
		</button>
	{/each}
</div>

<style>
	.tabs {
		flex-wrap: wrap;
	}
	.pill {
		margin-left: 8px;
		min-width: 20px;
		padding: 0 6px;
		border-radius: 10px;
		background: color-mix(in srgb, var(--ready) 16%, transparent);
		color: var(--ready);
		font-size: 12px;
		line-height: 20px;
		font-family: var(--mono);
	}
</style>
