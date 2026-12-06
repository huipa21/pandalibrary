<script lang="ts">
	import { tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import HeapDialog from '#lib/bookheap/HeapDialog.svelte';
	import BookCover from '#lib/bookview/BookCover.svelte';
	import type { Book } from '#lib/catalog/types.js';
	import { translate } from '#lib/paging/translate.js';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { listSystemShelfBooks } from './api.js';
	import { shelfErrorKey } from './form.js';

	interface Props {
		open: boolean;
		onclose: () => void;
	}

	let { open, onclose }: Props = $props();

	const PAGE_SIZE = 24;
	/** Start the next page before the list is completely scrolled to the end. */
	const LOAD_MORE_THRESHOLD_PX = 160;
	const CHANGED_EVENT = 'pandalibrary-shelves-changed';

	let list = $state<HTMLUListElement | null>(null);
	let books = $state<Book[]>([]);
	let nextCursor = $state<string | null>(null);
	let loading = $state(true);
	let loadingMore = $state(false);
	let error = $state('');
	let moreError = $state('');
	let version = 0;
	let controller: AbortController | null = null;

	function abort() {
		controller?.abort();
		controller = null;
	}

	async function loadFirst() {
		const current = ++version;
		abort();
		const request = new AbortController();
		controller = request;
		loading = true;
		loadingMore = false;
		error = '';
		moreError = '';
		books = [];
		nextCursor = null;

		try {
			const page = await listSystemShelfBooks('favorites', { limit: PAGE_SIZE, signal: request.signal });
			if (current !== version) return;
			books = page.items;
			nextCursor = page.next_cursor;
		} catch (cause) {
			if (current !== version || request.signal.aborted) return;
			error = translate(shelfErrorKey(cause, 'load_books'));
			console.error('Failed to load favorite books', cause);
		} finally {
			if (current === version) loading = false;
		}
		if (current === version) void fillViewport();
	}

	async function loadMore() {
		if (loading || loadingMore || nextCursor === null) return;
		const current = version;
		const request = new AbortController();
		controller = request;
		loadingMore = true;
		moreError = '';

		try {
			const page = await listSystemShelfBooks('favorites', {
				limit: PAGE_SIZE,
				cursor: nextCursor,
				signal: request.signal
			});
			if (current !== version) return;
			const seen = new Set(books.map((book) => book.id));
			books = [...books, ...page.items.filter((book) => !seen.has(book.id))];
			nextCursor = page.next_cursor;
		} catch (cause) {
			if (current !== version || request.signal.aborted) return;
			moreError = translate(shelfErrorKey(cause, 'load_books'));
			console.error('Failed to load more favorite books', cause);
		} finally {
			if (current === version) loadingMore = false;
		}
		if (current === version) void fillViewport();
	}

	/** Load another page while the list is too short to scroll. */
	async function fillViewport() {
		await tick();
		const element = list;
		if (!element || loading || loadingMore || error || nextCursor === null) return;
		if (element.scrollHeight <= element.clientHeight + 1) void loadMore();
	}

	function onscroll() {
		const element = list;
		if (!element || loading || loadingMore || error || nextCursor === null) return;
		if (element.scrollTop + element.clientHeight >= element.scrollHeight - LOAD_MORE_THRESHOLD_PX) {
			void loadMore();
		}
	}

	$effect(() => {
		if (!open) return;
		void loadFirst();
		const changed = () => void loadFirst();
		window.addEventListener(CHANGED_EVENT, changed);
		return () => {
			version += 1;
			abort();
			window.removeEventListener(CHANGED_EVENT, changed);
		};
	});
</script>

<HeapDialog
	{open}
	id="favorites-dialog"
	title={m['ux3.shelves.favorites']()}
	closeTestId="favorites-dialog-close"
	{onclose}
>
	<div class="space-y-3" data-testid="favorites-dialog-content">
		{#if loading}
			<p use:showLoadingAfterDelay class="py-8 text-center text-sm text-slate-600" role="status">{m['shelves.books.loading']()}</p>
		{:else if error}
			<AppMessage kind="error" inline message={error} action={{ label: m['shelves.retry'](), onclick: () => void loadFirst() }} />
		{:else if books.length === 0}
			<p class="py-8 text-center text-sm text-slate-600">{m['shelves.books.empty']()}</p>
		{:else}
			<ul
				bind:this={list}
				{onscroll}
				class="max-h-[min(56dvh,26rem)] divide-y divide-slate-100 overflow-y-auto rounded-md border border-slate-200"
				data-testid="favorites-dialog-list"
			>
				{#each books as book (book.id)}
					<li>
						<a
							class="flex items-center gap-3 p-2 transition-colors hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
							href={`/books/${book.id}`}
							data-testid="favorites-dialog-link"
						>
							<span class="w-10 shrink-0">
								<BookCover id={book.id} title={book.title} coverUrl={book.cover_url} size="xs" loading="lazy" />
							</span>
							<span class="min-w-0 flex-1 truncate text-sm font-medium text-slate-900" title={book.title}>{book.title}</span>
						</a>
					</li>
				{/each}
			</ul>
			{#if loadingMore}
				<p class="py-2 text-center text-sm text-slate-600" role="status">{m['shelves.books.loading']()}</p>
			{:else if moreError}
				<AppMessage kind="error" inline message={moreError} action={{ label: m['shelves.retry'](), onclick: () => void loadMore() }} />
			{/if}
		{/if}
	</div>
</HeapDialog>
