/** Imágenes que sube la persona (portada e icono). Van como cuerpo crudo: el servidor las valida y las vuelve a codificar. */
import { ApiError } from './errors';

export const MAX_IMAGE = 5 << 20;
/** Cambia al subir o quitar una portada, para que las que ya están en pantalla la vuelvan a pedir. */
export const coverStamp = $state({ n: 0 });

export async function sendImage(url: string, file: File | null): Promise<void> {
	if (file && file.size > MAX_IMAGE) throw new ApiError(400, '> 5 MB', 'invalid');
	const res = await fetch(url, {
		method: file ? 'PUT' : 'DELETE',
		credentials: 'same-origin',
		headers: file ? { 'Content-Type': file.type || 'application/octet-stream' } : {},
		body: file ?? undefined
	});
	if (!res.ok) {
		const body = (await res.json().catch(() => null)) as { error?: { message?: string; code?: string } } | null;
		throw new ApiError(res.status, body?.error?.message ?? res.statusText, body?.error?.code ?? '');
	}
}
