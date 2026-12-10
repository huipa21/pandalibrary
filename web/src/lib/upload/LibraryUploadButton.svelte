<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import UploadDialog from '#lib/upload/UploadDialog.svelte';

	interface Props {
		libraryId: number;
		/** Public-library readers submit for review; everyone else uploads directly. */
		submitForReview?: boolean;
		onuploaded?: () => void;
	}

	let { libraryId, submitForReview = false, onuploaded }: Props = $props();
	let open = $state(false);

	function close() {
		open = false;
		onuploaded?.();
	}
</script>

<button
	type="button"
	class="inline-flex items-center gap-1.5 rounded-md bg-emerald-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-emerald-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
	onclick={() => (open = true)}
	data-testid="library-upload-button"
>
	<svg aria-hidden="true" viewBox="0 0 20 20" class="size-4" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M10 13V3m0 0L6 7m4-4l4 4M3 13v2a2 2 0 002 2h10a2 2 0 002-2v-2" /></svg>
	{submitForReview ? m['upload.open_submit']() : m['upload.open']()}
</button>

<UploadDialog
	{open}
	onclose={close}
	{libraryId}
	title={submitForReview ? m['upload.submit_title']() : m['upload.title']()}
	description={submitForReview ? m['upload.submit_description']() : m['upload.description']()}
/>
