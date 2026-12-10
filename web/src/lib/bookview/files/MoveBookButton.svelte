<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onDestroy } from 'svelte';
	import { ApiError } from '#lib/api/client.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import { listAllLibraries, moveBook } from '#lib/catalog/api.js';
	import { filterControlClass } from '#lib/catalog/filter-styles.js';
	import type { Book, Library } from '#lib/catalog/types.js';
	import { libraryDisplayName } from '#lib/libraries/display-name.js';
	import * as m from '#lib/paraglide/messages.js';
	import { notifyBooksChanged } from '#lib/catalog/events.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import Icon from '../Icon.svelte';

	let { book, offline, onMoved }: {
		book: Book;
		offline: boolean;
		onMoved: (updated: Book) => void;
	} = $props();
	const dialogId = $props.id();
	let open = $state(false);
	let loading = $state(false);
	let busy = $state(false);
	let libraries = $state<Library[]>([]);
	let destination = $state('');
	let error = $state('');
	let controller: AbortController | null = null;
	onDestroy(() => controller?.abort());

	async function load() {
		controller?.abort();
		const request = new AbortController();
		controller = request;
		loading = true;
		libraries = [];
		error = '';
		try {
			const items = await listAllLibraries(request.signal);
			if (request.signal.aborted) return;
			// The viewer-scoped list contains live public libraries plus only the viewer's own personal shelf.
			const fromPersonalShelf = book.visibility === 'private';
			libraries = items.filter((library) => {
				if (library.id === book.library_id) return false;
				return library.personal === true ? !fromPersonalShelf : library.can_upload === true;
			});
		} catch (cause) {
			if (request.signal.aborted) return;
			console.error('Could not load destination libraries', cause);
			error = m['bv7.move_load_failure']();
		} finally {
			if (!request.signal.aborted) loading = false;
		}
	}

	function close() {
		open = false;
		controller?.abort();
	}

	async function move() {
		if (busy || offline || !destination) return;
		const libraryId = Number(destination);
		busy = true;
		error = '';
		try {
			const library = libraries.find((item) => item.id === libraryId);
			if (!library) throw new Error('The selected destination library is unavailable.');
			const updated = await moveBook(book.id, libraryId);
			onMoved(updated);
			close();
			pushToast({ kind: 'success', message: m['bv7.move_success']({ library: libraryDisplayName(library) }) });
			notifyBooksChanged();
			window.dispatchEvent(new Event('pandalibrary-libraries-changed'));
		} catch (cause) {
			console.error('Could not move the book', cause);
			error = cause instanceof ApiError && cause.problem?.detail ? cause.problem.detail : m['bv7.move_failure']();
		} finally {
			busy = false;
		}
	}
</script>

<button type="button" class="shell-icon-button" disabled={offline} aria-label={m['bv7.move_book']()} title={m['bv7.move_book']()} onclick={() => { open = true; destination = ''; void load(); }}>
	<Icon name="move" />
</button>
<DialogShell {open} id={dialogId} title={m['bv7.move_book']()} {busy} initialFocus="#bv7-move-destination" onclose={close}>
	<p class="mt-3 text-sm text-slate-600">{m['bv7.move_description']({ title: book.title })}</p>
	{#if loading}
		<p use:showLoadingAfterDelay role="status" class="mt-3 text-sm text-slate-600">{m['catalog.loading']()}</p>
	{:else if !error && !libraries.length}
		<p role="status" class="mt-3 text-sm text-slate-600">{m['bv7.move_empty']()}</p>
	{/if}
	<label class="mt-4 grid gap-2 text-sm font-medium">
		<span>{m['bv7.move_destination']()}</span>
		<select id="bv7-move-destination" class={filterControlClass} bind:value={destination} disabled={loading || busy || offline}>
			<option value="">{m['bv7.move_choose']()}</option>
			{#each libraries as library (library.id)}<option value={String(library.id)}>{libraryDisplayName(library)}</option>{/each}
		</select>
	</label>
	{#if error}
		<AppMessage kind="error" class="mt-3">
			<p class="min-w-0 flex-1">{error}</p>
			{#if !libraries.length}<button type="button" class="text-sm underline" disabled={loading || offline} onclick={() => void load()}>{m['catalog.retry']()}</button>{/if}
		</AppMessage>
	{/if}
	<div class="mt-5 flex justify-end gap-3 border-t border-slate-200 pt-4">
		<button type="button" class="rounded-lg border border-slate-300 px-4 py-2 text-sm font-medium hover:bg-slate-100 disabled:opacity-60" disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
		<button type="button" class="rounded-lg bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60" disabled={busy || loading || offline || !destination} aria-busy={busy} onclick={() => void move()}>{m['bv7.move_book']()}</button>
	</div>
</DialogShell>
