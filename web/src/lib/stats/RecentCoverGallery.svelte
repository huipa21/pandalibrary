<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import BookCover from '#lib/bookview/BookCover.svelte';
	import { relativeLastRead, type RelativeRead } from './recent-activity.js';
	import type { RecentBook } from './recent-activity-types.js';

	interface Props {
		books: readonly RecentBook[];
		selectedBookID: number | null;
		onselect: (bookID: number | null) => void;
	}
	let { books, selectedBookID, onselect }: Props = $props();
	const focusRing = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900';

	function lastReadLabel(value: RelativeRead): string {
		switch (value.kind) {
			case 'today': return m['stats.recent.today']();
			case 'yesterday': return m['stats.recent.yesterday']();
			case 'days': return m['stats.recent.days_ago']({ days: value.days });
			default: return value.date;
		}
	}

	function tooltip(book: RecentBook): string {
		return `${m['stats.recent.last_read']()}: ${lastReadLabel(relativeLastRead(book.last_read, book.last_read))}`;
	}
</script>

{#if books.length === 0}
	<p class="rounded-md border border-dashed border-slate-300 bg-slate-50 p-6 text-center text-sm text-slate-600" role="status">{m['stats.recent.empty']()}</p>
{:else}
	<div class="cover-gallery" role="group" aria-label={m['stats.recent.gallery']()}>
		<button type="button" class="cover-tile all-books {focusRing}" aria-pressed={selectedBookID === null}
			aria-label={m['stats.recent.all_books']()} onclick={() => onselect(null)}>
			<span class="all-books-label">{m['stats.recent.all']()}</span>
		</button>
		{#each books as book (book.book_id)}
			<button type="button" class="cover-tile recent-cover {focusRing}"
				class:selected={selectedBookID === book.book_id}
				aria-pressed={selectedBookID === book.book_id}
				aria-label={m['stats.recent.select_book']({ title: book.title })}
				title={tooltip(book)}
				onclick={() => onselect(selectedBookID === book.book_id ? null : book.book_id)}>
				<BookCover id={book.book_id} title={book.title} coverUrl={book.cover_url} size="xs" />
			</button>
		{/each}
	</div>
{/if}

<style>
	.cover-gallery {
		display: flex;
		gap: 0.75rem;
		align-items: flex-end;
		padding: 0.5rem 0 0.75rem;
	}
	.cover-tile {
		position: relative;
		display: flex;
		flex: 0 0 auto;
		align-items: flex-end;
		justify-content: center;
		width: 3rem;
		height: 4.5rem;
		transition: transform 160ms ease, box-shadow 160ms ease;
		transform-origin: center bottom;
		border-radius: 0.375rem;
	}
	.cover-tile:hover,
	.cover-tile:focus-visible {
		z-index: 2;
		transform: scale(1.18);
		box-shadow: 0 0.5rem 1.25rem color-mix(in srgb, var(--shell-text) 24%, transparent);
	}
	.cover-tile.selected {
		outline: 2px solid var(--shell-active);
		outline-offset: 2px;
	}
	.all-books {
		align-items: center;
		justify-content: center;
		border: 1px solid var(--shell-border);
		background: var(--shell-hover);
	}
	.all-books-label {
		width: 100%;
		text-align: center;
		font-size: 0.8125rem;
		font-weight: 600;
		letter-spacing: 0.04em;
		line-height: 1;
		color: var(--shell-muted);
		text-transform: uppercase;
	}
	:global(.recent-cover .generated-cover) {
		background: #fff;
	}
	:global(.recent-cover .generated-cover .cover-title),
	:global(.recent-cover .generated-cover .cover-author),
	:global(.recent-cover .generated-cover .cover-series),
	:global(.recent-cover .generated-cover .cover-subtitle) {
		color: #0f172a;
	}
</style>
