<script lang="ts">
	import { tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import UploadDialog from './UploadDialog.svelte';
	import type { HeapMode } from './api.js';
	import { controlIconClass, iconControlClass } from '#lib/catalog/filter-styles.js';

	interface Props {
		mode?: HeapMode;
		/** Accessible name and tooltip; defaults to the public Bookheap upload label. */
		label?: string;
		testid?: string;
		/** Overrides the default icon-control frame classes. */
		className?: string;
	}

	let { mode = 'public', label, testid, className }: Props = $props();

	let open = $state(false);
	let trigger = $state<HTMLButtonElement | null>(null);

	async function close() {
		open = false;
		await tick();
		trigger?.focus();
	}
</script>

<button
	bind:this={trigger}
	type="button"
	class={className ?? `${iconControlClass} transition-colors`}
	aria-haspopup="dialog"
	aria-label={label ?? m['bh3.button']()}
	title={label ?? m['bh3.button']()}
	data-testid={testid}
	onclick={() => (open = true)}
>
	<svg aria-hidden="true" viewBox="0 0 20 20" class={controlIconClass} fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">
		<path d="M10 13V3m0 0L6 7m4-4l4 4M3 13v2a2 2 0 002 2h10a2 2 0 002-2v-2" />
	</svg>
</button>
<UploadDialog {open} mode={mode} onclose={() => void close()} />
