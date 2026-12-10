<script lang="ts">
	import { onDestroy } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import Icon from '../Icon.svelte';
	import { filterControlClass } from '#lib/catalog/filter-styles.js';
	import { listAllLibraries, moveBook, personalShelfInfo } from '#lib/catalog/api.js';
	import { notifyBooksChanged } from '#lib/catalog/events.js';
	import type { Book, Library } from '#lib/catalog/types.js';

	let { book, offline, onMoved }: {
		book: Book;
		offline: boolean;
		onMoved: (updated: Book) => void;
	} = $props();

	type Mode = 'personal' | 'library';
	let mode = $state<Mode | null>(null);
	let targets = $state<Library[]>([]);
	let destination = $state('');
	let loading = $state(false);
	let busy = $state(false);
	let error = $state('');
	let controller: AbortController | null = null;

	const personal = $derived(book.visibility === 'private');
	const actionLabel = $derived(personal ? m['bv6.move_to_library']() : m['bv6.move_to_personal']());
	const dialogID = 'book-move-dialog';

	onDestroy(() => controller?.abort());

	function beginRequest(): AbortController {
		controller?.abort();
		const request = new AbortController();
		controller = request;
		return request;
	}

	function open() {
		if (offline || book.can_move !== true) return;
		mode = personal ? 'library' : 'personal';
		destination = '';
		error = '';
		if (mode === 'library') void loadTargets();
	}

	async function loadTargets() {
		const request = beginRequest();
		loading = true;
		targets = [];
		error = '';
		try {
			const libraries = await listAllLibraries(request.signal);
			if (request.signal.aborted) return;
			targets = libraries.filter((library) =>
				library.personal !== true && library.can_upload !== false && library.id !== book.library_id
			);
		} catch (cause) {
			if (request.signal.aborted) return;
			console.error('Could not load move destinations', cause);
			error = m['bv6.move_load_failure']();
		} finally {
			if (!request.signal.aborted) loading = false;
		}
	}

	function close() {
		if (busy) return;
		mode = null;
		controller?.abort();
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (busy || !mode) return;
		if (mode === 'library' && !destination) {
			error = m['bv6.move_choose']();
			return;
		}
		const request = beginRequest();
		busy = true;
		error = '';
		try {
			const targetID = mode === 'personal'
				? (await personalShelfInfo(request.signal)).library.id
				: Number(destination);
			const updated = await moveBook(book.id, targetID, request.signal);
			pushToast({ kind: 'success', message: m['bv6.move_success']({ title: book.title }) });
			notifyBooksChanged();
			window.dispatchEvent(new Event('pandalibrary-libraries-changed'));
			onMoved(updated);
			mode = null;
		} catch (cause) {
			if (request.signal.aborted) return;
			console.error('Could not move the book', cause);
			error = m['bv6.move_failure']();
		} finally {
			busy = false;
		}
	}
</script>

<button
	type="button"
	class="shell-icon-button size-10"
	aria-label={actionLabel}
	title={offline ? m['bv6.move_offline']() : actionLabel}
	disabled={offline || book.can_move !== true}
	onclick={open}
	data-testid="move-book"
>
	<Icon name="move" class="size-5 shrink-0" />
</button>

<DialogShell
	open={mode !== null}
	id={dialogID}
	title={mode === 'personal' ? m['bv6.move_personal_title']() : m['bv6.move_library_title']()}
	{busy}
	initialFocus={mode === 'personal' ? `#${dialogID}-submit` : `#${dialogID}-destination`}
	onclose={close}
>
	<form onsubmit={submit} novalidate>
		{#if mode === 'personal'}
			<p class="mt-3 text-sm text-slate-600">{m['bv6.move_personal_confirm']({ title: book.title })}</p>
		{:else}
			<p class="mt-3 text-sm text-slate-600">{m['bv6.move_library_description']()}</p>
			{#if loading}
				<p role="status" class="mt-3 text-sm text-slate-600">{m['catalog.loading']()}</p>
			{:else if !error && targets.length === 0}
				<p role="status" class="mt-3 text-sm text-slate-600">{m['bv6.move_empty']()}</p>
			{/if}
			<label class="mt-4 grid gap-2 text-sm font-medium">
				<span>{m['bv6.move_destination']()}</span>
				<select id={`${dialogID}-destination`} class={filterControlClass} bind:value={destination} disabled={loading || busy}>
					<option value="">{m['bv6.move_choose']()}</option>
					{#each targets as target (target.id)}
						<option value={String(target.id)}>{target.name}</option>
					{/each}
				</select>
			</label>
		{/if}
		{#if error}
			<AppMessage kind="error" class="mt-3">
				<p class="min-w-0 flex-1">{error}</p>
				{#if mode === 'library' && targets.length === 0}
					<button type="button" class="shrink-0 rounded-sm underline underline-offset-4 focus-visible:outline-2" disabled={loading || busy} onclick={loadTargets}>{m['catalog.retry']()}</button>
				{/if}
			</AppMessage>
		{/if}
		<div class="mt-5 flex justify-end gap-3 border-t border-slate-200 pt-4">
			<button type="button" class="rounded-md px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-60" disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
			<button
				id={`${dialogID}-submit`}
				type="submit"
				class="rounded-md bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60"
				disabled={busy || loading || (mode === 'library' && !destination)}
			>
				{mode === 'personal' ? m['bv6.move_to_personal']() : m['bv6.move_to_library']()}
			</button>
		</div>
	</form>
</DialogShell>
