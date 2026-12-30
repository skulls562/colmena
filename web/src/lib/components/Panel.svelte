<script lang="ts">
	/** Una celda del panel: hexágono con su color, título, estado en una palabra y el contenido. */
	import type { Component, Snippet } from 'svelte';

	let {
		id,
		title,
		lead = '',
		hue = 'honey',
		icon: Icon,
		badge = '',
		badgeHue = 'dim',
		wide = false,
		children
	}: {
		id: string;
		title: string;
		lead?: string;
		hue?: string;
		icon: Component<{ size?: number; weight?: 'duotone' }>;
		badge?: string;
		badgeHue?: string;
		wide?: boolean;
		children?: Snippet;
	} = $props();
</script>

<section class="comb-panel" class:wide data-hue={hue} aria-labelledby={id}>
	<header>
		<span class="hex" aria-hidden="true"><Icon size={20} weight="duotone" /></span>
		<div>
			<h2 {id}>{title}</h2>
			{#if lead}<p>{lead}</p>{/if}
		</div>
		{#if badge}<span class="comb-badge" data-hue={badgeHue}>{badge}</span>{/if}
	</header>
	{@render children?.()}
</section>
