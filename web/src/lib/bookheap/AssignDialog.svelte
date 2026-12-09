<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { translate } from '#lib/paging/translate.js';
	import { inputClass, primaryButton, secondaryButton } from '#lib/admin/ui.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import type { Library } from '#lib/admin/types.js';
	import type { Shelf } from '#lib/shelves/types.js';
	import { getSessionViewer, listAllShelves } from '#lib/shelves/api.js';
	import { assignHeapItems, assignPersonalHeapItems, MAX_ASSIGN_SHELVES, type HeapMode } from './api.js';
	import HeapDialog from './HeapDialog.svelte';
	import BulkResults from './BulkResults.svelte';
	import { heapErrorKey, summarizeResults, type BulkOutcome } from './results.js';
	import { partitionAssignable } from './selection.svelte.js';
	import { loadAssignTargets, shelfLabel, writableCollections } from './targets.js';
	import type { HeapItem } from './types.js';
	import { rememberLastAssignLibraryId, resolveAssignLibraryId } from './assign-library.js';

	interface Props {
		open: boolean;
		/** Selected items, captured when the dialog opened. */
		items: readonly HeapItem[];
		onclose: () => void;
		/** Called after the server accepted the request, with per-item outcomes. */
		onassigned: (outcome: BulkOutcome, shelfIds: number[]) => void;
		/** Personal assignments import into the viewer's own library, so no library picker is shown. */
		mode?: HeapMode;
	}

	let { open, items, onclose, onassigned, mode = 'public' }: Props = $props();

	let targetsStatus = $state<'loading' | 'ready' | 'error'>('loading');
	let targetsError = $state('');
	let libraries = $state<Library[]>([]);
	let shelves = $state<Shelf[]>([]);
	let libraryId = $state('');
	let shelfIds = $state<number[]>([]);
	let submitting = $state(false);
	let error = $state('');
	let libraryError = $state('');
	let outcome = $state<BulkOutcome | null>(null);
	let controller: AbortController | null = null;

	const partition = $derived(partitionAssignable(items));
	const titles = $derived(new Map(items.map((item) => [item.id, item.title])));
	const shelvesFull = $derived(shelfIds.length >= MAX_ASSIGN_SHELVES);

	$effect(() => {
		if (!open) return;
		libraryId = '';
		shelfIds = [];
		error = '';
		libraryError = '';
		outcome = null;
		submitting = false;
		void loadTargets();
		return () => controller?.abort();
	});

	async function loadTargets() {
		controller?.abort();
		const current = new AbortController();
		controller = current;
		targetsStatus = 'loading';
		targetsError = '';
		try {
			if (mode === 'personal') {
				const [allShelves, viewer] = await Promise.all([listAllShelves(current.signal), getSessionViewer()]);
				if (current.signal.aborted) return;
				// Personal assignments only pick collections; Favorites sorts first and the server caps at 20.
				shelves = writableCollections(allShelves, viewer).slice(0, MAX_ASSIGN_SHELVES);
				libraries = [];
				targetsStatus = 'ready';
				return;
			}
			const targets = await loadAssignTargets(current.signal);
			if (current.signal.aborted) return;
			libraries = targets.libraries;
			shelves = targets.shelves;
			const resolved = resolveAssignLibraryId(libraries, null);
			if (resolved !== null) libraryId = String(resolved);
			targetsStatus = 'ready';
		} catch (cause) {
			if (current.signal.aborted) return;
			targetsError = translate(heapErrorKey(cause, 'load_targets'));
			targetsStatus = 'error';
		}
	}

	function toggleShelf(id: number, checked: boolean) {
		if (checked && !shelfIds.includes(id) && !shelvesFull) shelfIds = [...shelfIds, id];
		else if (!checked) shelfIds = shelfIds.filter((shelf) => shelf !== id);
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (submitting || targetsStatus !== 'ready') return;
		let library: number | null = null;
		if (mode !== 'personal') {
			library = Number(libraryId);
			if (!Number.isInteger(library) || library <= 0) {
				libraryError = m['bh4.assign.library_required']();
				document.getElementById('bh4-assign-library')?.focus();
				return;
			}
		}
		libraryError = '';
		const ids = partition.assignable.map((item) => item.id);
		if (ids.length === 0) return;
		const sentShelves = [...shelfIds];
		submitting = true;
		error = '';
		try {
			const results = mode === 'personal'
				? await assignPersonalHeapItems({ ids, shelf_ids: sentShelves })
				: await assignHeapItems({ ids, library_id: library as number, shelf_ids: sentShelves });
			if (library !== null) rememberLastAssignLibraryId(library);
			const summary = summarizeResults('assign', ids, results, (id) => titles.get(id) ?? `#${id}`);
			onassigned(summary, sentShelves);
			if (summary.failures.length === 0) onclose();
			else {
				outcome = summary;
				await tick();
				document.getElementById('bh4-assign-done')?.focus();
			}
		} catch (cause) {
			error = translate(assignErrorKey(cause));
		} finally {
			submitting = false;
		}
	}

	/** Personal assignments have no library, so their error copy names only files and collections. */
	function assignErrorKey(cause: unknown): string {
		const key = heapErrorKey(cause, 'assign');
		if (mode !== 'personal') return key;
		if (key === 'bh4.assign.error_missing') return 'catalog.private_shelf.assign_error_missing';
		if (key === 'bh4.assign.error_invalid') return 'catalog.private_shelf.assign_error_invalid';
		return key;
	}
</script>

<HeapDialog
	{open}
	id="bh4-assign"
	title={mode === 'personal' ? m['catalog.private_shelf.assign_title']() : m['bh4.assign.title']()}
	busy={submitting}
	{onclose}
	initialFocus={mode === 'personal' ? '#bh4-assign-shelves' : '#bh4-assign-library'}
>
	{#if outcome}
		<BulkResults kind="assign" {outcome} />
		<div class="mt-6 flex justify-end">
			<button type="button" id="bh4-assign-done" class={primaryButton} onclick={onclose}>{m['bh4.dialog.close']()}</button>
		</div>
	{:else}
		<p class="mt-1 text-sm text-slate-600">{mode === 'personal'
			? m['catalog.private_shelf.assign_explanation']()
			: m['bh4.assign.explanation']()}</p>
		<p class="mt-3 text-sm font-medium" data-testid="bh4-assign-count">
			{m['bh4.assign.count']({ count: partition.assignable.length })}
		</p>
		{#if partition.skipped.length > 0}
			<p class="mt-1 text-sm text-amber-900" data-testid="bh4-assign-skipped">
				{m['bh4.assign.skipped']({ count: partition.skipped.length })}
			</p>
		{/if}
		{#if error}
			<AppMessage kind="error" class="mt-4" message={error} />
		{/if}

		{#if targetsStatus === 'loading'}
			<p use:showLoadingAfterDelay class="mt-4 text-sm text-slate-600" role="status">{m['bh4.assign.loading']()}</p>
		{:else if targetsStatus === 'error'}
			<AppMessage kind="error" inline class="mt-4" message={targetsError}
				action={{ label: m['admin.retry'](), onclick: loadTargets }} />
		{/if}

		<form class="mt-4 space-y-4" onsubmit={submit} novalidate>
			{#if mode !== 'personal'}
				<div class="grid gap-1">
					<label for="bh4-assign-library" class="text-sm font-medium">{m['bh4.assign.library']()}</label>
					<select
						id="bh4-assign-library"
						class={inputClass}
						bind:value={libraryId}
						required
						disabled={submitting}
						aria-disabled={targetsStatus !== 'ready' ? 'true' : undefined}
						aria-busy={targetsStatus === 'loading' ? 'true' : undefined}
						aria-invalid={libraryError ? 'true' : undefined}
						aria-describedby={libraryError ? 'bh4-assign-library-error' : undefined}
					>
						<option value="">{m['bh4.assign.library_choose']()}</option>
						{#each libraries as library (library.id)}
							<option value={String(library.id)}>{library.name}</option>
						{/each}
					</select>
					{#if libraryError}
						<p id="bh4-assign-library-error" class="text-sm text-red-800">{libraryError}</p>
					{/if}
					{#if targetsStatus === 'ready' && libraries.length === 0}
						<p class="text-sm text-slate-600">{m['bh4.assign.no_libraries']()}</p>
					{/if}
				</div>
			{/if}

			<fieldset
				id="bh4-assign-shelves"
				class="space-y-2"
				tabindex="-1"
				disabled={submitting || targetsStatus !== 'ready'}
			>
				<legend class="text-sm font-medium">{m['bh4.assign.shelves']()}</legend>
				<p class="text-xs text-slate-600">{m['bh4.assign.shelves_help']({ max: MAX_ASSIGN_SHELVES })}</p>
				{#if targetsStatus === 'ready' && shelves.length === 0}
					<p class="text-sm text-slate-600">
						{mode === 'personal' ? m['catalog.private_shelf.assign_no_collections']() : m['bh4.assign.no_shelves']()}
					</p>
				{:else}
					<ul class="max-h-48 space-y-1 overflow-y-auto rounded-md border border-slate-200 p-2">
						{#each shelves as shelf (shelf.id)}
							{@const checked = shelfIds.includes(shelf.id)}
							<li>
								<label class="flex items-center gap-2 text-sm">
									<input
										type="checkbox"
										{checked}
										disabled={!checked && shelvesFull}
										onchange={(event) => toggleShelf(shelf.id, event.currentTarget.checked)}
									/>
									<span>{shelfLabel(shelf)}</span>
								</label>
							</li>
						{/each}
					</ul>
				{/if}
			</fieldset>

			<div class="flex flex-wrap justify-end gap-3 pt-2">
				<button type="button" class={secondaryButton} disabled={submitting} onclick={onclose}>{m['bh4.dialog.cancel']()}</button>
				<button
					type="submit"
					class={primaryButton}
					disabled={submitting || targetsStatus !== 'ready' || (mode !== 'personal' && libraries.length === 0) || partition.assignable.length === 0}
				>{submitting
					? (mode === 'personal' ? m['catalog.private_shelf.assign_submitting']() : m['bh4.assign.submitting']())
					: (mode === 'personal' ? m['catalog.private_shelf.assign_submit']({ count: partition.assignable.length }) : m['bh4.assign.submit']({ count: partition.assignable.length }))}</button>
			</div>
		</form>
	{/if}
</HeapDialog>
