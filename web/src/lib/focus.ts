/** Adjunto de Svelte (`{@attach}`): al abrirse un diálogo, el foco va al título (un lector de pantalla lo lee) y la siguiente tecla llega al primer control. */
export function focusHeading(node: HTMLElement) {
	node.tabIndex = -1;
	node.focus({ preventScroll: true });
}

/** Adjunto de Svelte: el primer campo de una pantalla de entrada arranca con el foco. */
export function focusFirst(node: HTMLElement) {
	node.focus({ preventScroll: true });
}
