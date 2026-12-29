<script lang="ts">
	// La foto de una cuenta, o el muñeco de siempre. Sin userId es la propia.
	import UserCircle from 'phosphor-svelte/lib/UserCircle';

	let { at = 0, userId = '', size = 24 }: { at?: number; userId?: string; size?: number } = $props();
	const src = $derived(`/api/${userId ? `users/${encodeURIComponent(userId)}` : 'me'}/avatar?v=${at}`);
</script>

{#if at}
	<img {src} alt="" width={size} height={size} />
{:else}
	<UserCircle {size} />
{/if}

<style>
	img {
		flex: none;
		border-radius: var(--r-tile);
		vertical-align: middle;
	}
</style>
