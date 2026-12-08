<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { ApiError, type ProblemDetails } from '#lib/api/client.js';
	import * as m from '#lib/paraglide/messages.js';
	import HeapDialog from '#lib/bookheap/HeapDialog.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { deleteUser, getAdminUser } from '#lib/admin/api.js';
	import { adminErrorKey } from '#lib/admin/form.js';
	import { dangerButton, secondaryButton, warningBox } from '#lib/admin/ui.js';
	import { translate } from '#lib/paging/translate.js';
	import type { AdminUserDetail, User } from '#lib/admin/types.js';
	import type { OwnedLibrary, UserDeletionWarning } from '#lib/libraries/types.js';

	let {
		users,
		onclose,
		ondeleted
	}: {
		/** Accounts to delete, or null while the dialog is closed. */
		users: User[] | null;
		onclose: () => void;
		ondeleted: (users: User[]) => void | Promise<void>;
	} = $props();

	const open = $derived(users !== null);
	let details = $state<AdminUserDetail[]>([]);
	let loading = $state(false);
	let loadError = $state('');
	let busy = $state(false);
	let error = $state('');
	let conflict = $state<UserDeletionWarning | null>(null);
	let conflictName = $state('');
	let request = 0;

	$effect(() => {
		const targets = users;
		const current = ++request;
		details = [];
		loading = false;
		loadError = '';
		error = '';
		conflict = null;
		conflictName = '';
		if (!targets || targets.length === 0) return;
		loading = true;
		void Promise.all(targets.map((user) => getAdminUser(user.id)))
			.then((loaded) => {
				if (current === request) details = loaded;
			})
			.catch((cause) => {
				if (current === request) loadError = translate(adminErrorKey(cause, 'load'));
			})
			.finally(() => {
				if (current === request) loading = false;
			});
	});

	function hasWarning(detail: UserDeletionWarning): boolean {
		return detail.has_private_books || detail.owned_libraries.length > 0;
	}

	function ownedNames(libraries: readonly OwnedLibrary[]): string {
		return libraries.map((library) => library.name).join(', ');
	}

	function warningFromProblem(problem: ProblemDetails | undefined): UserDeletionWarning {
		const raw = problem?.owned_libraries;
		const owned: OwnedLibrary[] = Array.isArray(raw)
			? raw.flatMap((entry) => {
				if (typeof entry !== 'object' || entry === null) return [];
				const item = entry as { id?: unknown; name?: unknown };
				return typeof item.id === 'number' && typeof item.name === 'string'
					? [{ id: item.id, name: item.name }]
					: [];
			})
			: [];
		return { owned_libraries: owned, has_private_books: problem?.has_private_books === true };
	}

	async function remove() {
		if (busy || loading) return;
		busy = true;
		error = '';
		const confirm = conflict !== null || details.some(hasWarning);
		const deleted: User[] = [];
		try {
			for (const detail of [...details]) {
				try {
					await deleteUser(detail.id, confirm);
				} catch (cause) {
					if (cause instanceof ApiError && cause.status === 409
						&& cause.problem?.code === 'user_deletion_requires_confirmation') {
						conflict = warningFromProblem(cause.problem);
						conflictName = detail.username;
						await ondeleted(deleted);
						return;
					}
					throw cause;
				}
				deleted.push(detail);
				details = details.filter((item) => item.id !== detail.id);
			}
			await ondeleted(deleted);
			onclose();
		} catch (cause) {
			error = translate(adminErrorKey(cause, 'delete'));
		} finally {
			busy = false;
		}
	}
</script>

<HeapDialog open={open} id="user-delete" title={m['admin.users.delete_heading']()} {busy} {onclose}
	initialFocus="#user-delete-cancel">
	<p class="mt-4">{m['admin.users.delete_intro']({ count: (details.length || users?.length || 0) })}</p>
	{#if loading}
		<p use:showLoadingAfterDelay class="mt-4 text-slate-600" role="status">{m['admin.users.delete_loading']()}</p>
	{:else if loadError}
		<AppMessage kind="error" class="mt-4" message={loadError} />
	{:else}
		<ul class="mt-4 space-y-3">
			{#each details as detail (detail.id)}
				<li class="space-y-2">
					<h3 class="font-semibold">{detail.username}</h3>
					{#if detail.owned_libraries.length > 0}
						<p class={warningBox}>{m['admin.users.delete_owned_libraries']({ username: detail.username, libraries: ownedNames(detail.owned_libraries) })}</p>
					{/if}
					{#if detail.has_private_books}
						<p class={warningBox}>{m['admin.users.delete_private_books']()}</p>
					{/if}
				</li>
			{/each}
		</ul>
		{#if conflict}
			<div class="mt-4 space-y-2">
				<p class="text-sm text-slate-600">{m['admin.users.delete_conflict_required']({ username: conflictName })}</p>
				{#if conflict.owned_libraries.length > 0}
					<p class={warningBox}>{m['admin.users.delete_owned_libraries']({ username: conflictName, libraries: ownedNames(conflict.owned_libraries) })}</p>
				{/if}
				{#if conflict.has_private_books}
					<p class={warningBox}>{m['admin.users.delete_private_books']()}</p>
				{/if}
			</div>
		{/if}
	{/if}
	{#if error}<AppMessage kind="error" class="mt-4" message={error} />{/if}
	<div class="mt-6 flex justify-end gap-3">
		<button id="user-delete-cancel" type="button" class={secondaryButton} disabled={busy} onclick={onclose}>{m['admin.cancel']()}</button>
		<button type="button" class={dangerButton} disabled={busy || loading || details.length === 0}
			onclick={remove}>
			{busy ? m['admin.users.deleting']() : conflict || details.some(hasWarning) ? m['admin.users.delete_confirm']() : m['admin.users.delete']()}
		</button>
	</div>
</HeapDialog>
