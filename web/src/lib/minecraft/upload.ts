/** Subida de plugins y mods propios. Los límites son los del servidor (`internal/mc/content/upload.go`). */
import { ApiError } from '../errors';

export const MAX_FILES = 50;
const MAX_FILE = 512 * 1024 * 1024;
const MAX_TOTAL = 1024 * 1024 * 1024;

export type UploadProblem = 'none' | 'type' | 'many' | 'big';
export interface UploadContentOptions {
	/** Cambia el que ya hubiera con el mismo nombre de plugin o mod. */
	replace?: boolean;
	/** Instala aunque sea solo para el cliente o para otro cargador. */
	force?: boolean;
}

export function checkContentFiles(files: { name: string; size: number }[]): UploadProblem | null {
	if (!files.length) return 'none';
	if (files.some((f) => !/\.(jar|zip)$/i.test(f.name))) return 'type';
	if (files.length > MAX_FILES) return 'many';
	if (files.some((f) => f.size > MAX_FILE) || files.reduce((n, f) => n + f.size, 0) > MAX_TOTAL) return 'big';
	return null;
}

/** Lo que se arregla preguntando y volviendo a enviar; `null` si el error solo se explica. */
export function uploadQuestion(e: unknown): 'replace' | 'force' | null {
	if (!(e instanceof ApiError) || e.status !== 409) return null;
	if (e.field === 'replace') return 'replace';
	return e.code === 'client_only' || e.code === 'wrong_loader' ? 'force' : null;
}
