<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import * as m from '#lib/paraglide/messages.js';
	import { getBook, listBooks } from '#lib/catalog/api.js';
	import { catalogErrorMessage } from '#lib/catalog/errors.js';
	import type { Book } from '#lib/catalog/types.js';
	import { readerFormat } from '#lib/reader/index.js';
	import { currentAccount, offlineAvailable } from '#lib/sync/client.js';
	import { downloadedBooks } from '#lib/sync/db.js';
	import { matchLibraryBooks, type BookMatchResult } from '#lib/local-books/api.js';
	import { bindLocalBook, resolveLocalFile, type LocalBookMatchRequest } from '#lib/local-books/open.js';
	import { localFileFor } from '#lib/local-books/session.js';
	import { registerLocalQueueFlush } from '#lib/local-books/queue.js';
	import MatchPicker from '#lib/local-books/MatchPicker.svelte';

	let books = $state<Book[]>([]);
	let cursor = $state<string | null>(null);
	let loading = $state(true);
	let loadingMore = $state(false);
	let error = $state('');
	let offline = $state(false);
	let localBusy = $state(false);
	let localError = $state('');
	let matchRequest = $state<LocalBookMatchRequest | null>(null);
	let matchResults = $state<BookMatchResult[]>([]);
	let matchBusy = $state(false);
	let pickedFile = $state<File | null>(null);
	const seenCursors = new Set<string>();

	onMount(() => {
		const stopFlush = registerLocalQueueFlush();
		void load();
		return stopFlush;
	});

	async function openLocalFile(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0] ?? null;
		input.value = '';
		if (!file) return;
		localBusy = true;
		localError = '';
		matchRequest = null;
		matchResults = [];
		pickedFile = file;
		try {
			const result = await resolveLocalFile(file, currentAccount());
			if (result.kind === 'opened') {
				await goto(result.route);
				return;
			}
			matchRequest = result;
			matchResults = await matchLibraryBooks(result.query);
		} catch (cause) {
			console.error('Could not open a local book file', cause);
			localError = navigator.onLine ? m['reader.local.error']() : m['reader.local.offline']();
		} finally {
			localBusy = false;
		}
	}

	async function searchMatches(event: SubmitEvent) {
		event.preventDefault();
		if (!matchRequest || matchBusy) return;
		matchBusy = true;
		localError = '';
		try {
			matchResults = await matchLibraryBooks(matchRequest.query);
		} catch (cause) {
			console.error('Could not search the library for a local file', cause);
			localError = m['reader.local.match.error']();
		} finally {
			matchBusy = false;
		}
	}

	async function confirmMatch(result: BookMatchResult) {
		if (!matchRequest || localBusy) return;
		const file = pickedFile ?? localFileFor(matchRequest.sha256);
		if (!file) {
			localError = m['reader.local.pick_again']();
			return;
		}
		localBusy = true;
		localError = '';
		try {
			const book = await getBook(result.book_id);
			const selected = book.files.find((candidate) => candidate.format.toLowerCase() === result.format.toLowerCase())
				?? book.files.find((candidate) => readerFormat(candidate.format));
			if (!selected) {
				localError = m['reader.local.unsupported']();
				return;
			}
			const opened = await bindLocalBook(currentAccount(), matchRequest.sha256, file, {
				book_id: result.book_id, book_file_id: selected.id, format: selected.format
			});
			await goto(opened.route);
		} catch (cause) {
			console.error('Could not bind a local file to a library book', cause);
			localError = m['reader.local.error']();
		} finally {
			localBusy = false;
		}
	}

	async function load(more = false) {
		if (more && (!cursor || loadingMore)) return;
		if (more) loadingMore = true;
		else {
			loading = true;
			books = [];
			cursor = null;
			seenCursors.clear();
		}
		error = '';
		try {
			if (!navigator.onLine) {
				await loadDownloaded();
				return;
			}
			const result = await listBooks({}, 'title', { cursor: more ? cursor : null });
			if (result.next_cursor && seenCursors.has(result.next_cursor)) {
				throw new Error('The catalog returned a repeated cursor.');
			}
			if (result.next_cursor) seenCursors.add(result.next_cursor);
			books = more ? [...books, ...result.items] : result.items;
			cursor = result.next_cursor;
			offline = false;
		} catch (cause) {
			console.error('Could not load books for the reader', cause);
			if (cause instanceof TypeError && offlineAvailable()) {
				try {
					await loadDownloaded();
					return;
				} catch (storageError) {
					console.error('Could not load downloaded books', storageError);
					error = m['offline.storage.failure']();
					return;
				}
			}
			error = catalogErrorMessage(cause, {
				api: m['reader.error.api'](),
				connection: m['reader.error.connection'](),
				notFound: m['reader.error.not_found']()
			});
		} finally {
			loading = false;
			loadingMore = false;
		}
	}

	async function loadDownloaded() {
		if (!offlineAvailable()) throw new Error('Offline storage is unavailable.');
		const downloaded = await downloadedBooks(currentAccount());
		books = downloaded.filter((item) => item.fileIds.length > 0).map((item) => ({
			...item.book,
			files: item.book.files.filter((file) => item.fileIds.includes(file.id))
		}));
		cursor = null;
		offline = true;
	}
</script>

<section class="space-y-6">
	<h1 class="sr-only">{m['reader.launch.title']()}</h1>
	<section class="card space-y-3 p-4" aria-labelledby="local-reader-heading">
		<h2 id="local-reader-heading" class="text-lg font-semibold">{m['reader.local.open']()}</h2>
		<p class="text-sm text-slate-600">{m['reader.local.hint']()}</p>
		<label class="button-primary inline-flex cursor-pointer rounded-md px-3 py-2 text-sm font-medium focus-within:outline-2">
			{localBusy ? m['reader.local.hashing']() : m['reader.local.open']()}
			<input class="sr-only" type="file" accept=".epub,.pdf,.mobi,.azw3,.fb2,.fbz,.cbz" disabled={localBusy}
				onchange={openLocalFile} />
		</label>
		{#if localError}<p role="alert" class="rounded-md border border-red-200 bg-red-50 p-3 text-red-800">{localError}</p>{/if}
		{#if matchRequest}
			<form class="flex flex-wrap items-end gap-2" onsubmit={searchMatches}>
				<label class="grid gap-1 text-sm font-medium">
					{m['reader.local.match.search']()}
					<input class="rounded-md border border-slate-300 px-3 py-2 font-normal" bind:value={matchRequest.query} maxlength="256" />
				</label>
				<button class="button-secondary rounded-md border border-slate-300 px-3 py-2 text-sm font-medium focus-visible:outline-2"
					disabled={matchBusy}>{m['reader.local.match.submit']()}</button>
			</form>
			<MatchPicker results={matchResults} filename={matchRequest.filename} busy={localBusy} onconfirm={confirmMatch} />
		{/if}
	</section>
	{#if offline}<p class="text-sm text-slate-600">{m['offline.only_downloaded']()}</p>{/if}
	{#if loading}
		<p use:showLoadingAfterDelay role="status" class="text-slate-600">{m['reader.loading']()}</p>
	{:else}
		{#if error}
			<div role="alert" class="space-y-2 rounded-md border border-red-200 bg-red-50 p-4 text-red-800">
				<p>{error}</p>
				<button class="underline focus-visible:outline-2" onclick={() => load(books.length > 0)}>{m['reader.retry']()}</button>
			</div>
		{/if}
		{#if !books.length && !error}
			<p class="text-slate-600">{m['reader.launch.empty']()}</p>
		{:else if books.length}
			<ul class="divide-y divide-slate-200 card">
				{#each books as book (book.id)}
					<li class="space-y-3 p-4">
						<h2 class="text-lg font-semibold"><a class="underline-offset-4 hover:underline focus-visible:outline-2" href={`/books/${book.id}`}>{book.title}</a></h2>
						{#if book.files.some((file) => readerFormat(file.format))}
							<div class="flex flex-wrap gap-2">
								{#each book.files.filter((file) => readerFormat(file.format)) as file (file.id)}
									<a class="button-primary rounded-md px-3 py-2 text-sm font-medium" href={`/read/${book.id}/${file.id}`}>
										{m['reader.launch.open']()} {file.format.toUpperCase()}
									</a>
								{/each}
							</div>
						{:else}
							<p class="text-sm text-slate-600">{m['reader.launch.no_formats']()}</p>
						{/if}
					</li>
				{/each}
			</ul>
			{#if cursor}
				<button class="rounded-md border border-slate-300 px-4 py-2 font-medium focus-visible:outline-2" disabled={loadingMore} onclick={() => load(true)}>
					{loadingMore ? m['reader.launch.loading_more']() : m['reader.launch.load_more']()}
				</button>
			{/if}
		{/if}
	{/if}
</section>
