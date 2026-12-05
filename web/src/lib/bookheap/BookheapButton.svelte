<script lang="ts">
	import { tick } from 'svelte';
	import { afterNavigate } from '$app/navigation';
	import * as m from '#lib/paraglide/messages.js';
	import { controlIconClass, iconControlClass } from '#lib/catalog/filter-styles.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import BookheapCount from './BookheapCount.svelte';
	import BookheapDialog from './BookheapDialog.svelte';

	let open = $state(false);

	afterNavigate(() => {
		if (!open) return;
		open = false;
		// Heap entries open books and libraries, so the header trigger must not keep focus.
		void tick().then(() => document.getElementById('main-content')?.focus());
	});
</script>

<button
	type="button"
	class="{iconControlClass} relative transition-colors"
	aria-haspopup="dialog"
	aria-label={m['bh4.nav.open']()}
	title={m['bh4.nav.bookheap']()}
	data-testid="bh4-nav-button"
	aria-describedby="bh4-nav-count-desc"
	onclick={() => (open = true)}
>
	<Icon name="inbox" class={controlIconClass} />
	<BookheapCount />
</button>
<BookheapDialog {open} onclose={() => (open = false)} />
