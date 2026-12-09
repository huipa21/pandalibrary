<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { personalShelfStorage, type PersonalShelfStorage } from '#lib/catalog/api.js';
	import { BOOKHEAP_CHANGED_EVENT } from '#lib/bookheap/events.js';
	import { BOOKS_CHANGED_EVENT } from '#lib/catalog/events.js';
	import { formatBytes } from '#lib/bookheap/upload-queue.svelte.js';

	interface Props {
		/** Increment to force a reload from the parent; mount and heap changes refresh automatically. */
		refreshToken?: number;
	}

	let { refreshToken = 0 }: Props = $props();

	let storage = $state<PersonalShelfStorage | null>(null);
	let controller: AbortController | null = null;
	let version = 0;

	/** Re-reads usage. Failures stay silent so the shelf toolbar is never blocked. */
	export function refresh(): void {
		const current = ++version;
		controller?.abort();
		const request = new AbortController();
		controller = request;
		void personalShelfStorage(request.signal)
			.then((next) => {
				if (current === version) storage = next;
			})
			.catch(() => {
				// A missing or failed usage read leaves the previous values in place.
			});
	}

	onMount(() => {
		refresh();
		const changed = () => refresh();
		window.addEventListener(BOOKHEAP_CHANGED_EVENT, changed);
		window.addEventListener(BOOKS_CHANGED_EVENT, changed);
		return () => {
			version += 1;
			controller?.abort();
			window.removeEventListener(BOOKHEAP_CHANGED_EVENT, changed);
			window.removeEventListener(BOOKS_CHANGED_EVENT, changed);
		};
	});

	$effect(() => {
		// Initial 0 is handled by onMount; later tokens come from the parent.
		if (refreshToken !== 0) refresh();
	});
</script>

{#if storage}
	<span
		class="inline-flex min-w-0 flex-wrap items-center gap-x-1 text-xs text-slate-600"
		data-testid="private-shelf-usage"
	>
		{m['catalog.private_shelf.usage']({
			books: storage.usage.books,
			book_limit: storage.limits.max_books === 0 ? m['catalog.private_shelf.unlimited']() : storage.limits.max_books,
			bytes: formatBytes(storage.usage.total_bytes, getLocale()),
			byte_limit: storage.limits.max_bytes === 0 ? m['catalog.private_shelf.unlimited']() : formatBytes(storage.limits.max_bytes, getLocale())
		})}
	</span>
{/if}
