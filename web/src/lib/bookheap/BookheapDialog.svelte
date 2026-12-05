<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import BookheapPage from './BookheapPage.svelte';
	import HeapDialog from './HeapDialog.svelte';

	interface Props {
		open: boolean;
		onclose: () => void;
	}

	let { open, onclose }: Props = $props();
</script>

<HeapDialog
	{open}
	id="bh4-dialog"
	title={m['bh4.title']()}
	size="heap"
	{onclose}
	initialFocus="#bh4-status"
	closeTestId="bh4-dialog-close"
>
	<BookheapPage />
</HeapDialog>
