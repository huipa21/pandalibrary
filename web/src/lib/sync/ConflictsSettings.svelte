<script lang="ts">
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { currentAccount, offlineAvailable, offlineStatus, refreshStatus, syncNow } from './client.js';
	import { discardMutation, outbox } from './db.js';
	import type { OutboxEntry, SyncMutation } from './types.js';

	let entries = $state<OutboxEntry[]>([]);
	let busy = $state(false);
	let error = $state('');
	let refreshVersion = 0;
	const conflicts = $derived(entries.filter((entry) => entry.status === 'stale' || entry.status === 'rejected'));

	onMount(() => {
		let previous: { account: number | null; pending: number; issues: number; syncing: boolean } | null = null;
		const unsubscribe = offlineStatus.subscribe((status) => {
			const changed = previous !== null && status.account !== null &&
				(previous.account !== status.account || previous.pending !== status.pending ||
					previous.issues !== status.issues || (previous.syncing && !status.syncing));
			previous = { account: status.account, pending: status.pending, issues: status.issues, syncing: status.syncing };
			if (changed) void refresh();
		});
		void refresh();
		return () => { refreshVersion += 1; unsubscribe(); };
	});

	async function refresh() {
		if (!offlineAvailable()) return;
		const version = ++refreshVersion;
		try {
			const saved = await outbox(currentAccount());
			if (version !== refreshVersion) return;
			entries = saved;
		} catch (cause) {
			console.error('Could not inspect queued changes', cause);
			if (version === refreshVersion) error = m['offline.storage.failure']();
		}
	}

	async function discard(sequence: number) {
		if (!await confirmAction(m['offline.outbox.discard_confirm']())) return;
		busy = true;
		error = '';
		try {
			await discardMutation(currentAccount(), sequence);
			await refreshStatus();
			await refresh();
		} catch (cause) {
			console.error('Could not discard the queued change', cause);
			error = m['offline.storage.failure']();
		} finally {
			busy = false;
		}
	}

	async function retry() {
		busy = true;
		error = '';
		try {
			await syncNow(true);
			await refresh();
		} catch (cause) {
			console.error('Could not retry queued changes', cause);
			error = m['offline.status.failed']();
		} finally {
			busy = false;
		}
	}

	function entityLabel(entity: SyncMutation['entity'] | 'notes'): string {
		switch (entity) {
			case 'reading_progress': return m['offline.outbox.progress']();
			case 'highlights': return m['offline.outbox.highlight']();
			case 'bookmarks': return m['offline.outbox.bookmark']();
			case 'page_annotations': return m['pv3.outbox.page_annotation']();
			case 'user_settings': return m['offline.outbox.setting']();
			case 'reading_sessions': return m['offline.outbox.session']();
			case 'user_books': return m['offline.outbox.book']();
			// Notes were folded into highlights, but a pre-upgrade outbox can still queue them.
			case 'notes': return m['offline.outbox.note']();
			default: return entity;
		}
	}

	function statusLabel(status: OutboxEntry['status']): string {
		return status === 'stale' ? m['offline.outbox.stale']() : m['offline.outbox.rejected']();
	}

	function queuedBookId(mutation: SyncMutation): number | null {
		const id = mutation.data.book_id;
		return typeof id === 'number' && Number.isSafeInteger(id) && id > 0 ? id : null;
	}
</script>

<section class="space-y-5">
	<p class="text-sm text-slate-600">{m['settings.conflicts.description']()}</p>
	{#if !$offlineStatus.available}
		<p class="text-amber-800">{m['offline.storage.unavailable']()}</p>
	{:else}
		{#if error}<p role="alert" class="rounded-md bg-red-50 p-3 text-red-800">{error}</p>{/if}
		{#if conflicts.length}
			<ul class="divide-y divide-slate-200 rounded-md border border-slate-200">
				{#each conflicts as entry (entry.sequence)}
					{@const bookId = queuedBookId(entry.mutation)}
					<li class="flex flex-wrap items-center justify-between gap-3 p-4">
						<div>
							<p class="font-medium">{entityLabel(entry.mutation.entity)}</p>
							<p class="text-sm text-slate-600">{statusLabel(entry.status)}</p>
							{#if entry.reason}<p class="text-sm text-slate-600">{m['offline.outbox.reason']({ reason: entry.reason })}</p>{/if}
							{#if bookId !== null}<a class="text-sm underline focus-visible:outline-2" href={`/books/${bookId}`}>{m['offline.outbox.book_reference']({ id: bookId })}</a>{/if}
						</div>
						<button class="text-sm font-medium text-red-700 underline focus-visible:outline-2" disabled={busy}
							onclick={() => discard(entry.sequence)}>{m['offline.outbox.discard']()}</button>
					</li>
				{/each}
			</ul>
			<button class="button-secondary rounded-md border border-slate-300 px-3 py-2 text-sm font-medium focus-visible:outline-2"
				disabled={busy || !$offlineStatus.online} onclick={retry}>{m['offline.retry_sync']()}</button>
		{:else}
			<p class="text-sm text-slate-600">{m['settings.conflicts.empty']()}</p>
		{/if}
	{/if}
</section>
