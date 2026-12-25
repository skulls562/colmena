import type { UpdateHandle } from './register';

/** Hay una versión nueva esperando. Solo se muestra un aviso: aplicar la actualización exige un clic. */
export const pwaState = $state<{ update: UpdateHandle | null; dismissed: boolean }>({ update: null, dismissed: false });
