<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import { formatBytes } from '#lib/upload/queue.svelte.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import {
		approveSubmission,
		approveSubmissions,
		listSubmissions,
		deleteSubmission,
		rejectSubmission,
		submissionFileURL,
		type Submission
	} from './uploads-api.js';

	let items = $state<Submission[]>([]);
	let cursor = $state<string | null>(null);
	let loading = $state(true);
	let busy = $state(false);
	let error = $state('');
	let selected = $state<Set<number>>(new Set());
	let preview = $state<Submission | null>(null);
	let rejecting = $state<Submission | null>(null);
	let deleting = $state<Submission | null>(null);
	let reason = $state('');
	let rejectError = $state('');
	let deleteError = $state('');

	onMount(() => {
		const controller = new AbortController();
		void load(controller.signal);
		return () => controller.abort();
	});

	async function load(signal?: AbortSignal) {
		loading = true;
		error = '';
		try {
			const page = await listSubmissions({}, signal);
			items = page.items;
			cursor = page.next_cursor;
			selected = new Set();
		} catch {
			error = m['admin.error.connection']();
		} finally {
			loading = false;
		}
	}

	async function loadMore() {
		if (!cursor) return;
		try {
			const page = await listSubmissions({ cursor });
			items = [...items, ...page.items];
			cursor = page.next_cursor;
		} catch {
			error = m['admin.error.connection']();
		}
	}

	function toggle(id: number) {
		const next = new Set(selected);
		if (next.has(id)) next.delete(id);
		else next.add(id);
		selected = next;
	}

	async function approve(ids: number[]) {
		if (busy || ids.length === 0) return;
		busy = true;
		error = '';
		try {
			if (ids.length === 1) await approveSubmission(ids[0]);
			else await approveSubmissions(ids);
			await load();
			if (!error) pushToast({ kind: 'success', message: m['uploads.review.approved']() });
		} catch {
			error = m['uploads.review.failed']();
		} finally {
			busy = false;
		}
	}

	function startReject(item: Submission) {
		rejecting = item;
		reason = '';
		rejectError = '';
	}

	async function confirmReject() {
		if (!rejecting || busy) return;
		if (reason.trim() === '') {
			rejectError = m['uploads.review.reason_required']();
			return;
		}
		busy = true;
		rejectError = '';
		try {
			await rejectSubmission(rejecting.id, reason.trim());
			rejecting = null;
			await load();
			if (!error) pushToast({ kind: 'success', message: m['uploads.review.rejected']() });
		} catch {
			rejectError = m['uploads.review.failed']();
		} finally {
			busy = false;
		}
	}

	function startDelete(item: Submission) {
		deleting = item;
		deleteError = '';
	}

	function closeDelete() {
		if (busy) return;
		deleting = null;
		deleteError = '';
	}

	async function confirmDelete() {
		if (!deleting || busy) return;
		busy = true;
		deleteError = '';
		try {
			await deleteSubmission(deleting.id);
			deleting = null;
			await load();
			if (!error) pushToast({ kind: 'success', message: m['uploads.review.deleted']() });
		} catch {
			deleteError = m['uploads.review.failed']();
		} finally {
			busy = false;
		}
	}

	function date(value: string): string {
		return new Date(value).toLocaleString();
	}
</script>

{#if loading}
	<p class="text-slate-600" role="status">{m['admin.loading']()}</p>
{:else if error}
	<AppMessage kind="error" inline message={error} action={{ label: m['catalog.retry'](), onclick: () => load() }} />
{:else if items.length === 0}
	<p class="text-slate-600">{m['uploads.review.empty']()}</p>
{:else}
	<div class="space-y-3">
		<div class="flex flex-wrap items-center gap-2">
			<p class="text-sm text-slate-600">{items.length}</p>
			<button
				type="button"
				class="ml-auto rounded-md bg-emerald-700 px-3 py-1.5 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-50"
				disabled={busy || selected.size === 0}
				onclick={() => void approve([...selected])}
			>{m['uploads.review.batch_approve']()}</button>
		</div>
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-slate-200 text-slate-600">
					<tr>
						<th scope="col" class="w-8 py-2 pr-2"><span class="sr-only">{m['uploads.review.approve']()}</span></th>
						<th scope="col" class="py-2 pr-4">{m['admin.imports.name']()}</th>
						<th scope="col" class="py-2 pr-4">{m['uploads.submitter']()}</th>
						<th scope="col" class="py-2 pr-4">{m['uploads.size']()}</th>
						<th scope="col" class="py-2 pr-4">{m['uploads.review.submitted_at']()}</th>
						<th scope="col" class="py-2 pr-4"><span class="sr-only">{m['uploads.review.preview']()}</span></th>
					</tr>
				</thead>
				<tbody>
					{#each items as item (item.id)}
						<tr class="border-b border-slate-100 align-top last:border-0">
							<td class="py-2 pr-2">
								<input
									type="checkbox"
									checked={selected.has(item.id)}
									aria-label={item.title || item.file_name}
									onchange={() => toggle(item.id)}
								/>
							</td>
							<td class="py-2 pr-4">
								<p class="font-medium break-words">{item.title || item.file_name}</p>
								<p class="break-words text-xs text-slate-500">{item.file_name}</p>
								{#if item.duplicate_of_item_id !== null}
									<p class="break-words text-xs text-amber-800">
										{#if item.duplicate_of_title}
											{#if item.duplicate_of_submitter}
												{m['uploads.review.identical']({
													title: item.duplicate_of_title,
													submitter: item.duplicate_of_submitter
												})}
											{:else}
												{m['uploads.review.identical_no_submitter']({ title: item.duplicate_of_title })}
											{/if}
										{:else}
											{m['uploads.review.identical_generic']()}
										{/if}
									</p>
								{/if}
							</td>
							<td class="py-2 pr-4 font-mono">{item.submitter || item.added_by || '—'}</td>
							<td class="py-2 pr-4 whitespace-nowrap">{formatBytes(item.size_bytes, getLocale())}</td>
							<td class="py-2 pr-4 whitespace-nowrap text-slate-600">
								<time datetime={item.created_at}>{date(item.created_at)}</time>
							</td>
							<td class="py-2 pr-4">
								<div class="flex flex-nowrap justify-end gap-1.5">
									<button
										type="button"
										class="rounded-md border border-slate-300 px-2 py-1 text-xs font-medium hover:bg-slate-100"
										onclick={() => (preview = item)}
									>{m['uploads.review.preview']()}</button>
									<button
										type="button"
										class="rounded-md bg-emerald-700 px-2 py-1 text-xs font-semibold text-white hover:bg-emerald-800 disabled:opacity-50"
										disabled={busy}
										onclick={() => void approve([item.id])}
									>{m['uploads.review.approve']()}</button>
									<button
										type="button"
										class="rounded-md border border-red-300 px-2 py-1 text-xs font-medium text-red-800 hover:bg-red-50"
										disabled={busy}
										onclick={() => startReject(item)}
									>{m['uploads.review.reject']()}</button>
									<button
										type="button"
										class="rounded-md border border-slate-300 px-2 py-1 text-xs font-medium hover:bg-slate-100"
										disabled={busy}
										onclick={() => startDelete(item)}
									>{m['uploads.review.delete']()}</button>
								</div>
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
	</div>
{/if}

<DialogShell
	open={preview !== null}
	id="submission-preview"
	title={preview ? preview.title || preview.file_name : m['uploads.preview.title']()}
	size="wide"
	onclose={() => (preview = null)}
>
	{#if preview}
		<div class="space-y-3">
			<p class="text-sm text-slate-600">{preview.file_name} · {formatBytes(preview.size_bytes, getLocale())}</p>
			{#if preview.has_cover && preview.cover_url}
				<img src={preview.cover_url} alt="" class="max-h-64 rounded-md border border-slate-200 object-contain" />
			{/if}
			{#if preview.format === 'pdf'}
				<iframe
					src={submissionFileURL(preview.id)}
					title={preview.title || preview.file_name}
					class="h-[60dvh] w-full rounded-md border border-slate-200"
				></iframe>
			{:else}
				<p class="rounded-md border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900">
					{m['uploads.preview.unsupported']()}
				</p>
			{/if}
		</div>
	{/if}
</DialogShell>

<DialogShell
	open={rejecting !== null}
	id="submission-reject"
	title={m['uploads.review.reject']()}
	onclose={() => (rejecting = null)}
>
	{#if rejecting}
		<form class="space-y-3" onsubmit={(event) => { event.preventDefault(); void confirmReject(); }}>
			<p class="text-sm font-medium break-words">{rejecting.title}</p>
			<label class="grid gap-1 text-sm font-medium">
				<span>{m['uploads.review.reason']()}</span>
				<textarea class="control-field min-h-24" bind:value={reason} maxlength="500" required></textarea>
			</label>
			{#if rejectError}<AppMessage kind="error" inline message={rejectError} />{/if}
			<div class="flex flex-wrap justify-end gap-2">
				<button
					type="button"
					class="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-100"
					onclick={() => (rejecting = null)}
				>{m['messages.back']()}</button>
				<button
					type="submit"
					class="rounded-md bg-red-700 px-4 py-2 text-sm font-semibold text-white hover:bg-red-800 disabled:opacity-60"
					disabled={busy}
				>{m['uploads.review.reject']()}</button>
			</div>
		</form>
	{/if}
</DialogShell>

<DialogShell
	open={deleting !== null}
	id="submission-delete"
	title={m['uploads.review.delete_title']()}
	busy={busy}
	onclose={closeDelete}
>
	{#if deleting}
		<div class="space-y-3">
			<p class="text-sm font-medium break-words">{deleting.title || deleting.file_name}</p>
			<p class="text-sm text-slate-600">{m['uploads.review.confirm_delete']()}</p>
			{#if deleteError}<AppMessage kind="error" inline message={deleteError} />{/if}
			<div class="flex flex-wrap justify-end gap-2">
				<button
					type="button"
					class="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-100 disabled:opacity-60"
					disabled={busy}
					onclick={closeDelete}
				>{m['admin.cancel']()}</button>
				<button
					type="button"
					class="rounded-md bg-red-700 px-4 py-2 text-sm font-semibold text-white hover:bg-red-800 disabled:opacity-60"
					disabled={busy}
					onclick={() => void confirmDelete()}
				>{m['uploads.review.delete']()}</button>
			</div>
		</div>
	{/if}
</DialogShell>
