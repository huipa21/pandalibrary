<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onDestroy } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import { shelfLabel } from '#lib/shelves/form.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { dangerButton, primaryButton, secondaryButton } from '#lib/admin/ui.js';
	import { controlButtonClass, controlIconClass, filterControlClass, iconControlClass } from './filter-styles.js';
	import { deleteBooks, archiveBooks, hideBooks, moveBooks, type BulkBookOutcome } from './api.js';
	import { loadCollectionTargets } from '#lib/shelves/addable.js';
	import { moveBooksToShelf, removeBooksFromShelf } from '#lib/shelves/api.js';
	import { shelfErrorKey } from '#lib/shelves/form.js';
	import { translate } from '#lib/paging/translate.js';
	import type { Book, BulkAction } from './types.js';
	import { notifyBooksChanged } from './events.js';

	type Dialog = 'move' | 'remove' | 'delete' | 'archive' | 'hide';
	type Target = { id: number; name: string };

	let {
		selected,
		shelfID,
		onexit,
		disabled = false,
		canMove = false,
		canDelete = false,
		canArchive = false,
		canRemove = false,
		canHide = false,
		/** 'submit' renders the review-submission copy for library-scope moves. */
		moveIntent = 'move',
		onfinished
	}: {
		selected: readonly Book[];
		excludeLibraryId?: number;
		shelfID?: number;
		onexit: () => void;
		disabled?: boolean;
		/** Library move permission (library scope) or collection move permission (collection scope). */
		canMove?: boolean;
		/** Library delete permission; never offered in collection scope. */
		canDelete?: boolean;
		/** Administrator archive permission; never offered in collection scope. */
		canArchive?: boolean;
		/** Collection membership removal permission; never offered in library scope. */
		canRemove?: boolean;
		/** Hiding is a personal-shelf feature; access to it is decided by the page. */
		canHide?: boolean;
		/** 'submit' renders the review-submission copy for library-scope moves. */
		moveIntent?: 'move' | 'submit';
		onfinished: (action: BulkAction, outcome: BulkBookOutcome) => void;
	} = $props();

	const mode = $derived(shelfID === undefined ? 'library' : 'collection');
	const moveDialogId = $derived(mode === 'library' ? 'catalog-bulk-move' : 'collection-bulk-move');
	let dialog = $state<Dialog | null>(null);
	let targets = $state<Target[]>([]);
	let destination = $state('');
	let loading = $state(false);
	let busy = $state(false);
	let error = $state('');
	let controller: AbortController | null = null;
	const ids = $derived([...new Set(selected.map((book) => book.id))]);
	const count = $derived(ids.length);
	const moveLabel = $derived(moveIntent === 'submit' ? m['catalog.selection.submit']() : m['catalog.selection.move']());
	const moveTitle = $derived(moveIntent === 'submit' ? m['catalog.selection.submit_title']() : m['catalog.selection.move_title']());
	const moveDescription = $derived(moveIntent === 'submit' ? m['catalog.selection.submit_description']({ count }) : m['catalog.selection.move_description']({ count }));

	onDestroy(() => controller?.abort());

	function beginRequest(): AbortController {
		controller?.abort();
		const request = new AbortController();
		controller = request;
		return request;
	}

	async function loadTargets() {
		if (mode !== 'collection') return;
		const request = beginRequest();
		loading = true;
		targets = [];
		error = '';
		try {
			const items: Target[] = (await loadCollectionTargets(shelfID!, request.signal))
				.map((shelf) => ({ id: shelf.id, name: shelfLabel(shelf) }));
			if (request.signal.aborted) return;
			targets = items;
		} catch (cause) {
			if (request.signal.aborted) return;
			console.error('Could not load collection move targets', cause);
			error = m['shelves.bulk.move_load_failure']();
		} finally {
			if (!request.signal.aborted) loading = false;
		}
	}

	function openMove() {
		if (disabled || count === 0) return;
		dialog = 'move';
		destination = '';
		error = '';
		if (mode === 'collection') {
			void loadTargets();
		} else {
			loading = false;
			targets = [];
		}
	}

	function openDelete() {
		if (disabled || count === 0) return;
		dialog = 'delete';
		error = '';
	}

	function openArchive() {
		if (!canArchive || disabled || count === 0) return;
		dialog = 'archive';
		error = '';
	}

	function openRemove() {
		if (disabled || count === 0) return;
		dialog = 'remove';
		error = '';
	}

	function openHide() {
		if (!canHide || disabled || count === 0) return;
		dialog = 'hide';
		error = '';
	}

	function close() {
		if (busy) return;
		dialog = null;
		controller?.abort();
	}

	function finish(action: BulkAction, outcome: BulkBookOutcome) {
		if (outcome.succeeded.length > 0) {
			// A hide removes books from every list, so it refreshes catalog data in both modes.
			if (action === 'hide' || mode === 'library') notifyBooksChanged();
			if (mode === 'collection') {
				window.dispatchEvent(new Event('pandalibrary-shelves-changed'));
			} else if (action === 'move-library') {
				window.dispatchEvent(new Event('pandalibrary-libraries-changed'));
			}
		}
		dialog = null;
		onfinished(action, outcome);
	}

	async function submitMove(event: SubmitEvent) {
		event.preventDefault();
		if (busy || loading || count === 0) return;
		let targetID = 0;
		if (mode === 'collection') {
			targetID = Number(destination);
			if (!targetID || !targets.some((item) => item.id === targetID)) {
				error = m['shelves.bulk.move_choose']();
				return;
			}
		}
		const request = beginRequest();
		busy = true;
		error = '';
		try {
			const outcome = mode === 'library'
				? await moveBooks(ids, request.signal)
				: await moveBooksToShelf(ids, shelfID!, targetID, request.signal);
			finish(mode === 'library' ? 'move-library' : 'move-collection', outcome);
		} catch (cause) {
			if (request.signal.aborted) return;
			error = translate(shelfErrorKey(cause, 'bulk'));
		} finally {
			busy = false;
		}
	}

	async function submitDelete() {
		if (busy || count === 0) return;
		const request = beginRequest();
		busy = true;
		error = '';
		try {
			finish('delete-library', await deleteBooks(ids, request.signal));
		} finally {
			busy = false;
		}
	}

	async function submitArchive() {
		if (busy || count === 0) return;
		const request = beginRequest();
		busy = true;
		error = '';
		try {
			finish('archive-library', await archiveBooks(ids, request.signal));
		} finally {
			busy = false;
		}
	}

	async function submitRemove() {
		if (busy || count === 0) return;
		const request = beginRequest();
		busy = true;
		error = '';
		try {
			finish('remove-collection', await removeBooksFromShelf(ids, shelfID!, request.signal));
		} catch (cause) {
			if (request.signal.aborted) return;
			error = translate(shelfErrorKey(cause, 'bulk'));
		} finally {
			busy = false;
		}
	}

	async function submitHide() {
		if (busy || count === 0) return;
		const request = beginRequest();
		busy = true;
		error = '';
		try {
			finish('hide', await hideBooks(ids, request.signal));
		} finally {
			busy = false;
		}
	}
</script>

<div class="flex min-w-0 flex-wrap items-center gap-2" role="group" aria-label={mode === 'library' ? m['catalog.selection.actions']() : m['shelves.bulk.actions']()} data-testid="selection-bulk-bar">
	<span class="text-sm text-slate-600" aria-live="polite" data-testid="selection-count">{m['catalog.books.selected']({ count })}</span>
	{#if mode === 'library' && canMove}
		<button type="button" class={controlButtonClass} {disabled} onclick={openMove} data-testid="selection-move">
			<Icon name="move" class={controlIconClass} />
			<span>{moveLabel}</span>
		</button>
	{/if}
	{#if mode === 'library' && canArchive}
		<button type="button" class={controlButtonClass} {disabled} onclick={openArchive} data-testid="selection-archive">
			<Icon name="archive" class={controlIconClass} />
			<span>{m['catalog.selection.archive']()}</span>
		</button>
	{/if}
	{#if mode === 'library' && canDelete}
		<button type="button" class={`${controlButtonClass} text-red-800`} {disabled} onclick={openDelete} data-testid="selection-delete">
			<Icon name="trash" class={controlIconClass} />
			<span>{m['catalog.selection.delete']()}</span>
		</button>
	{:else if mode === 'collection' && canMove}
		<button type="button" class={controlButtonClass} {disabled} onclick={openMove} data-testid="selection-move">
			<Icon name="move" class={controlIconClass} />
			<span>{m['shelves.bulk.move']()}</span>
		</button>
	{/if}
	{#if mode === 'collection' && canRemove}
		<button type="button" class={controlButtonClass} {disabled} onclick={openRemove} data-testid="selection-remove">
			<span>{m['shelves.bulk.remove']()}</span>
		</button>
	{/if}
	{#if canHide}
		<button type="button" class={controlButtonClass} {disabled} onclick={openHide} data-testid="selection-hide">
			<Icon name="eye-off" class={controlIconClass} />
			<span>{m['catalog.selection.hide']()}</span>
		</button>
	{/if}
	<button
		type="button"
		class={iconControlClass}
		aria-label={m['catalog.books.exit_multi_select']()}
		title={m['catalog.books.exit_multi_select']()}
		onclick={onexit}
		data-testid="selection-exit"
	>
		<Icon name="x" class={controlIconClass} />
	</button>
</div>

{#if mode === 'library'}
	<DialogShell open={dialog === 'move'} id={moveDialogId} title={moveTitle} busy={busy} initialFocus={`#${moveDialogId}-submit`} onclose={close}>
		<form onsubmit={submitMove} novalidate>
			<p class="mt-3 text-sm text-slate-600">{moveDescription}</p>
			{#if error}
				<AppMessage kind="error" class="mt-3" message={error} />
			{/if}
			<div class="mt-5 flex justify-end gap-3 border-t border-slate-200 pt-4">
				<button type="button" class={secondaryButton} disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
				<button id={`${moveDialogId}-submit`} type="submit" class={primaryButton} disabled={busy}>
					{moveLabel}
				</button>
			</div>
		</form>
	</DialogShell>
{:else}
	<DialogShell open={dialog === 'move'} id={moveDialogId} title={m['shelves.bulk.move_title']()} busy={busy} initialFocus={`#${moveDialogId}-destination`} onclose={close}>
		<form onsubmit={submitMove} novalidate>
			<p class="mt-3 text-sm text-slate-600">{m['shelves.bulk.move_description']({ count })}</p>
			{#if loading}
				<p use:showLoadingAfterDelay role="status" class="mt-3 text-sm text-slate-600">{m['catalog.loading']()}</p>
			{:else if !error && targets.length === 0}
				<p role="status" class="mt-3 text-sm text-slate-600">{m['shelves.bulk.move_empty']()}</p>
			{/if}
			<label class="mt-4 grid gap-2 text-sm font-medium">
				<span>{m['shelves.bulk.destination']()}</span>
				<select id={`${moveDialogId}-destination`} class={filterControlClass} bind:value={destination} disabled={loading || busy}>
					<option value="">{m['shelves.bulk.move_choose']()}</option>
					{#each targets as target (target.id)}
						<option value={String(target.id)}>{target.name}</option>
					{/each}
				</select>
			</label>
			{#if error}
				<AppMessage kind="error" class="mt-3">
					<p class="min-w-0 flex-1">{error}</p>
					{#if targets.length === 0}
						<button type="button" class="shrink-0 rounded-sm underline underline-offset-4 focus-visible:outline-2" disabled={loading || busy} onclick={loadTargets}>{m['catalog.retry']()}</button>
					{/if}
				</AppMessage>
			{/if}
			<div class="mt-5 flex justify-end gap-3 border-t border-slate-200 pt-4">
				<button type="button" class={secondaryButton} disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
				<button type="submit" class={primaryButton} disabled={busy || loading || !destination}>
					{m['shelves.bulk.move']()}
				</button>
			</div>
		</form>
	</DialogShell>
{/if}

<DialogShell open={dialog === 'hide'} id="catalog-bulk-hide" title={m['catalog.selection.hide_title']({ count })} busy={busy} initialFocus="#catalog-bulk-hide-cancel" onclose={close}>
	<p class="mt-3 text-sm text-slate-600">{m['catalog.selection.hide_description']({ count })}</p>
	<p class="mt-1 text-sm text-slate-700">{m['catalog.selection.hide_confirm']({ count })}</p>
	{#if error}<AppMessage kind="error" class="mt-3" message={error} />{/if}
	<div class="mt-5 flex flex-wrap justify-end gap-3 border-t border-slate-200 pt-4">
		<button id="catalog-bulk-hide-cancel" type="button" class={secondaryButton} disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
		<button type="button" class={primaryButton} disabled={busy} onclick={submitHide}>
			{m['catalog.selection.hide']()}
		</button>
	</div>
</DialogShell>

{#if mode === 'library'}
	<DialogShell open={dialog === 'delete'} id="catalog-bulk-delete" title={m['catalog.selection.delete_title']()} busy={busy} initialFocus="#catalog-bulk-delete-cancel" onclose={close}>
		<p class="mt-3 text-sm text-slate-700">{m['catalog.selection.delete_confirm']({ count })}</p>
		{#if error}<AppMessage kind="error" class="mt-3" message={error} />{/if}
		<div class="mt-5 flex flex-wrap justify-end gap-3 border-t border-slate-200 pt-4">
			<button id="catalog-bulk-delete-cancel" type="button" class={secondaryButton} disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
			<button type="button" class={dangerButton} disabled={busy} onclick={submitDelete}>
				{m['catalog.selection.delete']()}
			</button>
		</div>
	</DialogShell>
{:else}
	<DialogShell open={dialog === 'remove'} id="collection-bulk-remove" title={m['shelves.bulk.remove_title']()} busy={busy} initialFocus="#collection-bulk-remove-cancel" onclose={close}>
		<p class="mt-3 text-sm text-slate-700">{m['shelves.bulk.remove_confirm']({ count })}</p>
		{#if error}<AppMessage kind="error" class="mt-3" message={error} />{/if}
		<div class="mt-5 flex flex-wrap justify-end gap-3 border-t border-slate-200 pt-4">
			<button id="collection-bulk-remove-cancel" type="button" class={secondaryButton} disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
			<button type="button" class={primaryButton} disabled={busy} onclick={submitRemove}>
				{m['shelves.bulk.remove']()}
			</button>
		</div>
	</DialogShell>
{/if}

{#if mode === 'library'}
	<DialogShell open={dialog === 'archive'} id="catalog-bulk-archive" title={m['catalog.selection.archive_title']()} busy={busy} initialFocus="#catalog-bulk-archive-cancel" onclose={close}>
		<p class="mt-3 text-sm text-slate-600">{m['catalog.selection.archive_description']()}</p>
		<p class="mt-1 text-sm text-slate-700">{m['catalog.selection.archive_confirm']({ count })}</p>
		{#if error}<AppMessage kind="error" class="mt-3" message={error} />{/if}
		<div class="mt-5 flex flex-wrap justify-end gap-3 border-t border-slate-200 pt-4">
			<button id="catalog-bulk-archive-cancel" type="button" class={secondaryButton} disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
			<button type="button" class={primaryButton} disabled={busy} onclick={submitArchive}>
				{m['catalog.selection.archive']()}
			</button>
		</div>
	</DialogShell>
{/if}
