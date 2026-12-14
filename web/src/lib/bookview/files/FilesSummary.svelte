<script lang="ts">
	import type { Book } from '#lib/catalog/types.js';
	import type { Snippet } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import BookCover from '../BookCover.svelte';
	import Icon from '../Icon.svelte';
	import { formatSize } from '../format.js';
	import { rampColor, rankByKey } from '#lib/stats/chart-colors.js';
	import ExpandableText from '../ExpandableText.svelte';
	import type { FilesModel } from './files-model.js';

	interface Props {
		book: Book;
		coverSource: string | null;
		libraryName: string;
		model: FilesModel;
		online: boolean;
		actions: Snippet;
		collections: Snippet;
	}

	let { book, coverSource, libraryName, model, online, actions, collections }: Props = $props();
	const author = $derived(book.authors.find((item) => item.role === 'author')?.name);
	const formatRanks = $derived(rankByKey(model.formats.map((format) => ({ key: format.format, value: format.count }))));
</script>

<section class="card min-w-0 p-5 sm:p-6">
	<h1 class="sr-only">{m['bv7.title']()}</h1>
	<div class="flex min-w-0 items-center gap-4">
		<div class="w-20 shrink-0 sm:w-24">
			<BookCover
				id={book.id}
				title={book.title}
				subtitle={book.subtitle}
				series={book.series?.name}
				authors={book.authors.map((item) => item.name)}
				coverUrl={coverSource}
				size="sm"
			/>
		</div>
		<div class="min-w-0">
			<h2 class="break-words text-lg font-semibold text-slate-900">{book.title}</h2>
			{#if author}<p class="mt-1 truncate text-sm text-slate-500" title={author}>{author}</p>{/if}
		</div>
	</div>
	<div class="mt-4 flex flex-wrap items-center gap-2">{@render actions()}</div>
	<div class="mt-4 flex min-w-0 flex-wrap items-start gap-3 border-t border-slate-100 pt-4">
		<section class="flex min-w-0" aria-label={m['bv6.library']()}>
			{#snippet libraryTag()}
				<Icon name="book-open" class="size-3.5 shrink-0" /><span class="truncate">{libraryName}</span>
			{/snippet}
			{#if online}
				<a href={`/library/${book.library_id}`} title={`${m['bv6.library']()}: ${libraryName}`} class="inline-flex min-w-0 items-center gap-1.5 rounded-full bg-emerald-50 px-3 py-1 text-xs font-medium text-emerald-800 hover:bg-emerald-100 focus-visible:outline-2 focus-visible:outline-emerald-700">{@render libraryTag()}</a>
			{:else}
				<span title={m['bv6.library']()} class="inline-flex min-w-0 items-center gap-1.5 rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-700">{@render libraryTag()}</span>
			{/if}
		</section>
		{@render collections()}
	</div>
	<dl class="mt-4 grid grid-cols-3 gap-3 border-t border-slate-100 pt-4 sm:gap-6">
		<div class="min-w-0">
			<dt class="text-xs font-semibold uppercase tracking-wide text-slate-500">{m['bv7.files_count']()}</dt>
			<dd class="mt-1 font-semibold text-slate-900">{book.files.length}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-xs font-semibold uppercase tracking-wide text-slate-500">{m['bv7.total_size']()}</dt>
			<dd class="mt-1 break-words font-semibold text-slate-900">{formatSize(model.totalBytes)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-xs font-semibold uppercase tracking-wide text-slate-500">{m['bv7.formats']()}</dt>
			<dd class="mt-1 font-semibold text-slate-900">{model.formats.length}</dd>
		</div>
	</dl>
	{#if model.formats.length}
		<div class="mt-4 border-t border-slate-100 pt-4">
			<div class="flex h-1.5 gap-0.5 overflow-hidden rounded-full bg-slate-100" aria-hidden="true">
				{#each model.formats as format (format.format)}
					<span style={`width: ${format.count / book.files.length * 100}%; background-color: ${rampColor(formatRanks.get(format.format) ?? 0, model.formats.length)}`}></span>
				{/each}
			</div>
			<ul class="mt-2 flex flex-wrap gap-x-3 gap-y-1 text-xs text-slate-500">
				{#each model.formats as format (format.format)}
					<li>{m['bv7.format_count']({ format: format.format.toUpperCase(), count: String(format.count) })}</li>
				{/each}
			</ul>
		</div>
	{/if}
	{#if book.description}
		<div class="mt-4 border-t border-slate-100 pt-4">
			<h3 class="text-xs font-semibold uppercase tracking-wide text-slate-500">{m['bd7.overview']()}</h3>
			<div class="mt-2 text-sm leading-6 text-slate-700"><ExpandableText text={book.description} lines={4} /></div>
		</div>
	{/if}
</section>
