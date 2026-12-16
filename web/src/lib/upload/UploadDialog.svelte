<script lang="ts">
	import { tick } from 'svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import ProgressBar from '#lib/ui/ProgressBar.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import UploadDropzone from '#lib/upload/UploadDropzone.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { translate } from '#lib/paging/translate.js';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';
	import {
		UPLOAD_ACCEPT,
		filesFromDataTransfer,
		formatBytes,
		libraryUploadQueue,
		uploadPercent,
		type UploadQueue,
		type UploadRow
	} from './queue.svelte.js';

	interface Props {
		open: boolean;
		onclose: () => void;
		/** Fixed upload target. */
		libraryId: number;
		/** Overrides the library's shared queue. */
		queue?: UploadQueue;
		title?: string;
		description?: string;
	}

	let { open, onclose, libraryId, queue: providedQueue, title, description }: Props = $props();
	const queue = $derived(providedQueue ?? libraryUploadQueue(libraryId));

	let dialogElement = $state<HTMLDialogElement | null>(null);
	let fileInput = $state<HTMLInputElement | null>(null);
	let selectButton = $state<HTMLButtonElement | null>(null);
	let keepButton = $state<HTMLButtonElement | null>(null);
	let uploadButton = $state<HTMLButtonElement | null>(null);
	let confirming = $state(false);

	const counts = $derived(queue.counts);
	const settled = $derived(counts.uploaded + counts.duplicates + counts.failed);
	/** Paused uploads count as processed so the upload action does not reappear for them. */
	const finished = $derived(settled + counts.decisions);
	const hasResults = $derived(!queue.running && settled > 0);
	const canUpload = $derived(!queue.running && counts.pending > 0);
	/** Keep the action visible while a run is active, and before the first upload. */
	const showUpload = $derived(counts.pending > 0 || counts.uploading > 0 || (!queue.running && finished === 0));
	const size = $derived(formatBytes(queue.totalBytes, getLocale()));
	const limit = $derived(formatBytes(queue.maxBytes, getLocale()));
	const announcement = $derived(
		queue.running
			? m['upload.dialog.progress']({ finished, total: queue.rows.length })
			: hasResults
				? m['upload.dialog.result']({ uploaded: counts.uploaded, duplicates: counts.duplicates, failed: counts.failed })
				: ''
	);
	/** `upload.dialog.result` has no slot for paused uploads, so they announce separately. */
	const decisionAnnouncement = $derived(counts.decisions > 0 ? `${m['upload.decision.pending']()} (${counts.decisions})` : '');

	$effect(() => {
		if (!open || !dialogElement) return;
		const dialog = dialogElement;
		const originalFocusElement = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		dialog.showModal();
		selectButton?.focus();
		return () => {
			confirming = false;
			if (dialog.open) dialog.close();
			if (originalFocusElement?.isConnected) originalFocusElement.focus();
		};
	});

	$effect(() => {
		if (!queue.running) confirming = false;
	});

	function finishClose() {
		queue.dropDone();
		onclose();
	}

	async function requestClose() {
		if (!queue.running) {
			finishClose();
			return;
		}
		confirming = true;
		await tick();
		keepButton?.focus();
	}

	async function confirmStop() {
		await queue.abort();
		finishClose();
	}

	async function keepUploading() {
		confirming = false;
		await tick();
		selectButton?.focus();
	}

	/** The clicked control is disabled or removed afterwards, so focus moves to a stable one. */
	function clearAll() {
		queue.clear();
		selectButton?.focus();
	}

	async function retryFailed() {
		if (queue.running) return;
		const run = queue.retryFailed();
		await tick();
		uploadButton?.focus();
		await run;
	}

	function startUpload() {
		if (queue.running || counts.pending === 0) return;
		void queue.start();
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			if (confirming) void keepUploading();
			else void requestClose();
			return;
		}
		if (event.key === 'Tab') {
			const target = nextTrappedFocus(focusableWithin(dialogElement), document.activeElement, event.shiftKey);
			if (target) {
				event.preventDefault();
				target.focus();
			}
		}
	}

	function oncancel(event: Event) {
		event.preventDefault();
		void requestClose();
	}

	/** The browser can force-close a modal; keep the host state in sync. */
	function onNativeClose() {
		if (!open) return;
		if (queue.running) void queue.abort();
		finishClose();
	}

	function onpick() {
		if (!fileInput) return;
		queue.add(Array.from(fileInput.files ?? []));
		fileInput.value = '';
	}

	function ondrop(event: DragEvent) {
		event.preventDefault();
		const { files, ignored } = filesFromDataTransfer(event.dataTransfer);
		queue.add(files, ignored);
	}

	/** Stops files dropped outside the drop zone from navigating away. */
	function blockDrop(event: DragEvent) {
		event.preventDefault();
	}

	function statusText(row: UploadRow): string {
		if (row.error === 'decision_failed') return m['upload.decision.decision_failed']();
		if (row.error === 'maintenance') return m['upload.dialog.error_maintenance']();
		if (row.outcome === 'decision') return m['upload.decision.pending']();
		switch (row.status) {
			case 'pending':
				return m['upload.dialog.status_pending']();
			case 'uploading':
				return m['upload.dialog.status_uploading']({ percent: uploadPercent(row) });
			case 'done':
				return row.outcome === 'pending_review' ? m['upload.pending_review']() : m['upload.queued']();
			case 'error':
				if (row.error === 'limit' && row.limit) {
					return m['upload.error_limit']({
						used: formatBytes(row.limit.used, getLocale()),
						limit: formatBytes(row.limit.limit, getLocale()),
						window: translate(`upload.limit_window_${row.limit.window}`),
						minutes: Math.max(1, Math.ceil(row.limit.retry_after / 60))
					});
				}
				return row.error === 'quota' ? m['upload.dialog.error_quota']() : translate(`upload.dialog.error_${row.error ?? 'unknown'}`);
			default:
				return '';
		}
	}
</script>

{#if open}
	<dialog
		bind:this={dialogElement}
		class="fixed inset-0 m-auto max-h-[90dvh] w-[calc(100%-1.5rem)] max-w-2xl flex-col rounded-lg bg-white p-0 text-slate-950 shadow-xl open:flex"
		aria-labelledby="upload-dialog-title"
		aria-describedby="upload-dialog-description"
		{onkeydown}
		{oncancel}
		onclose={onNativeClose}
		ondragover={blockDrop}
		ondrop={blockDrop}
	>
		<div class="flex items-start justify-between gap-4 border-b border-slate-200 px-5 py-4">
			<div>
				<h2 id="upload-dialog-upload-title" class="text-lg font-semibold">{title}</h2>
				<p id="upload-dialog-upload-description" class="mt-1 text-sm text-slate-600">{description}</p>
			</div>
			<button
				type="button"
				class="grid size-8 shrink-0 place-items-center rounded-md text-slate-500 hover:bg-slate-100 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
				aria-label={m['upload.dialog.close']()}
				onclick={() => void requestClose()}
			>
				<svg aria-hidden="true" viewBox="0 0 20 20" class="size-5" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round"><path d="M5 5l10 10M15 5L5 15" /></svg>
			</button>
		</div>

		<div class="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
			<UploadDropzone
				label={m['upload.dialog.drop_zone']()}
				activeLabel={m['upload.dialog.drop_active']()}
				hint={m['upload.dialog.drop_hint']({ limit })}
				testId="bh3-drop-zone"
				disabled={!open}
				{ondrop}
			>
				<div class="flex flex-wrap justify-center gap-2">
					<button
						bind:this={selectButton}
						type="button"
						class="rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 app-focus-ring"
						onclick={() => fileInput?.click()}
					>{m['upload.dialog.select']()}</button>
					<button
						type="button"
						class="rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600 disabled:cursor-not-allowed disabled:opacity-50"
						disabled={queue.rows.length === 0 || queue.running}
						onclick={clearAll}
					>{m['upload.dialog.clear']()}</button>
				</div>
				<input
					bind:this={fileInput}
					type="file"
					multiple
					accept={UPLOAD_ACCEPT}
					class="hidden"
					tabindex="-1"
					aria-hidden="true"
					data-testid="upload-dialog-file-input"
					onchange={onpick}
				/>
			</UploadDropzone>

			{#if queue.rows.length > 0}
				<p
					class={[
						'rounded-md border px-3 py-2 text-sm font-medium',
						counts.failed > 0 ? 'border-amber-300 bg-amber-50 text-amber-900' : hasResults ? 'border-emerald-300 bg-emerald-50 text-emerald-900' : 'border-slate-200 bg-slate-50 text-slate-700'
					]}
					data-testid="upload-dialog-summary"
				>
					<span data-testid="upload-dialog-result">{m['upload.dialog.result']({ uploaded: counts.uploaded, duplicates: counts.duplicates, failed: counts.failed })}</span>
					<span aria-hidden="true"> · </span>
					<span>{m['upload.dialog.space_used']({ size })}</span>
				</p>
			{/if}

			{#if queue.unimported > 0}
				<AppMessage kind="warning" inline message={m['catalog.private_shelf.import_failed']({ count: queue.unimported })} />
			{/if}

			{#if queue.notice}
				<AppMessage kind="warning" dismissable onclose={() => queue.dismissNotice()}>
					<div class="min-w-0 flex-1 space-y-1 break-words">
						{#if queue.notice.unsupported.length > 0}
							<p>{m['upload.dialog.notice_unsupported']({ names: queue.notice.unsupported.join(', ') })}</p>
						{/if}
						{#if queue.notice.tooLarge.length > 0}
							<p>{m['upload.dialog.notice_too_large']({ limit, names: queue.notice.tooLarge.join(', ') })}</p>
						{/if}
						{#if queue.notice.ignored > 0}
							<p>{m['upload.dialog.notice_ignored']()}</p>
						{/if}
					</div>
				</AppMessage>
			{/if}

			{#if queue.stopped}
				<AppMessage kind="error"
					message={queue.stopped === 'unauthorized'
						? m['upload.dialog.stopped_unauthorized']()
						: queue.stopped === 'forbidden'
							? m['upload.dialog.stopped_forbidden']()
							: m['upload.dialog.stopped_maintenance']()} />
			{/if}

			{#if queue.rows.length === 0}
				<p class="py-4 text-center text-sm text-slate-600">{m['upload.dialog.empty']()}</p>
			{:else}
				<ul class="max-h-80 shrink-0 divide-y divide-slate-200 overflow-y-auto rounded-md border border-slate-200" aria-label={m['upload.dialog.list_label']()}>
					{#each queue.rows as row (row.id)}
						{@const percent = uploadPercent(row)}
						{@const decision = row.decision}
						<li
							class={['px-3 py-1.5', row.outcome === 'decision' ? 'bg-amber-50' : row.status === 'done' ? 'bg-emerald-50' : '']}
							data-status={row.status}
						>
							<div class="flex min-w-0 items-center gap-2">
								{#if row.status === 'done' && row.outcome !== 'decision'}
									<svg data-testid="upload-dialog-success-mark" aria-hidden="true" viewBox="0 0 24 24" class="size-4 shrink-0 rounded-full bg-emerald-700 p-0.5 text-white" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12 4 4L19 6" /></svg>
								{/if}
								<p class="min-w-0 flex-1 truncate text-sm font-medium leading-5" title={row.file.name}>{row.file.name}</p>
								<span class="shrink-0 text-xs tabular-nums text-slate-600">{formatBytes(row.file.size, getLocale())}</span>
								{#if row.status === 'pending' || row.status === 'uploading'}
									<span class={['shrink-0 text-xs', row.status === 'uploading' ? 'text-slate-600' : 'text-slate-500']} data-testid="upload-dialog-row-status">
										{statusText(row)}
									</span>
								{:else if row.status === 'done' && row.outcome}
									<span class={['shrink-0 text-xs', row.outcome === 'decision' ? 'text-amber-800' : 'text-emerald-800']} data-testid="upload-dialog-row-status">{statusText(row)}</span>
								{:else if row.status === 'error'}
									{#if row.error === 'duplicate_book' && row.duplicateOf !== null && !queue.running}
										<a class="min-w-0 max-w-[55%] break-words text-right text-xs text-red-700 underline underline-offset-2" href={`/books/${row.duplicateOf}`} onclick={finishClose} data-testid="upload-dialog-row-status">
											{statusText(row)}
										</a>
									{:else}
										<span class="min-w-0 max-w-[55%] break-words text-right text-xs text-red-700" data-testid="upload-dialog-row-status">
											{statusText(row)}
										</span>
									{/if}
								{/if}
								{#if row.status === 'pending'}
									<button
										type="button"
										class="grid size-7 shrink-0 place-items-center rounded text-slate-500 hover:bg-slate-100 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
										aria-label={m['upload.dialog.remove']({ name: row.file.name })}
										onclick={() => queue.remove(row.id)}
									>
										<Icon name="x" class="size-4" />
									</button>
								{/if}
							</div>
							{#if row.contentNotice}
								<p class="mt-1 text-xs text-slate-600" data-testid="upload-notice">
									{m['upload.dialog.notice_cross_library']({
										title: row.contentNotice.book_title,
										library: row.contentNotice.library_name
									})}
								</p>
							{/if}
							{#if decision && row.outcome === 'decision'}
								<div class="mt-2 space-y-2 rounded-md border border-amber-200 bg-white px-3 py-2" data-testid="upload-decision-panel">
									<div>
										<p class="text-sm font-medium leading-5">
											{decision.kind === 'restore' ? m['upload.decision.restore_title']() : m['upload.decision.title']()}
										</p>
										<p class="mt-1 text-xs text-slate-600">
											{#if decision.kind === 'restore'}
												{m['upload.decision.restore_hint']()}
											{:else}
												{m['upload.decision.hint']()}
											{/if}
										</p>
									</div>
									{#if decision.candidates && decision.candidates.length > 0}
										<ul class="space-y-1" aria-label={m['upload.decision.title']()}>
											{#each decision.candidates as candidate (candidate.book_id)}
												<li class="flex flex-wrap items-center gap-2">
													<span class="min-w-0 flex-1 truncate text-xs font-medium" title={candidate.title}>{candidate.title}</span>
													<span class="min-w-0 max-w-[40%] truncate text-xs text-slate-600">{candidate.library_name}</span>
													<span class="shrink-0 text-[0.6875rem] tabular-nums text-slate-500">#{candidate.score}</span>
													{#if decision.can_attach !== false && candidate.library_id === libraryId}
														<button
															type="button"
															class="shrink-0 rounded-md border border-slate-300 bg-white px-2 py-0.5 text-xs font-medium hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600 disabled:cursor-not-allowed disabled:opacity-50"
															disabled={row.busy}
															onclick={() => void queue.decide(row.id, 'attach', candidate.book_id)}
														>{m['upload.decision.attach']()}</button>
													{/if}
												</li>
											{/each}
										</ul>
									{/if}
									<div class="flex flex-wrap gap-2">
										{#if decision.kind === 'restore'}
											{#if decision.can_attach !== false}
												<button
													type="button"
													class="rounded-md bg-emerald-700 px-3 py-1 text-xs font-medium text-white hover:bg-emerald-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600 disabled:cursor-not-allowed disabled:opacity-50"
													disabled={row.busy}
													onclick={() => void queue.restore(row.id)}
												>{m['upload.decision.restore']()}</button>
											{/if}
										{:else if decision.book_id !== undefined && decision.can_attach !== false}
											<button
												type="button"
												class="rounded-md bg-emerald-700 px-3 py-1 text-xs font-medium text-white hover:bg-emerald-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600 disabled:cursor-not-allowed disabled:opacity-50"
												disabled={row.busy}
												onclick={() => void queue.decide(row.id, 'attach', decision.book_id)}
											>{m['upload.decision.attach']()}</button>
										{/if}
										<button
											type="button"
											class="rounded-md border border-slate-300 bg-white px-3 py-1 text-xs font-medium hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600 disabled:cursor-not-allowed disabled:opacity-50"
											disabled={row.busy}
											onclick={() => void queue.decide(row.id, 'new')}
										>{m['upload.decision.import_new']()}</button>
										<button
											type="button"
											class="rounded-md border border-red-300 bg-white px-3 py-1 text-xs font-medium text-red-700 hover:bg-red-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-red-600 disabled:cursor-not-allowed disabled:opacity-50"
											disabled={row.busy}
											onclick={() => void queue.decide(row.id, 'discard')}
										>{m['upload.decision.discard']()}</button>
									</div>
								</div>
							{/if}
							{#if row.status === 'uploading'}
								<ProgressBar
									class="mt-1"
									value={percent}
									max={100}
									label={m['upload.dialog.progress_label']({ name: row.file.name })}
									track="var(--color-slate-200)"
									fill="var(--color-emerald-600)"
								/>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</div>

		<p class="sr-only" aria-live="polite">{announcement}</p>
		<span class="sr-only" role="status">{decisionAnnouncement}</span>

		{#if confirming || showUpload || (!queue.running && counts.retryable > 0)}
			<div class="border-t border-slate-200 px-5 py-4">
				{#if confirming}
					<div class="space-y-3">
						<p class="text-sm" role="alert">{m['upload.dialog.confirm_close']()}</p>
						<div class="flex flex-wrap justify-end gap-2">
							<button
								bind:this={keepButton}
								type="button"
								class="rounded-md border border-slate-300 px-4 py-2 text-sm font-medium hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
								onclick={() => void keepUploading()}
							>{m['upload.dialog.confirm_continue']()}</button>
							<button
								type="button"
								class="rounded-md bg-red-700 px-4 py-2 text-sm font-medium text-white hover:bg-red-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-red-600"
								onclick={() => void confirmStop()}
							>{m['upload.dialog.confirm_stop']()}</button>
						</div>
					</div>
				{:else}
					<div class="flex flex-wrap items-center justify-end gap-2">
						{#if !queue.running && counts.retryable > 0}
							<button
								type="button"
								class="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
								onclick={() => void retryFailed()}
							>{m['upload.dialog.retry_failed']()}</button>
						{/if}
						{#if showUpload}
							<button
								bind:this={uploadButton}
								type="button"
								class="grid size-9 place-items-center rounded-md bg-emerald-700 text-white hover:bg-emerald-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600 aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
								aria-disabled={!canUpload}
								title={queue.running ? m['upload.dialog.uploading']() : m['upload.dialog.upload']()}
								onclick={startUpload}
							>
								<svg aria-hidden="true" viewBox="0 0 20 20" class="size-5" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M10 13V3m0 0L6 7m4-4l4 4M3 13v2a2 2 0 002 2h10a2 2 0 002-2v-2" /></svg>
								<span class="sr-only">{queue.running ? m['upload.dialog.uploading']() : m['upload.dialog.upload']()}</span>
							</button>
						{/if}
					</div>
				{/if}
			</div>
		{/if}
	</dialog>
{/if}

<style>
	dialog::backdrop {
		background: rgb(15 23 42 / 0.6);
	}
</style>
