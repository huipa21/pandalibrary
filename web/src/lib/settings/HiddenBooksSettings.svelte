<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import BookCover from '#lib/bookview/BookCover.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { translate } from '#lib/paging/translate.js';
	import { formatDisplayDate } from '#lib/display/preferences.svelte.js';
	import { notifyBooksChanged } from '#lib/catalog/events.js';
	import { listHiddenBooks, unhideBook, type HiddenBook } from './hidden-books-api.js';

	const pager = new CursorPager<HiddenBook>();
	let headingEl = $state<HTMLHeadingElement | null>(null);
	let busyID = $state<number | null>(null);
	let failedID = $state<number | null>(null);
	let failedMessage = $state('');

	void pager.reset((cursor, signal) => listHiddenBooks({ cursor: cursor ?? undefined, signal }));
	onDestroy(() => pager.dispose());

	/** Maps a request failure onto the panel's own copy instead of exposing server details. */
	function errorKey(error: unknown): string {
		switch (requestErrorKind(error)) {
			case 'invalid':
				return 'settings.books.error.invalid';
			case 'connection':
				return 'settings.books.error.connection';
			case 'unauthorized':
				return 'settings.books.error.session';
			default:
				return 'settings.books.error.api';
		}
	}

	function hiddenAt(value: string): { iso: string; label: string } {
		const date = new Date(value);
		return {
			iso: Number.isNaN(date.getTime()) ? '' : date.toISOString(),
			label: formatDisplayDate(value)
		};
	}

	async function unhide(book: HiddenBook) {
		if (busyID !== null) return;
		busyID = book.id;
		failedID = null;
		failedMessage = '';
		try {
			await unhideBook(book.id);
			notifyBooksChanged();
			pushToast({ kind: 'success', message: m['settings.books.unhidden']({ title: book.title }) });
			await pager.reload();
			// The unhidden row unmounts with the reload, so focus returns to the panel heading instead of <body>.
			void tick().then(() => headingEl?.focus());
		} catch (cause) {
			console.error('Could not unhide a book', cause);
			failedID = book.id;
			failedMessage = `${m['settings.books.unhide_failed']({ title: book.title })} ${translate(errorKey(cause))}`;
		} finally {
			busyID = null;
		}
	}
</script>

<section class="space-y-5">
	<div class="space-y-1">
		<h3 class="text-lg font-semibold" tabindex="-1" bind:this={headingEl}>{m['settings.books.heading']()}</h3>
		<p class="text-sm text-slate-600">{m['settings.books.description']()}</p>
	</div>

	{#if pager.status === 'error'}
		<AppMessage
			kind="error"
			inline
			message={translate(errorKey(pager.error))}
			action={{ label: m['catalog.retry'](), onclick: () => void pager.retry() }}
		/>
	{:else if pager.status === 'loading'}
		<p use:showLoadingAfterDelay role="status" class="text-sm text-slate-600">{m['settings.books.loading']()}</p>
	{:else if pager.empty}
		<p role="status" class="text-sm text-slate-600" data-testid="hidden-books-empty">{m['settings.books.empty']()}</p>
	{:else}
		<ul class="divide-y divide-slate-200 rounded-md border border-slate-200" data-testid="hidden-books-list">
			{#each pager.items as book (book.id)}
				{@const hidden = hiddenAt(book.hidden_at)}
				<li class="flex items-center gap-4 p-4" data-testid="hidden-book-row">
					<div class="w-10 shrink-0">
						<BookCover id={book.id} title={book.title} coverUrl={book.cover_url} size="xs" />
					</div>
					<div class="min-w-0 flex-1">
						<p class="font-medium">{book.title}</p>
						{#if book.authors.length}
							<p class="text-sm text-slate-600">{book.authors.map((author) => author.name).join(', ')}</p>
						{/if}
						<time class="text-xs text-slate-500" datetime={hidden.iso}>{hidden.label}</time>
						{#if failedID === book.id}
							<p role="status" class="text-sm text-red-800">{failedMessage}</p>
						{/if}
					</div>
					<button
						type="button"
						role="switch"
						aria-checked="true"
						title={m['settings.books.unhide']()}
						aria-label={`${book.title} — ${m[busyID === book.id ? 'settings.books.unhiding' : 'settings.books.switch_label']()}`}
						disabled={busyID === book.id}
						class="inline-flex h-6 w-11 shrink-0 items-center rounded-full p-0.5 transition-colors disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-offset-2 app-focus-ring bg-emerald-600"
						onclick={() => void unhide(book)}
					>
						<span class="grid size-5 translate-x-5 place-items-center rounded-full bg-white text-slate-700 shadow-sm">
							<Icon name="check" class="size-3" />
						</span>
					</button>
				</li>
			{/each}
		</ul>
		{#if pager.moreError}
			<AppMessage
				kind="error"
				inline
				message={translate(errorKey(pager.moreError))}
				action={{ label: m['catalog.retry'](), onclick: () => void pager.loadMore() }}
			/>
		{/if}
		{#if pager.hasMore}
			<button
				type="button"
				class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60"
				disabled={pager.loadingMore}
				onclick={() => void pager.loadMore()}
			>
				{pager.loadingMore ? m['catalog.books.loading_more']() : m['settings.books.load_more']()}
			</button>
		{:else if pager.ended}
			<p role="status" class="text-center text-sm text-slate-500">{m['settings.books.end']()}</p>
		{/if}
	{/if}
</section>
