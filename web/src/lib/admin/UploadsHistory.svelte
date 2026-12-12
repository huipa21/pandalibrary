<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { BoundedPoller } from '#lib/admin/poller.js';
	import { linkClass } from '#lib/admin/ui.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import { formatTimestamp } from '#lib/admin/jobs.js';
	import { formatBytes } from '#lib/upload/queue.svelte.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { listUploads, type UploadApprovalState, type UploadEvent } from './uploads-api.js';

	const POLL_INTERVAL_MS = 3000;
	const POLL_MAX_TICKS = 100;

	let items = $state<UploadEvent[]>([]);
	let cursor = $state<string | null>(null);
	let loading = $state(true);
	let error = $state('');
	let query = $state('');
	let activeQuery = $state('');
	let epoch = 0;
	const poller = new BoundedPoller(() => pollOnce(), { intervalMs: POLL_INTERVAL_MS, maxTicks: POLL_MAX_TICKS });

	onMount(() => {
		let cancelled = false;
		void load().then(() => {
			if (!cancelled) startPolling();
		});
		return () => {
			cancelled = true;
			epoch += 1;
			poller.stop();
		};
	});

	function startPolling() {
		if (items.some((item) => item.status === 'importing')) poller.start();
	}

	async function pollOnce(): Promise<boolean> {
		try {
			const page = await listUploads({ q: activeQuery });
			items = page.items;
			cursor = page.next_cursor;
			return items.some((item) => item.status === 'importing');
		} catch {
			return false;
		}
	}

	async function load() {
		const request = ++epoch;
		loading = true;
		error = '';
		try {
			const page = await listUploads({ q: activeQuery });
			if (request !== epoch) return;
			items = page.items;
			cursor = page.next_cursor;
		} catch {
			if (request !== epoch) return;
			error = m['admin.error.connection']();
		} finally {
			if (request === epoch) loading = false;
		}
	}

	async function loadMore() {
		if (!cursor) return;
		const request = epoch;
		try {
			const page = await listUploads({ cursor, q: activeQuery });
			if (request !== epoch) return;
			items = [...items, ...page.items];
			cursor = page.next_cursor;
		} catch {
			error = m['admin.error.connection']();
		}
	}

	function search(event: SubmitEvent) {
		event.preventDefault();
		activeQuery = query.trim();
		poller.stop();
		void load().then(startPolling);
	}

	function clearSearch() {
		query = '';
		if (activeQuery === '') return;
		activeQuery = '';
		poller.stop();
		void load().then(startPolling);
	}

	function statusLabel(status: string): string {
		switch (status) {
			case 'pending_review':
				return m['uploads.status.pending_review']();
			case 'importing':
				return m['uploads.status.importing']();
			case 'imported':
				return m['uploads.status.imported']();
			case 'rejected':
				return m['uploads.status.rejected']();
			case 'failed':
				return m['uploads.status.failed']();
			case 'duplicate':
				return m['uploads.status.duplicate']();
			case 'deleted':
				return m['uploads.status.deleted']();
			default:
				return m['uploads.status.received']();
		}
	}

	function statusClass(status: string): string {
		if (status === 'imported') return 'border-green-300 bg-green-50 text-green-800';
		if (status === 'failed' || status === 'rejected') return 'border-red-300 bg-red-50 text-red-800';
		if (status === 'pending_review' || status === 'duplicate') return 'border-amber-300 bg-amber-50 text-amber-900';
		if (status === 'deleted') return 'border-slate-300 bg-slate-50 text-slate-700';
		return 'border-slate-300 bg-slate-50 text-slate-700';
	}

	function reviewLabel(state: UploadApprovalState): string {
		switch (state) {
			case 'pending_review':
				return m['uploads.review_state.pending']();
			case 'approving':
				return m['uploads.review_state.approved']();
			case 'rejected':
				return m['uploads.review_state.rejected']();
			case 'deleted':
				return m['uploads.review_state.deleted']();
			case 'legacy':
				return m['uploads.review_state.direct']();
			default:
				return '';
		}
	}

	function reviewClass(state: UploadApprovalState): string {
		if (state === 'approving') return 'border-green-300 bg-green-50 text-green-800';
		if (state === 'rejected') return 'border-red-300 bg-red-50 text-red-800';
		if (state === 'pending_review') return 'border-amber-300 bg-amber-50 text-amber-900';
		if (state === 'deleted') return 'border-slate-300 bg-slate-50 text-slate-700';
		return 'border-slate-300 bg-slate-50 text-slate-700';
	}
</script>

<div class="space-y-3">
	<div class="flex flex-wrap items-center gap-2">
		<form role="search" aria-label={m['uploads.search']()} class="flex w-full min-w-0 max-w-xs sm:max-w-sm" onsubmit={search}>
			<SearchField
				id="uploads-history-search"
				name="q"
				class="min-w-0 flex-1"
				label={m['uploads.search']()}
				placeholder={m['admin.imports.search_placeholder']()}
				bind:value={query}
				onclear={clearSearch}
			/>
		</form>
	</div>

	{#if error}
		<AppMessage kind="error" inline message={error} action={{ label: m['catalog.retry'](), onclick: () => load() }} />
	{:else if loading}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.imports.loading']()}</p>
	{:else if items.length === 0}
		<p class="text-slate-600">{activeQuery ? m['admin.imports.no_matches']() : m['uploads.empty']()}</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-slate-200 text-slate-600">
					<tr>
						<th scope="col" class="py-2 pr-4">{m['admin.imports.name']()}</th>
						<th scope="col" class="py-2 pr-4">{m['uploads.submitter']()}</th>
						<th scope="col" class="py-2 pr-4">{m['uploads.size']()}</th>
						<th scope="col" class="py-2 pr-4">{m['uploads.status']()}</th>
						<th scope="col" class="py-2 pr-4">{m['uploads.history.review']()}</th>
						<th scope="col" class="py-2 pr-4">{m['uploads.uploaded_at']()}</th>
					</tr>
				</thead>
				<tbody>
					{#each items as item (item.id)}
						<tr class="border-b border-slate-100 last:border-0">
							<td class="py-2 pr-4 font-medium break-words">
								{#if item.book_id !== null}
									<a class={linkClass} href={`/books/${item.book_id}`}>{item.title || item.file_name}</a>
								{:else}
									{item.title || item.file_name}
								{/if}
							</td>
							<td class="py-2 pr-4 font-mono">{item.username || item.user_id}</td>
							<td class="py-2 pr-4 whitespace-nowrap">{formatBytes(item.size_bytes, getLocale())}</td>
							<td class="py-2 pr-4">
								<span class={`whitespace-nowrap rounded-full border px-2 py-0.5 text-xs ${statusClass(item.status)}`}>
									{statusLabel(item.status)}
								</span>
							</td>
							<td class="py-2 pr-4">
								{#if item.approval_state === ''}
									<span class="text-slate-400">—</span>
								{:else}
									<span class={`whitespace-nowrap rounded-full border px-2 py-0.5 text-xs ${reviewClass(item.approval_state)}`}>
										{reviewLabel(item.approval_state)}
									</span>
								{/if}
								{#if item.reviewed_by !== '' && (item.approval_state === 'approving' || item.approval_state === 'rejected' || item.approval_state === 'deleted')}
									<p class="mt-1 text-xs text-slate-500">{m['uploads.review_state.by']({ name: item.reviewed_by })}</p>
								{/if}
							</td>
							<td class="py-2 pr-4 whitespace-nowrap text-slate-600">
								<time datetime={item.created_at}>{formatTimestamp(item.created_at)}</time>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		{#if cursor}
			<button
				type="button"
				class="rounded-md border border-slate-300 px-3 py-1.5 text-sm font-medium hover:bg-slate-100"
				onclick={() => void loadMore()}
			>{m['messages.load_more']()}</button>
		{/if}
	{/if}
</div>
