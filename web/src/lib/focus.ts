/** Adjunto de Svelte (`{@attach}`): al abrirse un diálogo, el foco va al título (un lector de pantalla lo lee) y la siguiente tecla llega al primer control. */
export function focusHeading(node: HTMLElement) {
	node.tabIndex = -1;
	node.focus({ preventScroll: true });
}
