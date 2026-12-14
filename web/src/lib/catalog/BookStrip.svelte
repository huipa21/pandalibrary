<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onMount, tick, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { holdBookStateBatch } from '#lib/bookview/book-states.svelte.js';
	import { rememberBrowseContext } from '#lib/bookview/browse-context.js';
	import { rememberOriginScroll } from '#lib/bookview/book-origin.js';
	import { BOOK_STATE_CHANGED_EVENT } from '#lib/bookview/events.js';
	import { BOOKS_CHANGED_EVENT } from '#lib/catalog/events.js';
	import type { PageFetcher } from '#lib/paging/CursorPager.svelte.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import { uniquePages } from '#lib/dashboard/api.js';
	import BookCard from './BookCard.svelte';
	import { bookGridStyle } from './book-display.svelte.js';
	import type { Book } from './types.js';

	let {
		label,
		headingId,
		fetcher,
		testId,
		framed = true,
		refreshKey = 0,
		detailQuery = '',
		browseHref = '/',
		refreshOnBookState = true
	}: {
		label: string;
		headingId: string;
		fetcher: PageFetcher<Book>;
		testId?: string;
		framed?: boolean;
		refreshKey?: number;
		detailQuery?: string;
		browseHref?: string;
		refreshOnBookState?: boolean;
	} = $props();
	const pager = new CursorPager<Book>();
	let panel = $state<HTMLElement | null>(null);
	let started = $state(false);
	let requestVersion = 0;
	const sectionClass = $derived(framed
		? 'min-w-0 space-y-4 card p-4 sm:p-5'
		: 'min-w-0 space-y-4 border-b border-slate-200 pb-5');

	$effect(() => {
		refreshKey;
		if (untrack(() => started)) void load();
	});

	onMount(() => {
		const begin = () => {
			if (started) return;
			started = true;
			void load();
		};
		let observer: IntersectionObserver | null = null;
		if (panel && typeof IntersectionObserver !== 'undefined') {
			observer = new IntersectionObserver((entries) => {
				if (entries.some((entry) => entry.isIntersecting)) {
					observer?.disconnect();
					begin();
				}
			}, { rootMargin: '400px' });
			observer.observe(panel);
		} else {
			begin();
		}
		const refreshBookState = () => {
			if (refreshOnBookState && started && navigator.onLine) void load();
		};
		const reconnect = () => { if (started) void load(); };
		const refreshBooks = () => { if (started && navigator.onLine) void load(); };
		window.addEventListener(BOOK_STATE_CHANGED_EVENT, refreshBookState);
		window.addEventListener(BOOKS_CHANGED_EVENT, refreshBooks);
		window.addEventListener('online', reconnect);
		return () => {
			requestVersion += 1;
			observer?.disconnect();
			pager.dispose();
			window.removeEventListener(BOOK_STATE_CHANGED_EVENT, refreshBookState);
			window.removeEventListener(BOOKS_CHANGED_EVENT, refreshBooks);
			window.removeEventListener('online', reconnect);
		};
	});

	async function load() {
		const releaseBatch = holdBookStateBatch();
		try {
			await loadPage();
		} finally {
			try {
				await tick();
			} finally {
				releaseBatch();
			}
		}
	}

	async function loadPage() {
		const version = ++requestVersion;
		void pager.reset(null);
		await pager.reset(uniquePages((cursor, signal) =>
			untrack(() => fetcher(cursor, signal))
		));
		if (version === requestVersion && pager.status === 'error') {
			console.error('Could not load book strip', pager.error);
		}
	}

	async function loadMore() {
		const version = requestVersion;
		await pager.loadMore();
		if (version !== requestVersion || !pager.moreError) return;
		console.error('Could not load more books', pager.moreError);
	}

	// Several rows render at once, so the row's list is only remembered when one
	// of its book links is activated.
	function rememberRow(event: MouseEvent | KeyboardEvent) {
		if (event instanceof KeyboardEvent && event.key !== 'Enter') return;
		const anchor = event.target instanceof Element ? event.target.closest('a[href]') : null;
		if (!(anchor instanceof HTMLAnchorElement)) return;
		const url = new URL(anchor.href, location.href);
		if (url.origin !== location.origin || !/^\/books\/\d+\/?$/.test(url.pathname)) return;
		rememberBrowseContext({ ids: pager.items.map((book) => book.id), label, href: browseHref });
		rememberOriginScroll(browseHref, window.scrollY);
	}
</script>

<section
	bind:this={panel}
	aria-labelledby={headingId}
	class={sectionClass}
	data-dashboard-section={testId}
>
	<h2 id={headingId} class="text-xl font-semibold tracking-tight text-slate-900">
		<span class="mr-2 inline-block h-5 w-1 rounded-full bg-emerald-500 align-middle" aria-hidden="true"></span>{label}
	</h2>

	{#if pager.status === 'error'}
		<div class="space-y-2 text-sm text-red-800" role="alert">
			<p>{m['ux5.feed_failed']()}</p>
			<button class="font-medium underline focus-visible:outline-2" onclick={() => void load()}>{m['ux5.retry']()}</button>
		</div>
	{:else if !started || pager.status === 'idle' || pager.status === 'loading'}
		<p use:showLoadingAfterDelay class="text-sm text-slate-600" role="status">{m['ux5.feed_loading']()}</p>
	{:else}
		{#if pager.items.length}
			<div class="min-w-0 overflow-x-auto pb-2" role="region" aria-label={m['ux5.cover_row']({ section: label })}>
				<ul
					class="book-cover-row min-w-0 pt-1 pb-3"
					style={bookGridStyle()}
					onclickcapture={rememberRow}
					onkeydowncapture={rememberRow}
				>
					{#each pager.items as book (book.id)}
						<BookCard {book} {detailQuery} />
					{/each}
				</ul>
			</div>
		{:else if pager.hasMore}
			<p class="text-sm text-slate-600">{m['ux5.feed_empty_page']()}</p>
		{:else}
			<p class="text-sm text-slate-600">{m['ux5.feed_empty']()}</p>
		{/if}
		{#if pager.moreError}
			<div class="flex flex-wrap items-center gap-3 text-sm text-red-800" role="alert">
				<p>{m['ux5.more_failed']()}</p>
				<button class="font-medium underline focus-visible:outline-2" onclick={() => void load()}>{m['ux5.reload_feed']()}</button>
			</div>
		{/if}
		{#if pager.hasMore}
			<button class="rounded-md border border-emerald-700 px-3 py-2 text-sm font-medium text-emerald-800 hover:bg-emerald-50 focus-visible:outline-2 focus-visible:outline-emerald-700 disabled:opacity-60" disabled={pager.loadingMore} onclick={() => void loadMore()}>
				{pager.loadingMore ? m['ux5.loading_more']() : m['ux5.load_more']()}
			</button>
		{/if}
	{/if}
</section>
