<script lang="ts">
	import type { Book } from '#lib/catalog/types.js';
	import * as m from '#lib/paraglide/messages.js';
	import SectionCard from '#lib/ui/SectionCard.svelte';
	import { formatPublicationDate } from '../format.js';
	import { contentRatingLabel, formatAgeRating, formatSeriesPosition } from './metadata-display.js';

	let { book }: { book: Book } = $props();

	const isbn = $derived(book.identifiers.find((item) =>
		['isbn', 'isbn10', 'isbn13'].includes(item.scheme.trim().toLowerCase())
	)?.value ?? null);
	const genres = $derived(book.genres ?? []);
	const moods = $derived(book.moods ?? []);
	const seriesPosition = $derived(book.series ? formatSeriesPosition(book.series) : null);
</script>

<SectionCard id="book-details-heading" title={m['bv6.details']()} padding="lg">
	<div class="mt-4">
		<dl class="grid gap-x-6 gap-y-3 text-sm xl:grid-cols-2">
			<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2"><dt class="text-slate-500">{m['catalog.book.publisher']()}</dt><dd class="text-slate-800 [overflow-wrap:anywhere]">{book.publisher || '–'}</dd></div>
			<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2"><dt class="text-slate-500">{m['catalog.book.published']()}</dt><dd class="text-slate-800 [overflow-wrap:anywhere]">{book.published_date ? formatPublicationDate(book.published_date) : '–'}</dd></div>
			<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2"><dt class="text-slate-500">{m['catalog.book.language']()}</dt><dd class="text-slate-800 [overflow-wrap:anywhere]">{book.language || '–'}</dd></div>
			<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2"><dt class="text-slate-500">{m['catalog.book.page_count']()}</dt><dd class="text-slate-800">{book.page_count ?? '–'}</dd></div>
			<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2"><dt class="text-slate-500">{m['bv6.isbn']()}</dt><dd class="text-slate-800 [overflow-wrap:anywhere]">{isbn || '–'}</dd></div>
			{#if book.series}
				<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2">
					<dt class="text-slate-500">{m['bm8.series']()}</dt>
					<dd class="text-slate-800 [overflow-wrap:anywhere]">
						<a class="font-medium text-emerald-800 underline-offset-4 hover:underline" href={`/series/${book.series.id}`}>{book.series.name}</a>
						{#if seriesPosition}<span class="text-slate-600"> · {seriesPosition}</span>{/if}
					</dd>
				</div>
			{/if}
			{#if genres.length}
				<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2">
					<dt class="text-slate-500">{m['bm8.genres']()}</dt>
					<dd><ul class="flex flex-wrap gap-1.5">{#each genres as genre (genre)}<li class="max-w-full rounded-full bg-slate-100 px-2.5 py-0.5 text-xs font-medium text-slate-700 [overflow-wrap:anywhere]">{genre}</li>{/each}</ul></dd>
				</div>
			{/if}
			{#if moods.length}
				<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2">
					<dt class="text-slate-500">{m['bm8.moods']()}</dt>
					<dd><ul class="flex flex-wrap gap-1.5">{#each moods as mood (mood)}<li class="max-w-full rounded-full bg-amber-50 px-2.5 py-0.5 text-xs font-medium text-amber-800 [overflow-wrap:anywhere]">{mood}</li>{/each}</ul></dd>
				</div>
			{/if}
			{#if book.age_rating != null}
				<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2"><dt class="text-slate-500">{m['bm8.age_rating']()}</dt><dd class="text-slate-800">{formatAgeRating(book.age_rating)}</dd></div>
			{/if}
			{#if book.content_rating}
				<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-2"><dt class="text-slate-500">{m['bm8.content_rating']()}</dt><dd class="text-slate-800">{contentRatingLabel(book.content_rating)}</dd></div>
			{/if}
		</dl>
	</div>
</SectionCard>
