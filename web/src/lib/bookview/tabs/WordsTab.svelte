<script lang="ts">
	import { onDestroy } from 'svelte';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import * as m from '#lib/paraglide/messages.js';
	import PagerFooter from '#lib/admin/PagerFooter.svelte';
	import { panelClass } from '#lib/admin/ui.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, iconControlClass } from '#lib/catalog/filter-styles.js';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { deleteBookWord, listBookWords, wordsErrorKey, type LookupWord } from '#lib/words/api.js';
	import WordDetailsDialog from '#lib/words/WordDetailsDialog.svelte';
	import { getBookContext } from '../book-context.svelte.js';

	const context = getBookContext();
	const bookId = $derived(context.bookId);
	const pager = new CursorPager<LookupWord>();
	let total = $state(0);
	let maxWords = $state(1000);
	let query = $state('');
	let appliedQuery = $state('');
	let selectedIDs = $state<number[]>([]);
	let deleting = $state(false);
	let deleteError = $state(false);
	let detail = $state<LookupWord | null>(null);

	const selected = $derived(pager.items.filter((word) => selectedIDs.includes(word.id)));
	const allSelected = $derived(pager.items.length > 0 && selected.length === pager.items.length);

	async function page(id: number, cursor: string | null, search: string, signal: AbortSignal) {
		const result = await listBookWords(id, cursor, search, signal);
		total = result.total;
		maxWords = result.max_words;
		return result;
	}

	$effect(() => {
		const id = bookId;
		total = 0;
		maxWords = 1000;
		query = '';
		appliedQuery = '';
		selectedIDs = [];
		deleting = false;
		deleteError = false;
		detail = null;
		if (id === null) {
			void pager.reset(null);
			return;
		}
		void pager.reset((cursor, signal) => page(id, cursor, '', signal));
		return () => { void pager.reset(null); };
	});

	onDestroy(() => pager.dispose());

	function search(event: SubmitEvent) {
		event.preventDefault();
		const id = bookId;
		if (id === null || deleting) return;
		const next = query.trim();
		appliedQuery = next;
		selectedIDs = [];
		deleteError = false;
		detail = null;
		void pager.reset((cursor, signal) => page(id, cursor, next, signal));
	}

	function clearSearch() {
		const id = bookId;
		query = '';
		if (id === null || deleting) return;
		appliedQuery = '';
		selectedIDs = [];
		deleteError = false;
		detail = null;
		void pager.reset((cursor, signal) => page(id, cursor, '', signal));
	}

	function select(id: number, checked: boolean) {
		selectedIDs = checked ? [...selectedIDs, id] : selectedIDs.filter((value) => value !== id);
	}

	function selectAll(checked: boolean) {
		selectedIDs = checked ? pager.items.map((word) => word.id) : [];
	}

	async function removeSelected() {
		const id = bookId;
		if (id === null || deleting || selected.length === 0) return;
		const count = selected.length;
		if (!await confirmAction(m['bv4.words.delete_selected_confirm']({ count }))) return;
		const targets = selected.map((word) => word.id);
		deleting = true;
		deleteError = false;
		detail = null;
		let failed = false;
		try {
			for (const wordId of targets) {
				try {
					await deleteBookWord(id, wordId);
				} catch (error) {
					console.error('Could not delete looked-up word', error);
					failed = true;
					break;
				}
				selectedIDs = selectedIDs.filter((value) => value !== wordId);
			}
		} finally {
			await pager.reload();
			selectedIDs = [];
			deleting = false;
			if (failed) deleteError = true;
		}
	}

	function rowClick(event: MouseEvent, word: LookupWord) {
		if (event.target instanceof Element && event.target.closest('button, a, input, label')) return;
		detail = word;
	}
</script>

<section class={panelClass} aria-label={m['bv4.words.title']()} aria-busy={pager.status === 'loading' || deleting} data-book-words-panel>
	<div class="flex flex-wrap items-center gap-2">
		<form role="search" aria-label={m['bv4.words.search']()} class="flex w-full min-w-0 max-w-xs sm:max-w-sm" onsubmit={search}>
			<SearchField
				id="book-words-search"
				name="q"
				class="min-w-0 flex-1"
				label={m['bv4.words.search']()}
				placeholder={m['bv4.words.search_placeholder']()}
				bind:value={query}
				disabled={deleting}
				onclear={clearSearch}
			/>
		</form>
		<div class="ml-auto flex items-center gap-2">
			{#if selected.length > 0}
				<span class="text-sm text-slate-600" role="status">{m['bv4.words.selected_count']({ count: selected.length })}</span>
			{/if}
			<button
				type="button"
				class="{iconControlClass} text-red-700 disabled:cursor-not-allowed"
				aria-label={m['bv4.words.delete_selected']()}
				title={m['bv4.words.delete_selected']()}
				disabled={deleting || selected.length === 0}
				onclick={removeSelected}
			>
				<Icon name="trash" class={controlIconClass} />
			</button>
		</div>
	</div>

	{#if pager.status === 'ready'}
		<p class="text-sm text-slate-600" data-word-total>{m['bv4.words.total']({ count: total, max: maxWords })}</p>
	{/if}

	{#if pager.status === 'ready' && !appliedQuery && total >= maxWords && maxWords > 0}
		<AppMessage kind="warning" inline message={m['bv4.words.limit']({ max: maxWords })} />
	{/if}

	{#if deleteError}
		<AppMessage kind="error" message={m['bv4.words.delete_selected_error']()} />
	{/if}

	{#if pager.status === 'idle' || pager.status === 'loading'}
		<p use:showLoadingAfterDelay role="status" class="text-sm text-slate-600">{m['catalog.loading']()}</p>
	{:else if pager.status === 'error'}
		<AppMessage kind="error" inline message={m[wordsErrorKey(pager.error)]()}
			action={{ label: m['catalog.retry'](), onclick: () => void pager.retry() }} />
	{:else if pager.empty}
		<p class="text-sm text-slate-600">{appliedQuery ? m['bv4.words.no_matches']() : m['bv4.words.empty']()}</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="w-full min-w-[46rem] text-left text-sm" data-book-words>
				<thead class="border-b border-slate-200 text-slate-600">
					<tr>
						<th scope="col" class="py-2 pr-4">
							<div class="flex items-center gap-2">
								<input
									type="checkbox"
									aria-label={m['bv4.words.select_all']()}
									checked={allSelected}
									indeterminate={selected.length > 0 && !allSelected}
									disabled={deleting}
									onchange={(event) => selectAll(event.currentTarget.checked)}
								/>
								#
							</div>
						</th>
						<th scope="col" class="py-2 pr-4">{m['bv4.words.column_word']()}</th>
						<th scope="col" class="py-2 pr-4">{m['bv4.words.column_kind']()}</th>
						<th scope="col" class="py-2 pr-4">{m['bv4.words.column_status']()}</th>
						<th scope="col" class="py-2 pr-4">{m['bv4.words.column_lookups']()}</th>
						<th scope="col" class="py-2 pr-4">{m['bv4.words.column_saved']()}</th>
						<th scope="col" class="py-2">{m['bv4.words.column_last']()}</th>
					</tr>
				</thead>
				<tbody>
					{#each pager.items as word, index (word.id)}
						<tr class={`border-b border-slate-100 ${selectedIDs.includes(word.id) ? 'bg-slate-50' : ''}`}
							data-word-id={word.id}
							onclick={(event) => rowClick(event, word)}>
							<td class="py-2 pr-4" onclick={(event) => event.stopPropagation()}>
								<div class="flex items-center gap-2">
									<input
										type="checkbox"
										aria-label={m['bv4.words.select_word']({ word: word.text })}
										checked={selectedIDs.includes(word.id)}
										disabled={deleting}
										onchange={(event) => select(word.id, event.currentTarget.checked)}
									/>
									<span>{index + 1}</span>
								</div>
							</td>
							<td class="py-2 pr-4">
								<button
									type="button"
									class="max-w-[18rem] whitespace-pre-wrap break-words text-left font-medium text-slate-900 underline-offset-2 hover:underline focus-visible:outline-2"
									aria-label={m['bv4.words.view_details']({ word: word.text })}
									data-word-text
									onclick={(event) => { event.stopPropagation(); detail = word; }}
								>{word.text}</button>
							</td>
							<td class="py-2 pr-4">{word.kind === 'word' ? m['wordbooks.word']() : m['wordbooks.phrase']()}</td>
							<td class="py-2 pr-4">
								{#if word.status === 'no_result'}
									<span class="rounded-full bg-slate-200 px-2 py-0.5 text-xs font-semibold text-slate-800">{m['bv4.words.no_result']()}</span>
								{:else}
									<span class="text-slate-700">{m['bv4.words.ok']()}</span>
								{/if}
							</td>
							<td class="py-2 pr-4 tabular-nums">{word.lookup_count}</td>
							<td class="py-2 pr-4">
								{#if word.wordbooks.length > 0}
									<span class="block max-w-48 truncate" title={word.wordbooks.map((book) => book.name).join(', ')}>
										{word.wordbooks.map((book) => book.name).join(', ')}
									</span>
								{:else}
									<span class="text-slate-400">—</span>
								{/if}
							</td>
							<td class="py-2 tabular-nums">{formatDisplayDateTime(word.last_looked_at)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		<PagerFooter pager={pager} loadMoreLabel={m['bv4.words.load_more']()} />
	{/if}
</section>

{#if detail}
	{#key detail.id}
		<WordDetailsDialog word={detail} onclose={() => (detail = null)} />
	{/key}
{/if}
