<script lang="ts">
	import { chooseLocale, getLocale, LOCALES, t, type Locale } from '#lib/i18n/index.ts';

	let { id = 'lang' }: { id?: string } = $props();
	const current = getLocale();

	function change(e: Event) {
		const v = (e.currentTarget as HTMLSelectElement).value as Locale;
		if (v !== current) chooseLocale(v);
	}
</script>

<div class="field">
	<label for={id}>{t('lang.label')}</label>
	<select {id} class="input" value={current} onchange={change} aria-describedby="{id}-help">
		{#each LOCALES as l (l)}<option value={l}>{t(`lang.${l}`)}</option>{/each}
	</select>
	<p id="{id}-help" class="hint">{t('lang.help')}</p>
</div>
