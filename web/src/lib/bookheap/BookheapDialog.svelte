<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { secondaryButton } from '#lib/admin/ui.js';
	import BookheapPage from './BookheapPage.svelte';
	import HeapDialog from './HeapDialog.svelte';

	interface Props {
		open: boolean;
		onclose: () => void;
	}

	let { open, onclose }: Props = $props();
</script>

<HeapDialog {open} id="bh4-dialog" title={m['bh4.title']()} size="heap" {onclose} initialFocus="#bh4-status">
	{#snippet headerActions()}
		<button type="button" class={`${secondaryButton} shrink-0`} data-testid="bh4-dialog-close" onclick={onclose}>
			{m['bh4.dialog.close']()}
		</button>
	{/snippet}
	<BookheapPage />
</HeapDialog>
