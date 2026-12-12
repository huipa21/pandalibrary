<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import { listArchivedBooks, unarchiveBook, type ArchivedBook } from '#lib/admin/api.js';
	import { panelClass, secondaryButton } from '#lib/admin/ui.js';
	import { pushToast } from '#lib/ui/toast.svelte.js';

	let books = $state<ArchivedBook[]>([]);
	let total = $state(0);
	let nextCursor = $state<string | null>(null);
	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let loadError = $state<unknown>(null);
	let actionError = $state('');
	let busyId = $state<number | null>(null);
	let loadingMore = $state(false);

	onMount(() => {
		const controller = new AbortController();
		void load(controller.signal);
		return () => controller.abort();
	});

	async function load(signal?: AbortSignal) {
		status = 'loading';
		loadError = null;
		try {
			const page = await listArchivedBooks({ signal });
			if (signal?.aborted) return;
			books = page.items;
			total = page.total;
			nextCursor = page.next_cursor ?? null;
			status = 'ready';
		} catch (cause) {
			if (signal?.aborted) return;
			console.error('Could not load archived books', cause);
			loadError = cause;
			status = 'error';
		}
	}

	async function loadMore() {
		const from = nextCursor;
		if (from === null || loadingMore) return;
		loadingMore = true;
		actionError = '';
		try {
			const page = await listArchivedBooks({ cursor: from });
			books = [...books, ...page.items];
			nextCursor = page.next_cursor ?? null;
		} catch (cause) {
			console.error('Could not load more archived books', cause);
			actionError = m['admin.archive.load_error']();
		} finally {
			loadingMore = false;
		}
	}

	async function restore(book: ArchivedBook) {
		if (busyId !== null) return;
		busyId = book.id;
		actionError = '';
		try {
			await unarchiveBook(book.id);
			books = books.filter((item) => item.id !== book.id);
			total = Math.max(0, total - 1);
			pushToast({ kind: 'success', message: m['admin.archive.restored']({ title: book.title }) });
		} catch (cause) {
			console.error('Could not restore the archived book', cause);
			actionError = m['admin.archive.restore_failed']();
		} finally {
			busyId = null;
		}
	}

	function archivedOn(value: string): string {
		return new Date(value).toLocaleDateString();
	}
</script>

<svelte:head>
	<title>{m['admin.archive.heading']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-8" aria-labelledby="archive-heading">
	<h1 id="archive-heading" class="sr-only">{m['admin.archive.heading']()}</h1>
	{#if status === 'error'}
		<AdminAlert message={m['admin.archive.load_error']()} error={loadError} onretry={() => load()} />
	{/if}
	{#if actionError}<AdminAlert message={actionError} />{/if}

	<section class={panelClass} aria-busy={status === 'loading'}>
		<div class="space-y-1">
			<h2 class="flex items-center gap-2 text-xl font-semibold text-slate-900">
				{m['admin.archive.heading']()}
				<span class="rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-600 tabular-nums">{total}</span>
			</h2>
			<p class="text-sm text-slate-600">{m['admin.archive.description']()}</p>
		</div>

		{#if status === 'loading'}
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.archive.loading']()}</p>
		{:else if status === 'ready' && books.length === 0}
			<p class="text-slate-600">{m['admin.archive.empty']()}</p>
		{:else if status === 'ready'}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="border-b border-slate-200 text-slate-600"><tr>
						<th scope="col" class="py-2 pr-4">{m['admin.archive.column_book']()}</th>
						<th scope="col" class="py-2 pr-4">{m['admin.archive.column_library']()}</th>
						<th scope="col" class="py-2 pr-4">{m['admin.archive.column_archived']()}</th>
						<th scope="col" class="py-2 pr-4">{m['admin.archive.column_actions']()}</th>
					</tr></thead>
					<tbody>
						{#each books as book (book.id)}
							<tr class="border-b border-slate-100">
								<td class="py-2 pr-4">
									<span class="font-medium text-slate-900">{book.title}</span>
									{#if book.authors.length}
										<span class="block text-xs text-slate-500">{book.authors.join(', ')}</span>
									{/if}
								</td>
								<td class="py-2 pr-4">{book.library_name}</td>
								<td class="py-2 pr-4">{archivedOn(book.archived_at)}</td>
								<td class="py-2 pr-4">
									<button
										type="button"
										class={secondaryButton}
										disabled={busyId === book.id}
										aria-busy={busyId === book.id}
										onclick={() => void restore(book)}
									>{m['admin.archive.restore']()}</button>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}

		{#if status === 'ready' && nextCursor !== null}
			<div class="flex justify-center">
				<button
					type="button"
					class={secondaryButton}
					disabled={loadingMore}
					aria-busy={loadingMore}
					onclick={() => void loadMore()}
				>{m['admin.archive.load_more']()}</button>
			</div>
		{/if}
	</section>
</section>
