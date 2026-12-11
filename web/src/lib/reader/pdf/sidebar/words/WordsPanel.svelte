<script lang="ts">
	import { onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import type { JsonValue } from '#lib/api/client.js';
	import * as m from '#lib/paraglide/messages.js';
	import PagerFooter from '#lib/admin/PagerFooter.svelte';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { listBookWords, lookupHref, wordsErrorKey, type LookupWord } from '#lib/words/api.js';
	import WordDetailsDialog from '#lib/words/WordDetailsDialog.svelte';
	import type { ReaderController } from '../../../session/reader-controller.svelte.js';

	let { controller }: { controller: ReaderController } = $props();

	const bookId = $derived(controller.book?.id ?? null);
	const pager = new CursorPager<LookupWord>();
	let query = $state('');
	let appliedQuery = $state('');
	let detail = $state<LookupWord | null>(null);

	function page(id: number, cursor: string | null, search: string, signal: AbortSignal) {
		return listBookWords(id, cursor, search, signal);
	}

	$effect(() => {
		const id = bookId;
		query = '';
		appliedQuery = '';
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
		if (id === null) return;
		const next = query.trim();
		appliedQuery = next;
		detail = null;
		void pager.reset((cursor, signal) => page(id, cursor, next, signal));
	}

	function clearSearch() {
		const id = bookId;
		query = '';
		if (id === null) return;
		appliedQuery = '';
		detail = null;
		void pager.reset((cursor, signal) => page(id, cursor, '', signal));
	}

	async function jump(word: LookupWord) {
		const ok = await controller.goToSource({ ...word.source, locator: word.source.locator as JsonValue });
		if (ok) {
			detail = null;
		} else {
			await goto(lookupHref(word) ?? `/books/${word.book_id}`);
		}
	}
</script>

<section class="space-y-3 p-3 text-sm" aria-label={m['bv4.words.title']()} aria-busy={pager.status === 'loading'} data-book-words-panel>
	<form role="search" aria-label={m['bv4.words.search']()} onsubmit={search}>
		<SearchField
			id="reader-words-search"
			name="q"
			class="w-full"
			label={m['bv4.words.search']()}
			placeholder={m['bv4.words.search_placeholder']()}
			bind:value={query}
			onclear={clearSearch}
		/>
	</form>

	{#if pager.status === 'idle' || pager.status === 'loading'}
		<p use:showLoadingAfterDelay role="status" class="text-slate-600">{m['catalog.loading']()}</p>
	{:else if pager.status === 'error'}
		<AppMessage kind="error" inline message={m[wordsErrorKey(pager.error)]()}
			action={{ label: m['catalog.retry'](), onclick: () => void pager.retry() }} />
	{:else if pager.empty}
		<p class="text-slate-600">{appliedQuery ? m['bv4.words.no_matches']() : m['bv4.words.empty']()}</p>
	{:else}
		<ul class="space-y-1" data-book-words>
			{#each pager.items as word (word.id)}
				<li>
					<button
						type="button"
						class="flex w-full items-baseline justify-between gap-2 rounded px-2 py-1.5 text-left hover:bg-[var(--shell-hover)] focus-visible:outline-2"
						data-word-id={word.id}
						onclick={() => (detail = word)}
					>
						<span class="min-w-0">
							<span class="block break-words font-medium text-[var(--shell-text)]">{word.text}</span>
							<span class="block text-xs text-[var(--shell-muted)]">
								{word.kind === 'word' ? m['wordbooks.word']() : m['wordbooks.phrase']()}
							</span>
						</span>
						<span class="shrink-0 text-xs text-[var(--shell-muted)] tabular-nums">{formatDisplayDateTime(word.last_looked_at)}</span>
					</button>
				</li>
			{/each}
		</ul>
		<PagerFooter pager={pager} loadMoreLabel={m['bv4.words.load_more']()} />
	{/if}
</section>

{#if detail}
	{#key detail.id}
		<WordDetailsDialog word={detail} onclose={() => (detail = null)} onjump={jump} />
	{/key}
{/if}
