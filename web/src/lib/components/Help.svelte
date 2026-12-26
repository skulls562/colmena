<script lang="ts">
	// Explicación larga detrás de un «?»: botón con etiqueta que abre una burbuja nativa (popover): sirve con toque,
	// teclado y ratón, se cierra con Esc o tocando fuera, y se coloca sin salirse de la pantalla.
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/index.ts';

	let { topic, text = '', children }: { topic: string; text?: string; children?: Snippet } = $props();
	const id = $props.id();
	let btn: HTMLButtonElement;
	let pop: HTMLDivElement;
	let open = $state(false);

	function place() {
		const r = btn.getBoundingClientRect();
		const vw = document.documentElement.clientWidth;
		const w = pop.offsetWidth;
		const h = pop.offsetHeight;
		const below = r.bottom + 6;
		pop.style.left = `${Math.max(8, Math.min(r.left + r.width / 2 - w / 2, vw - w - 8))}px`;
		pop.style.top = `${below + h > innerHeight - 8 ? Math.max(8, r.top - h - 6) : below}px`;
	}
	// Al desplazar la página la burbuja dejaría de estar junto a su botón: se cierra.
	$effect(() => {
		if (!open) return;
		const close = () => pop.hidePopover();
		addEventListener('scroll', close, { passive: true });
		addEventListener('resize', close);
		return () => {
			removeEventListener('scroll', close);
			removeEventListener('resize', close);
		};
	});
</script>

<button bind:this={btn} type="button" class="help" popovertarget={id} aria-label={t('help.about', { topic })}>?</button>
<div
	bind:this={pop}
	{id}
	popover="auto"
	role="note"
	class="help-pop"
	ontoggle={(e) => {
		open = e.newState === 'open';
		if (open) place();
	}}
>
	{#if children}{@render children()}{:else}<p>{text}</p>{/if}
</div>

<style>
	.help {
		position: relative;
		flex: none;
		display: inline-grid;
		place-items: center;
		width: 22px;
		height: 22px;
		padding: 0;
		border: 1px solid var(--edge);
		border-radius: 50%;
		background: transparent;
		color: var(--muted);
		font: 700 13px/1 var(--font);
		cursor: pointer;
		vertical-align: middle;
	}
	/* El círculo es pequeño; el área que se toca, no. */
	.help::after {
		content: '';
		position: absolute;
		inset: -10px;
	}
	.help:hover {
		color: var(--text);
		border-color: var(--edge-hover);
	}
	.help-pop {
		position: fixed;
		inset: auto;
		margin: 0;
		width: max-content;
		max-width: min(300px, calc(100vw - 16px));
		max-height: calc(100dvh - 16px);
		overflow: auto;
		overscroll-behavior: none;
		padding: 10px 12px;
		border: 1px solid var(--edge);
		border-radius: var(--r-card);
		background: var(--card);
		color: var(--text);
		box-shadow: var(--shadow-card);
		font: 400 13px/1.5 var(--font);
		text-align: left;
		letter-spacing: normal;
		text-transform: none;
		white-space: normal;
		overflow-wrap: anywhere;
	}
	.help-pop :global(p + p) {
		margin-top: 6px;
	}
</style>
