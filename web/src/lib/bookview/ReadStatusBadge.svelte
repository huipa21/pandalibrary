<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { offlineStatus } from '#lib/sync/client.js';
	import { bookState } from './book-states.svelte.js';
	import StatusIcon from './StatusIcon.svelte';
	import { readStatusLabel, statusTone } from './user-book.js';

	let {
		bookId,
		size = 'md',
		class: className = ''
	}: { bookId: number; size?: 'sm' | 'md'; class?: string } = $props();

	const state = $derived.by(() => {
		$offlineStatus.account;
		return bookState(bookId);
	});
	const dimensions = $derived(size === 'md' ? { circle: 'size-7', icon: 'size-5' } : { circle: 'size-6', icon: 'size-4' });
</script>

{#if !state.loading && !state.error}
	<span
		class={`inline-flex ${dimensions.circle} items-center justify-center rounded-full bg-white shadow-sm ring-1 ring-black/5 ${className}`}
		role="img"
		aria-label={m['bv3.status_menu_current']({ status: readStatusLabel(state.status) })}
	>
		<StatusIcon status={state.status} class={`${dimensions.icon} shrink-0 ${statusTone(state.status).text}`} />
	</span>
{/if}
