import type { TexturesStatus } from './types.ts';

export type WelcomeStep = 'offer' | 'downloading' | 'done' | 'failed';

/** En qué va la pantalla de las texturas originales; `accepted`: ya se pulsó aceptar. */
export function welcomeStep(status: TexturesStatus, accepted: boolean): WelcomeStep {
	if (status.state === 'ready') return 'done';
	if (status.state === 'downloading') return 'downloading';
	return accepted ? 'failed' : 'offer';
}
