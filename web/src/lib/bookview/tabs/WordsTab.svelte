<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import * as m from '#lib/paraglide/messages.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import { deleteBookWord, listBookWords, wordsErrorKey, type LookupWord } from '#lib/words/api.js';
	import WordLookup from '#lib/words/WordLookup.svelte';
	import { getBookContext } from '../book-context.svelte.js';

	const context = getBookContext();
	const bookId = $derived(context.bookId);
	const pager = new CursorPager<LookupWord>();
	let total = $state(0);
	let maxWords = $state(1000);
	let deletingId = $state<number | null>(null);
	let deleteError = $state(false);

	async function page(id: number, cursor: string | null, signal: AbortSignal) {
		const result = await listBookWords(id, cursor, signal);
		total = result.total;
		maxWords = result.max_words;
		return result;
	}

	$effect(() => {
		const id = bookId;
		total = 0;
		maxWords = 1000;
		deleteError = false;
		if (id === null) {
			void pager.reset(null);
			return;
		}
		void pager.reset((cursor, signal) => page(id, cursor, signal));
		return () => { void pager.reset(null); };
	});

	async function remove(word: LookupWord) {
		const id = bookId;
		if (id === null) return;
		deletingId = word.id;
		deleteError = false;
		try {
			await deleteBookWord(id, word.id);
		} catch (error) {
			console.error('Could not delete looked-up word', error);
			deleteError = true;
			return;
		} finally {
			deletingId = null;
		}
		await pager.reload();
	}
</script>

<section class="card min-w-0 p-4 sm:p-6" aria-labelledby="book-words-title">
	<div class="mb-4 flex flex-wrap items-baseline justify-between gap-2">
		<h1 id="book-words-title" class="text-xl font-semibold">{m['bv4.words.title']()}</h1>
		<p class="text-sm text-slate-600">{m['bv4.words.total']({ count: total, max: maxWords })}</p>
	</div>

	{#if pager.status === 'ready' && total >= maxWords && maxWords > 0}
		<p class="mb-4 rounded-md border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900" role="status">
			{m['bv4.words.limit']({ max: maxWords })}
		</p>
	{/if}

	{#if deleteError}
		<div class="mb-4 rounded-md border border-red-200 bg-red-50 p-3 text-sm text-red-800" role="alert">
			{m['bv4.words.delete_error']()}
		</div>
	{/if}

	{#if pager.status === 'idle' || pager.status === 'loading'}
		<p use:showLoadingAfterDelay role="status" class="text-sm text-slate-600">{m['catalog.loading']()}</p>
	{:else if pager.status === 'error'}
		<div role="alert" class="space-y-2 text-sm">
			<p class="text-red-800">{m[wordsErrorKey(pager.error)]()}</p>
			<button type="button" class="underline underline-offset-4 focus-visible:outline-2" onclick={() => void pager.retry()}>
				{m['catalog.retry']()}
			</button>
		</div>
	{:else if pager.empty}
		<p class="text-sm text-slate-600">{m['bv4.words.empty']()}</p>
	{:else}
		<ol class="divide-y divide-slate-200" data-book-words>
			{#each pager.items as word (word.id)}
				<li>
					<WordLookup {word} deleting={deletingId === word.id} ondelete={() => remove(word)} />
				</li>
			{/each}
		</ol>
		{#if pager.moreError}
			<div class="mt-3 space-y-2 text-sm" role="alert">
				<p class="text-red-800">{m['bv4.words.more_error']()}</p>
				<button type="button" class="underline underline-offset-4 focus-visible:outline-2" onclick={() => void pager.loadMore()}>
					{m['catalog.retry']()}
				</button>
			</div>
		{/if}
		{#if pager.hasMore && !pager.moreError}
			<button
				type="button"
				class="mt-4 rounded-md border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-800 hover:bg-slate-50 focus-visible:outline-2 disabled:opacity-50"
				disabled={pager.loadingMore}
				onclick={() => void pager.loadMore()}
			>
				{m['bv4.words.load_more']()}
			</button>
		{/if}
	{/if}
</section>
