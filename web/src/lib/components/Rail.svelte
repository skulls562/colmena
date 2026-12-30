<script lang="ts" generics="K extends string">
	/** Menú de secciones con forma de panal: pestañas en columna, o en fila en pantallas estrechas. */
	import type { Component } from 'svelte';

	let {
		items,
		value,
		label,
		prefix,
		onchange
	}: {
		items: readonly { key: K; label: string; hue: string; icon: Component<{ size?: number; weight?: 'duotone' }> }[];
		value: K;
		label: string;
		/** Las pestañas son `prefix-clave` y controlan `prefix-panel-clave`. */
		prefix: string;
		onchange: (key: K) => void;
	} = $props();

	function key(e: KeyboardEvent, i: number) {
		const n = items.length;
		let next: number;
		if (e.key === 'ArrowRight' || e.key === 'ArrowDown') next = (i + 1) % n;
		else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') next = (i - 1 + n) % n;
		else if (e.key === 'Home') next = 0;
		else if (e.key === 'End') next = n - 1;
		else return;
		e.preventDefault();
		onchange(items[next].key);
		queueMicrotask(() => document.getElementById(`${prefix}-${items[next].key}`)?.focus());
	}
</script>

<!-- En estrecho: una fila hasta cuatro secciones; con más, filas de tres. -->
<div class="comb-rail" role="tablist" aria-label={label} style:--cols={items.length > 4 ? 3 : items.length}>
	{#each items as item, i (item.key)}
		<button type="button" id="{prefix}-{item.key}" role="tab" data-hue={item.hue} aria-selected={value === item.key} aria-controls="{prefix}-panel-{item.key}" tabindex={value === item.key ? 0 : -1} onclick={() => onchange(item.key)} onkeydown={(e) => key(e, i)}>
			<span class="hex" aria-hidden="true"><item.icon size={20} weight="duotone" /></span>
			<span>{item.label}</span>
		</button>
	{/each}
</div>
