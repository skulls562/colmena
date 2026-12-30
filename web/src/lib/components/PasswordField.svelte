<script lang="ts">
	import { t } from '#lib/i18n/index.ts';

	/** Campo de contraseña con «Mostrar». */
	let {
		id,
		value = $bindable(''),
		show = $bindable(false),
		autocomplete = 'current-password',
		invalid = false,
		describedby
	}: {
		id: string;
		value?: string;
		show?: boolean;
		autocomplete?: 'current-password' | 'new-password';
		invalid?: boolean;
		describedby?: string;
	} = $props();
</script>

<div class="pw">
	<input {id} class="input" type={show ? 'text' : 'password'} bind:value {autocomplete} aria-invalid={invalid ? 'true' : undefined} aria-describedby={describedby} />
	<button type="button" class="btn sm ghost" aria-pressed={show} aria-controls={id} onclick={() => (show = !show)}>{show ? t('auth.hide') : t('auth.show')}</button>
</div>

<style>
	.pw {
		display: flex;
		gap: 6px;
	}
	.input {
		flex: 1;
		min-width: 0;
	}
</style>
