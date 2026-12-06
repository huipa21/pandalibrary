<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { controlIconClass, iconControlClass } from '#lib/catalog/filter-styles.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import FavoritesCount from './FavoritesCount.svelte';
	import FavoritesDialog from './FavoritesDialog.svelte';

	let open = $state(false);
	let trigger = $state<HTMLButtonElement | null>(null);

	async function close() {
		open = false;
		await tick();
		trigger?.focus();
	}

	afterNavigate(() => {
		if (!open) return;
		open = false;
		void tick().then(() => document.getElementById('main-content')?.focus());
	});
</script>

<button
	bind:this={trigger}
	type="button"
	class="{iconControlClass} relative transition-colors"
	aria-haspopup="dialog"
	aria-label={m['ux3.shelves.open_favorites']()}
	title={m['ux3.shelves.open_favorites']()}
	aria-describedby="favorites-count-desc"
	data-testid="favorites-nav-button"
	onclick={() => (open = true)}
>
	<Icon name="star" class={controlIconClass} />
	<FavoritesCount describedBy="favorites-count-desc" testid="favorites-nav-count" />
</button>
<FavoritesDialog {open} onclose={() => void close()} />
