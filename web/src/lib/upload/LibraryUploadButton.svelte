<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import UploadDialog from '#lib/upload/UploadDialog.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, primaryIconControlClass } from '#lib/catalog/filter-styles.js';
	import { siteStatus } from '#lib/shell/site-status.svelte.js';

	interface Props {
		libraryId: number;
		/** Public-library readers submit for review; everyone else uploads directly. */
		submitForReview?: boolean;
		onuploaded?: () => void;
	}

	let { libraryId, submitForReview = false, onuploaded }: Props = $props();
	let open = $state(false);

	const label = $derived(submitForReview ? m['upload.open_submit']() : m['upload.open']());
	const disabled = $derived(siteStatus.maintenance.enabled);
	const title = $derived(disabled ? m['upload.dialog.error_maintenance']() : label);

	function close() {
		open = false;
		onuploaded?.();
	}
</script>

<button
	type="button"
	class={primaryIconControlClass}
	aria-label={label}
	{title}
	{disabled}
	onclick={() => (open = true)}
	data-testid="library-upload-button"
>
	<Icon name="upload" class={controlIconClass} />
</button>

<UploadDialog
	{open}
	onclose={close}
	{libraryId}
	title={submitForReview ? m['upload.submit_title']() : m['upload.title']()}
	description={submitForReview ? m['upload.submit_description']() : m['upload.description']()}
/>
