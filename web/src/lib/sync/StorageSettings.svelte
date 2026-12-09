<script lang="ts">
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import {
		clearAllReaderCaches,
		clearBookReaderCache,
		DISK_CACHE_LIMIT_OPTIONS,
		getReaderCacheSettings,
		listCachedBooks,
		MEMORY_CACHE_LIMIT_OPTIONS,
		saveReaderCacheSettings,
		type CachedBookSummary,
		type ReaderCacheSettings
	} from '#lib/reader/range-cache.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { personalShelfStorage, type PersonalShelfStorage } from '#lib/catalog/api.js';
	import { BOOKHEAP_CHANGED_EVENT } from '#lib/bookheap/events.js';
	import { BOOKS_CHANGED_EVENT } from '#lib/catalog/events.js';
	import { currentAccount, offlineAvailable, offlineStatus, refreshStatus } from './client.js';
	import { downloadedBooks, removeAllBooks, removeBook } from './db.js';
	import type { DownloadedBook } from './types.js';

	let books = $state<DownloadedBook[]>([]);
	let cachedBooks = $state<CachedBookSummary[]>([]);
	let cacheSettings = $state<ReaderCacheSettings>(getReaderCacheSettings());
	let usage = $state<number | null>(null);
	let quota = $state<number | null>(null);
	let persistent = $state<boolean | null>(null);
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');
	let refreshVersion = 0;
	let shelfStorage = $state<PersonalShelfStorage | null>(null);
	let shelfError = $state('');
	let shelfVersion = 0;
	let shelfController: AbortController | null = null;
	const readerCacheUsed = $derived(cachedBooks.reduce((sum, item) => sum + item.totalBytes, 0));

	onMount(() => {
		let previous: { account: number | null; pending: number; issues: number; syncing: boolean } | null = null;
		const unsubscribe = offlineStatus.subscribe((status) => {
			const changed = previous !== null && status.account !== null &&
				(previous.account !== status.account || previous.pending !== status.pending ||
					previous.issues !== status.issues || (previous.syncing && !status.syncing));
			previous = { account: status.account, pending: status.pending, issues: status.issues, syncing: status.syncing };
			if (changed) void refresh();
		});
		const shelfChanged = () => void refreshShelfStorage();
		void refresh();
		void refreshShelfStorage();
		window.addEventListener(BOOKHEAP_CHANGED_EVENT, shelfChanged);
		window.addEventListener(BOOKS_CHANGED_EVENT, shelfChanged);
		return () => {
			refreshVersion += 1;
			shelfVersion += 1;
			unsubscribe();
			shelfController?.abort();
			window.removeEventListener(BOOKHEAP_CHANGED_EVENT, shelfChanged);
			window.removeEventListener(BOOKS_CHANGED_EVENT, shelfChanged);
		};
	});

	async function refreshShelfStorage() {
		const version = ++shelfVersion;
		shelfController?.abort();
		const controller = new AbortController();
		shelfController = controller;
		shelfError = '';
		try {
			const next = await personalShelfStorage(controller.signal);
			if (version !== shelfVersion) return;
			shelfStorage = next;
		} catch (cause) {
			if (version !== shelfVersion) return;
			console.error('Could not read private shelf quota', cause);
			shelfError = m['settings.storage.quota_failure']();
		}
	}

	async function refresh() {
		if (!offlineAvailable()) return;
		const version = ++refreshVersion;
		try {
			const account = currentAccount();
			const [savedBooks, savedCachedBooks] = await Promise.all([
				downloadedBooks(account),
				listCachedBooks(account)
			]);
			if (version !== refreshVersion) return;
			books = savedBooks;
			cachedBooks = savedCachedBooks;
			cacheSettings = getReaderCacheSettings();
			if (navigator.storage?.estimate) {
				const estimate = await navigator.storage.estimate();
				if (version !== refreshVersion) return;
				usage = estimate.usage ?? null;
				quota = estimate.quota ?? null;
			}
			if (navigator.storage?.persisted) {
				const saved = await navigator.storage.persisted();
				if (version !== refreshVersion) return;
				persistent = saved;
			}
			await refreshStatus();
		} catch (cause) {
			console.error('Could not inspect offline storage', cause);
			if (version === refreshVersion) error = m['offline.storage.failure']();
		}
	}

	function formatSize(bytes: number | null): string {
		if (bytes === null || !Number.isFinite(bytes)) return m['offline.storage.unknown']();
		const units = ['B', 'KB', 'MB', 'GB', 'TB'];
		let size = bytes;
		let unit = 0;
		while (size >= 1024 && unit < units.length - 1) {
			size /= 1024;
			unit += 1;
		}
		return `${new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 }).format(size)} ${units[unit]}`;
	}

	async function requestPersistence() {
		error = '';
		if (!navigator.storage?.persist) {
			persistent = null;
			return;
		}
		try {
			persistent = await navigator.storage.persist();
		} catch (cause) {
			console.error('Could not request persistent storage', cause);
			error = m['offline.storage.persist_failed']();
		}
	}

	async function remove(bookId?: number) {
		const confirm = bookId === undefined
			? m['offline.storage.remove_all_confirm']()
			: m['offline.storage.remove_confirm']();
		if (!await confirmAction(confirm)) return;
		busy = true;
		error = '';
		notice = '';
		try {
			if (bookId === undefined) await removeAllBooks(currentAccount());
			else await removeBook(currentAccount(), bookId);
			await refresh();
			notice = m['offline.storage.removed']();
		} catch (cause) {
			console.error('Could not remove downloaded books', cause);
			error = m['offline.storage.failure']();
		} finally {
			busy = false;
		}
	}

	function updateCacheLimits(partial: Partial<ReaderCacheSettings>) {
		error = '';
		cacheSettings = saveReaderCacheSettings(partial);
		notice = m['offline.storage.cache_settings_saved']();
		void refresh();
	}

	async function clearReaderCache(bookId?: number) {
		const confirm = bookId === undefined
			? m['offline.storage.cache_clear_all_confirm']()
			: m['offline.storage.cache_clear_confirm']();
		if (!await confirmAction(confirm)) return;
		busy = true;
		error = '';
		notice = '';
		try {
			const account = currentAccount();
			if (bookId === undefined) await clearAllReaderCaches(account);
			else await clearBookReaderCache(account, bookId);
			await refresh();
			notice = m['offline.storage.cache_cleared']();
		} catch (cause) {
			console.error('Could not clear reader cache', cause);
			error = m['offline.storage.failure']();
		} finally {
			busy = false;
		}
	}

</script>

<section class="max-w-3xl space-y-5">
	<div class="space-y-1">
		<h3 class="font-semibold">{m['offline.storage.title']()}</h3>
		<p class="text-sm text-slate-600">{m['offline.storage.description']()}</p>
	</div>
	{#if !$offlineStatus.available}
		<p class="text-amber-800">{m['offline.storage.unavailable']()}</p>
	{:else}
		{#if error}<AppMessage kind="error" message={error} />{/if}
		{#if notice}<AppMessage kind="success" message={notice} />{/if}
		<dl class="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
			<dt class="font-medium">{m['offline.storage.usage']()}</dt><dd>{formatSize(usage)}</dd>
			<dt class="font-medium">{m['offline.storage.quota']()}</dt><dd>{formatSize(quota)}</dd>
			<dt class="font-medium">{m['offline.storage.persistence']()}</dt>
			<dd>
				{persistent === null ? m['offline.storage.persistence_unknown']()
					: persistent ? m['offline.storage.persistent']() : m['offline.storage.not_persistent']()}
			</dd>
		</dl>
		{#if typeof navigator !== 'undefined' && typeof navigator.storage?.persist === 'function' && persistent !== true}
			<button class="button-secondary rounded-md border border-slate-300 px-3 py-2 text-sm font-medium focus-visible:outline-2" onclick={requestPersistence}>
				{m['offline.storage.persist']()}
			</button>
		{/if}

		<div class="space-y-3">
			<h3 class="font-semibold">{m['offline.storage.books']()}</h3>
			{#if books.length}
				<ul class="divide-y divide-slate-200 rounded-md border border-slate-200">
					{#each books as item (item.book.id)}
						<li class="flex flex-wrap items-center justify-between gap-3 p-4">
							<div>
								<a class="font-medium underline-offset-4 hover:underline focus-visible:outline-2" href={`/books/${item.book.id}`}>{item.book.title}</a>
								{#if !item.fileIds.length}<p class="text-sm text-amber-800">{m['offline.storage.files_missing']()}</p>{/if}
							</div>
							<button class="text-sm font-medium text-red-700 underline focus-visible:outline-2" disabled={busy} onclick={() => remove(item.book.id)}>
								{m['offline.storage.remove']()}
							</button>
						</li>
					{/each}
				</ul>
				<button class="rounded-md border border-red-300 px-3 py-2 text-sm font-medium text-red-700 transition-colors enabled:hover:border-red-400 enabled:hover:bg-red-50 focus-visible:outline-2 disabled:opacity-60 disabled:cursor-not-allowed" disabled={busy} onclick={() => remove()}>
					{m['offline.storage.remove_all']()}
				</button>
			{:else}
				<p class="text-sm text-slate-600">{m['offline.storage.empty']()}</p>
			{/if}
		</div>

		<div class="space-y-3">
			<div>
				<h3 class="font-semibold">{m['offline.storage.cache_title']()}</h3>
				<p class="text-sm text-slate-600">{m['offline.storage.cache_description']()}</p>
			</div>
			<div class="grid gap-4 sm:grid-cols-2">
				<label class="block text-sm">
					<span class="font-medium">{m['offline.storage.cache_disk_limit']()}</span>
					<select
						class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus-visible:outline-2"
						value={cacheSettings.diskLimitBytes}
						disabled={busy}
						onchange={(event) => updateCacheLimits({ diskLimitBytes: Number((event.currentTarget as HTMLSelectElement).value) })}
					>
						{#each DISK_CACHE_LIMIT_OPTIONS as option (option)}
							<option value={option}>{formatSize(option)}</option>
						{/each}
					</select>
				</label>
				<label class="block text-sm">
					<span class="font-medium">{m['offline.storage.cache_memory_limit']()}</span>
					<select
						class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus-visible:outline-2"
						value={cacheSettings.memoryLimitBytes}
						disabled={busy}
						onchange={(event) => updateCacheLimits({ memoryLimitBytes: Number((event.currentTarget as HTMLSelectElement).value) })}
					>
						{#each MEMORY_CACHE_LIMIT_OPTIONS as option (option)}
							<option value={option}>{formatSize(option)}</option>
						{/each}
					</select>
				</label>
			</div>
			<p class="text-sm text-slate-600">
				<span class="font-medium text-slate-800">{m['offline.storage.cache_usage']()}:</span>
				{formatSize(readerCacheUsed)}
			</p>
			{#if cachedBooks.length}
				<ul class="divide-y divide-slate-200 rounded-md border border-slate-200">
					{#each cachedBooks as item (item.bookId)}
						<li class="flex flex-wrap items-center justify-between gap-3 p-4">
							<div>
								<a class="font-medium underline-offset-4 hover:underline focus-visible:outline-2" href={`/books/${item.bookId}`}>{item.title}</a>
								<p class="text-sm text-slate-600">{formatSize(item.totalBytes)}</p>
							</div>
							<button class="text-sm font-medium text-red-700 underline focus-visible:outline-2" disabled={busy} onclick={() => clearReaderCache(item.bookId)}>
								{m['offline.storage.cache_clear_book']()}
							</button>
						</li>
					{/each}
				</ul>
				<button class="rounded-md border border-red-300 px-3 py-2 text-sm font-medium text-red-700 transition-colors enabled:hover:border-red-400 enabled:hover:bg-red-50 focus-visible:outline-2 disabled:opacity-60 disabled:cursor-not-allowed" disabled={busy} onclick={() => clearReaderCache()}>
					{m['offline.storage.cache_clear_all']()}
				</button>
			{:else}
				<p class="text-sm text-slate-600">{m['offline.storage.cache_empty']()}</p>
			{/if}
		</div>

	{/if}

	<div class="space-y-3 border-t border-slate-200 pt-5">
		<div class="space-y-1">
			<h3 class="font-semibold">{m['settings.storage.quota_title']()}</h3>
			<p class="text-sm text-slate-600">{m['settings.storage.quota_description']()}</p>
		</div>
		{#if shelfError}
			<AppMessage kind="error" inline message={shelfError} />
		{:else if shelfStorage}
			<dl class="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
				<dt class="font-medium">{m['settings.storage.quota_books']()}</dt>
				<dd>{shelfStorage.usage.books} / {shelfStorage.limits.max_books === 0 ? m['catalog.private_shelf.unlimited']() : shelfStorage.limits.max_books}</dd>
				<dt class="font-medium">{m['settings.storage.quota_files']()}</dt>
				<dd>{shelfStorage.usage.total_files} / {shelfStorage.limits.max_files === 0 ? m['catalog.private_shelf.unlimited']() : shelfStorage.limits.max_files}</dd>
				<dt class="font-medium">{m['settings.storage.quota_bytes']()}</dt>
				<dd>{formatSize(shelfStorage.usage.total_bytes)} / {shelfStorage.limits.max_bytes === 0 ? m['catalog.private_shelf.unlimited']() : formatSize(shelfStorage.limits.max_bytes)}</dd>
			</dl>
		{:else}
			<p class="text-sm text-slate-600">{m['settings.storage.quota_loading']()}</p>
		{/if}
	</div>
</section>
