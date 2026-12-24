/** El servidor todavía no tiene esa ruta (`404`) o la marca como no implementada (`501`): la pantalla dice «Llega pronto» en vez de enseñar un error. */
export const isSoon = (e: unknown): boolean => {
	const status = (e as { status?: number } | null)?.status;
	return status === 404 || status === 501;
};
