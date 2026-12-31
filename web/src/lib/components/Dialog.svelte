<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		open = $bindable(false),
		label,
		onclose,
		children,
		align = 'center',
		wide = false,
		locked = false
	}: { open: boolean; label: string; onclose?: () => void; children: Snippet; align?: 'center' | 'top' | 'bottom'; wide?: boolean; locked?: boolean } = $props();

	let el: HTMLDialogElement;

	$effect(() => {
		if (!el) return;
		if (open && !el.open) el.showModal();
	});
	// Se cierra antes de quitar el contenido: si no, el foco ya no está dentro y el navegador no lo devuelve a quien abrió.
	$effect.pre(() => {
		if (!open && el?.open) el.close();
	});

	function onBackdrop(e: MouseEvent) {
		if (!locked && e.target === el) open = false;
	}
</script>

<!-- <dialog> nativo: atrapa el foco y cierra con Esc sin código extra. -->
<dialog
	bind:this={el}
	aria-label={label}
	class:top={align === 'top'}
	class:bottom={align === 'bottom'}
	class:wide
	oncancel={(e) => {
		if (locked) e.preventDefault();
	}}
	onclose={() => {
		open = false;
		onclose?.();
	}}
	onclick={onBackdrop}
>
	{#if open}{@render children()}{/if}
</dialog>

<style>
	dialog {
		padding: 0;
		border: 1px solid var(--edge);
		border-radius: var(--r-frame);
		background: var(--card);
		color: var(--text);
		width: min(480px, calc(100vw - 28px));
		max-height: calc(100dvh - 40px);
		overflow: auto;
		overscroll-behavior: none;
		box-shadow: 0 24px 80px rgba(0, 0, 0, 0.6);
	}
	dialog.wide {
		width: min(760px, calc(100vw - 28px));
	}
	dialog.top {
		margin-top: 12vh;
		width: min(560px, calc(100vw - 28px));
	}
	/* Hoja pegada abajo (móvil). */
	dialog.bottom {
		width: 100%;
		max-width: 100%;
		margin-bottom: 0;
		border-radius: var(--r-card) var(--r-card) 0 0;
	}
	/* Refero 96a95e41-7c23-4cf7-85fd-2485e62dbe26 – Linear: el fondo queda atenuado y borroso mientras el diálogo está abierto. */
	dialog::backdrop {
		background: rgba(4, 5, 8, 0.66);
		backdrop-filter: blur(4px);
		-webkit-backdrop-filter: blur(4px);
	}
	@media (prefers-reduced-transparency: reduce) {
		dialog::backdrop {
			backdrop-filter: none;
			background: rgba(4, 5, 8, 0.86);
		}
	}
	@media (prefers-reduced-motion: no-preference) {
		dialog[open] {
			animation: pop 150ms var(--ease);
		}
		@keyframes pop {
			from {
				opacity: 0;
				transform: translateY(6px) scale(0.99);
			}
		}
	}
</style>
