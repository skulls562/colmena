<script lang="ts" module>
	import type { AdminProof } from '#lib/types.ts';

	/** Acción que espera la prueba de identidad: qué decir en el diálogo, qué hacer con la prueba y cómo deshacer si se cancela. */
	export interface ProofPending {
		title?: string;
		lead?: string;
		label?: string;
		danger?: boolean;
		run: (proof: AdminProof) => Promise<void>;
		cancel?: () => void;
	}
</script>

<script lang="ts">
	import { api } from '#lib/api.ts';
	import { session } from '#lib/stores.svelte.ts';
	import ReauthDialog from './ReauthDialog.svelte';

	/**
	 * «Confirma con tu contraseña» listo para usar: quien lo monta llama a `ask({...})` y, si la persona confirma, se ejecuta `run(proof)`.
	 * Un solo sitio para todas las acciones que piden la contraseña de quien actúa (usuarios, roles, verificación obligatoria...).
	 */
	let proofOpen = $state(false);
	let needsCode = $state(false);
	let pending = $state.raw<ProofPending | null>(null);

	/** Abre el diálogo. Pregunta de nuevo a `/api/me` si hay verificación en dos pasos: pudo activarse tras iniciar sesión. */
	export async function ask(p: ProofPending): Promise<void> {
		try {
			session.user = await api.me();
		} catch {
			// Sin respuesta nos quedamos con lo último que sabíamos; el servidor corrige el campo si hace falta.
		}
		needsCode = !!session.user?.totp.enabled;
		pending = p;
		proofOpen = true;
	}
</script>

<ReauthDialog
	bind:open={proofOpen}
	title={pending?.title}
	lead={pending?.lead}
	submitLabel={pending?.label}
	danger={pending?.danger}
	{needsCode}
	run={(proof) => (pending ? pending.run(proof) : Promise.resolve())}
	oncancel={() => pending?.cancel?.()}
/>
