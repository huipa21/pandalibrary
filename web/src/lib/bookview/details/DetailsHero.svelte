<script lang="ts">
	import type { Book } from '#lib/catalog/types.js';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import IdentifierLinks from '../IdentifierLinks.svelte';
	import Icon from '../Icon.svelte';
	import RatingStars from '../RatingStars.svelte';
	import ReadStatusMenu from '../ReadStatusMenu.svelte';
	import StatusIcon from '../StatusIcon.svelte';
	import BookShelfTags from './BookShelfTags.svelte';
	import type { createBookShelves } from './book-shelves.svelte.js';
	import { formatPercent } from '../format.js';
	import { detailsVisibleIdentifiers } from '../identifiers.js';
	import { ratingSummaries } from './metadata-display.js';
	import { readStatusLabel, saveUserBook, statusTone } from '../user-book.js';
	import type { DetailsState } from './details-data.js';

	let { book, details, offline, libraryName, libraryError, shelves }: {
		book: Book;
		details: DetailsState | null;
		offline: boolean;
		libraryName: string;
		libraryError: string;
		shelves: ReturnType<typeof createBookShelves>;
	} = $props();

	let ratingBusy = $state(false);
	let ratingError = $state('');
	let optimisticRating = $state<number | null | undefined>(undefined);
	const rating = $derived(optimisticRating === undefined ? details?.userBook?.rating ?? null : optimisticRating);
	const status = $derived(details?.userBook?.status ?? 'unread');
	const progress = $derived(details?.progress?.percentage ?? 0);
	const visibleIdentifiers = $derived(detailsVisibleIdentifiers(book.identifiers));
	const providerRatings = $derived(ratingSummaries(book.ratings));

	$effect(() => {
		book.id;
		details?.userBook?.updated_at;
		details?.userBook?.rev;
		details?.userBook?.rating;
		optimisticRating = undefined;
	});

	async function changeRating(value: number | null) {
		if (!details || offline || ratingBusy) return;
		const previous = optimisticRating;
		const bookId = book.id;
		optimisticRating = value;
		ratingBusy = true;
		ratingError = '';
		try {
			await saveUserBook(bookId, details.userBook, { rating: value });
		} catch (cause) {
			console.error('Could not save the book rating', cause);
			if (book.id === bookId) {
				optimisticRating = previous;
				ratingError = m['bv6.rating_error']();
			}
		} finally {
			ratingBusy = false;
		}
	}

	function roleLabel(role: string): string {
		switch (role) {
			case 'translator': return m['catalog.book.role.translator']();
			case 'editor': return m['catalog.book.role.editor']();
			case 'illustrator': return m['catalog.book.role.illustrator']();
			default: return role;
		}
	}
</script>

<header class="min-w-0 space-y-4">
	<div class="flex flex-wrap items-start gap-3">
		<div class="min-w-0">
			<h1 class="text-3xl font-semibold tracking-tight text-slate-950 [overflow-wrap:anywhere]">{book.title}</h1>
			{#if book.subtitle}<p class="mt-1 text-lg text-slate-600 [overflow-wrap:anywhere]">{book.subtitle}</p>{/if}
		</div>
		{#if progress > 0}
			<span class="rounded-full bg-emerald-100 px-3 py-1 text-sm font-semibold text-emerald-800">{formatPercent(progress)}</span>
		{/if}
	</div>

	{#if book.authors.length}
		<p class="text-sm leading-6 text-slate-600">
			<span>{m['bv6.by']()}</span>
			{#each book.authors as author, index (`${author.id}:${author.role}:${author.position}`)}
				{#if index > 0}<span>, </span>{/if}
				<a class="font-medium text-slate-800 underline-offset-4 hover:underline" href={`/authors/${author.id}`}>{author.name}</a>
				{#if author.role !== 'author'}<span class="text-slate-500"> ({roleLabel(author.role)})</span>{/if}
			{/each}
		</p>
	{/if}
	{#if book.series}
		<p class="text-sm text-slate-600">
			<a class="font-medium text-emerald-800 underline-offset-4 hover:underline" href={`/series/${book.series.id}`}>{book.series.name}</a>
			{#if book.series.index !== null}<span> · {book.series.index}</span>{/if}
		</p>
	{/if}

	<div class="flex flex-wrap items-center gap-3">
		<div class="flex items-center" aria-busy={ratingBusy}>
			{#if details && !offline}
				<RatingStars value={rating} editable onChange={(value) => void changeRating(value)} />
			{:else}
				<RatingStars value={rating} />
			{/if}
		</div>
		{#if details && !offline}
			<ReadStatusMenu bookId={book.id} userBook={details.userBook} percentage={progress} variant="inline" />
		{:else if details}
			<span class="inline-flex items-center gap-1.5 rounded-md bg-transparent px-2 py-1 text-sm font-medium text-slate-800" aria-label={readStatusLabel(status)}>
				<StatusIcon {status} class={`size-4 shrink-0 ${statusTone(status).text}`} />
				<span>{readStatusLabel(status)}</span>
			</span>
		{/if}
	</div>
	{#if ratingError}<AppMessage kind="error" message={ratingError} />{/if}
	{#if providerRatings.length}
		<ul class="flex flex-wrap gap-x-4 gap-y-1 text-sm text-slate-600" aria-label={m['bm8.provider_ratings']()}>
			{#each providerRatings as item (item.provider)}
				<li title={item.label}>
					<span class="sr-only">{item.label}</span>
					<span class="text-amber-500" aria-hidden="true">★</span>
					<span class="font-semibold text-slate-800" aria-hidden="true">{item.rating}</span>
					<span aria-hidden="true">{item.name}{#if item.count !== null}{' '}({item.count}){/if}</span>
				</li>
			{/each}
		</ul>
	{/if}

	<div class="flex min-w-0 flex-wrap items-start gap-x-3 gap-y-2">
		{#if libraryName}
			<section class="flex min-w-0" aria-label={m['bv6.library']()}>
				{#snippet libraryTag()}
					<Icon name="book-open" class="size-3.5 shrink-0" /><span class="truncate">{libraryName}</span>
				{/snippet}
				{#if offline}
					<span title={`${m['bv6.library']()}: ${libraryName}`} class="inline-flex min-w-0 items-center gap-1.5 rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-700">{@render libraryTag()}</span>
				{:else}
					<a href={`/library/${book.library_id}`} title={`${m['bv6.library']()}: ${libraryName}`} class="inline-flex min-w-0 items-center gap-1.5 rounded-full bg-emerald-50 px-3 py-1 text-xs font-medium text-emerald-800 hover:bg-emerald-100 focus-visible:outline-2 focus-visible:outline-emerald-700">{@render libraryTag()}</a>
				{/if}
			</section>
		{/if}
		{#if !offline || shelves.status !== 'error'}
			<BookShelfTags {shelves} bookTitle={book.title} {offline} />
		{/if}
	</div>
	{#if libraryError}<AppMessage kind="warning" inline message={libraryError} />{/if}

	{#if visibleIdentifiers.length}
		<div class="flex flex-wrap items-center gap-2">
			<IdentifierLinks identifiers={visibleIdentifiers} variant="chips" />
		</div>
	{/if}
	{#if book.tags.length}
		<ul class="flex flex-wrap gap-2" aria-label={m['catalog.book.tags']()}>
			{#each book.tags as tag (tag.id)}
				<li><a class="inline-block max-w-full rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-700 [overflow-wrap:anywhere] hover:bg-slate-200" href={`/tags/${tag.id}`}>{tag.name}</a></li>
			{/each}
		</ul>
	{/if}
</header>
