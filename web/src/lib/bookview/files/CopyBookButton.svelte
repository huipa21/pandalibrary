<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import { copyBook } from '#lib/catalog/api.js';
	import { ApiError } from '#lib/api/client.js';
	import { notifyBooksChanged } from '#lib/catalog/events.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { getSessionViewer } from '#lib/shelves/api.js';
	import { isAdministrator } from '#lib/shelves/form.js';
	import type { Book } from '#lib/catalog/types.js';
	import Icon from '../Icon.svelte';

	let { book }: { book: Book } = $props();
	const dialogId = $props.id();
	let open = $state(false);
	let busy = $state(false);
	let error = $state('');
	let controller: AbortController | null = null;
	onDestroy(() => controller?.abort());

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
	const actionLabel = $derived(personal ? m['bv6.copy_to_library']() : m['bv6.copy_to_personal']());

	function beginRequest(): AbortController {
		controller?.abort();
		const request = new AbortController();
		controller = request;
		return request;
	}

	function close() {
		if (busy) return;
		open = false;
		controller?.abort();
	}

	function failureMessage(cause: unknown): string {
		if (cause instanceof ApiError && cause.problem?.code === 'quota_exceeded') {
			return m['catalog.private_shelf.quota_exceeded']();
		}
		return m['bv7.copy_failure']();
	}

	async function copy(): Promise<void> {
		if (busy) return;
		const request = beginRequest();
		busy = true;
		error = '';
		try {
			const result = await copyBook(book.id, request.signal);
			if (result.status === 'pending_review') {
				// Only a copy awaits review; the private source book is unchanged, so no refresh.
				pushToast({ kind: 'info', message: m['bv6.copy_choose']() });
			} else if (result.status === 'published') {
				// An administrator's copy went live; the private source book is unchanged.
				pushToast({ kind: 'success', message: m['bv7.copy_published']({ title: book.title }) });
				notifyBooksChanged();
				window.dispatchEvent(new Event('pandalibrary-libraries-changed'));
			} else if (result.status === 'exists') {
				pushToast({ kind: 'info', message: m['bv6.copy_exists']({ title: book.title }) });
			} else if (result.book) {
				const copyID = result.book.id;
				pushToast({
					kind: 'success',
					message: m['bv6.copy_success']({ title: book.title }),
					action: { label: m['bv6.copy_open'](), onclick: () => { void goto(`/books/${copyID}`); } }
				});
				notifyBooksChanged();
				window.dispatchEvent(new Event('pandalibrary-libraries-changed'));
			}
			open = false;
		} catch (cause) {
			if (request.signal.aborted) return;
			if (cause instanceof ApiError && cause.problem?.code === 'already_in_public_library') {
				// The public library already holds this file, so there is nothing to report as failed.
				pushToast({ kind: 'info', message: m['bv6.copy_library_exists']({ title: book.title }) });
				open = false;
				return;
			}
			console.error('Could not copy the book', cause);
			error = failureMessage(cause);
		} finally {
			busy = false;
		}
	}
</script>

<button
	type="button"
	class="shell-icon-button size-9"
	aria-label={actionLabel}
	title={actionLabel}
	onclick={() => { open = true; error = ''; }}
	data-testid="copy-book"
>
	<Icon name="copy" />
</button>
<DialogShell {open} id={dialogId} title={actionLabel} {busy} initialFocus={`#${dialogId}-submit`} onclose={close}>
	{#if personal}
		<p class="mt-3 text-sm text-slate-600">
			{isAdmin ? m['bv7.copy_empty_admin']() : m['bv7.copy_empty']()}
		</p>
	{:else}
		<p class="mt-3 text-sm text-slate-600">{m['bv7.copy_description']({ title: book.title })}</p>
	{/if}
	{#if error}
		<AppMessage kind="error" class="mt-3">
			<p class="min-w-0 flex-1">{error}</p>
		</AppMessage>
	{/if}
	<div class="mt-5 flex justify-end gap-3 border-t border-slate-200 pt-4">
		<button type="button" class="rounded-lg border border-slate-300 px-4 py-2 text-sm font-medium hover:bg-slate-100 disabled:opacity-60" disabled={busy} onclick={close}>{m['upload.dialog.close']()}</button>
		<button
			id={`${dialogId}-submit`}
			type="button"
			class="rounded-lg bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60"
			disabled={busy}
			aria-busy={busy}
			onclick={() => void copy()}
		>{actionLabel}</button>
	</div>
</DialogShell>
