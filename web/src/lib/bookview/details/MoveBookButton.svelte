<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import Icon from '../Icon.svelte';
	import { moveBook } from '#lib/catalog/api.js';
	import { notifyBooksChanged } from '#lib/catalog/events.js';
	import { getSessionViewer } from '#lib/shelves/api.js';
	import { isAdministrator } from '#lib/shelves/form.js';
	import type { Book } from '#lib/catalog/types.js';

	let { book, offline, onMoved }: {
		book: Book;
		offline: boolean;
		onMoved: (updated: Book) => void;
	} = $props();

	type Mode = 'personal' | 'library';
	let mode = $state<Mode | null>(null);
	let busy = $state(false);
	let error = $state('');
	let controller: AbortController | null = null;
	// Administrators publish without review, so the dialog explains the outcome.
	let isAdmin = $state(false);

	onMount(() => {
		let active = true;
		void getSessionViewer().then(
			(viewer) => { if (active) isAdmin = isAdministrator(viewer); },
			() => { if (active) isAdmin = false; }
		);
		return () => { active = false; };
	});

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
		error = '';
	}

	function close() {
		if (busy) return;
		mode = null;
		controller?.abort();
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (busy || !mode) return;
		const request = beginRequest();
		busy = true;
		error = '';
		try {
			const result = await moveBook(book.id, request.signal);
			if (result.status === 'pending_review') {
				// Only a copy awaits review; the private source book is unchanged, so no refresh.
				pushToast({ kind: 'info', message: m['bv6.move_choose']() });
			} else if (result.status === 'published') {
				// An administrator's copy went live; the private source book is unchanged.
				pushToast({ kind: 'success', message: m['bv6.move_published']({ title: book.title }) });
				notifyBooksChanged();
				window.dispatchEvent(new Event('pandalibrary-libraries-changed'));
			} else if (result.book) {
				pushToast({ kind: 'success', message: m['bv6.move_success']({ title: book.title }) });
				onMoved(result.book);
				notifyBooksChanged();
				window.dispatchEvent(new Event('pandalibrary-libraries-changed'));
			}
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
	initialFocus={`#${dialogID}-submit`}
	onclose={close}
>
	<form onsubmit={submit} novalidate>
		{#if mode === 'personal'}
			<p class="mt-3 text-sm text-slate-600">{m['bv6.move_personal_confirm']({ title: book.title })}</p>
		{:else}
			<p class="mt-3 text-sm text-slate-600">
				{isAdmin ? m['bv6.move_library_description_admin']() : m['bv6.move_library_description']()}
			</p>
		{/if}
		{#if error}
			<AppMessage kind="error" class="mt-3">
				<p class="min-w-0 flex-1">{error}</p>
			</AppMessage>
		{/if}
		<div class="mt-5 flex justify-end gap-3 border-t border-slate-200 pt-4">
			<button type="button" class="rounded-md px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-60" disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
			<button
				id={`${dialogID}-submit`}
				type="submit"
				class="rounded-md bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60"
				disabled={busy}
			>
				{actionLabel}
			</button>
		</div>
	</form>
</DialogShell>
