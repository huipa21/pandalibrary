<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import BookheapPage from './BookheapPage.svelte';
	import HeapDialog from './HeapDialog.svelte';
	import type { HeapMode } from './api.js';

	interface Props {
		open: boolean;
		onclose: () => void;
		/** `personal` shows the viewer's private staging heap instead of the public one. */
		mode?: HeapMode;
	}

	let { open, onclose, mode = 'public' }: Props = $props();
</script>

<HeapDialog
	{open}
	id="bh4-dialog"
	title={mode === 'personal' ? m['catalog.private_shelf.heap_title']() : m['bh4.title']()}
	size="heap"
	{onclose}
	initialFocus="#bh4-status"
	closeTestId="bh4-dialog-close"
>
	<BookheapPage {mode} />
</HeapDialog>
