<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import PagerFooter from '#lib/admin/PagerFooter.svelte';
	import UserDialog from '#lib/admin/UserDialog.svelte';
	import UserDeleteDialog from '#lib/admin/UserDeleteDialog.svelte';
	import { createUser, listAdminUsers, resetUserPassword, revokeUserCredentials, updateUser } from '#lib/admin/api.js';
	import { adminErrorKey, userPatch, type UserFormDraft } from '#lib/admin/form.js';
	import { formatTimestamp } from '#lib/admin/jobs.js';
	import type { User } from '#lib/admin/types.js';
	import { panelClass } from '#lib/admin/ui.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, helpControlClass, iconControlClass, primaryIconControlClass } from '#lib/catalog/filter-styles.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import { translate } from '#lib/paging/translate.js';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import HelpPopover from '#lib/ui/HelpPopover.svelte';
	import { currentAccount, deactivateOffline } from '#lib/sync/client.js';
	import { withSessionLock } from '#lib/sync/engine.js';

	const users = new CursorPager<User>();
	let creating = $state(false);
	let editingUser = $state<User | null>(null);
	let actionInProgress = $state(false);
	let actionError = $state('');
	let query = $state('');
	let selectedIDs = $state<number[]>([]);
	let deleteTargets = $state<User[] | null>(null);
	const selected = $derived(users.items.filter((user) => selectedIDs.includes(user.id)));
	const single = $derived(selected.length === 1 ? selected[0] : null);
	const allSelected = $derived(users.items.length > 0 && selected.length === users.items.length);
	const dialogOpen = $derived(creating || editingUser !== null || deleteTargets !== null);
	const busy = $derived(dialogOpen || actionInProgress);
	const bulkToggle = $derived(selected.length > 0 && selected.every((user) => user.disabled) ? 'enable' : 'disable');
	const bulkToggleLabel = $derived(bulkToggle === 'enable' ? m['admin.users.enable']() : m['admin.users.disable']());
	const bulkToggleDisabled = $derived(bulkToggle === 'enable'
		? !selected.some((user) => user.disabled)
		: !selected.some((user) => !user.disabled));

	onMount(() => { void users.reset((cursor, signal) => listAdminUsers({ cursor, signal })); });
	onDestroy(() => users.dispose());

	function search(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		const q = query.trim();
		selectedIDs = [];
		void users.reset((cursor, signal) => listAdminUsers({ cursor, signal, q }));
	}

	function clearSearch() {
		if (busy) return;
		query = '';
		selectedIDs = [];
		void users.reset((cursor, signal) => listAdminUsers({ cursor, signal }));
	}

	function select(id: number, checked: boolean) {
		selectedIDs = checked ? [...selectedIDs, id] : selectedIDs.filter((value) => value !== id);
	}

	async function createAccount(input: UserFormDraft): Promise<string | null> {
		actionError = '';
		try {
			await createUser({
				username: input.username,
				displayName: input.displayName,
				email: input.email ?? '',
				password: input.password,
				role: input.role
			});
			// Close first so the receipt is not pushed behind the modal's top layer.
			creating = false;
			pushToast({ kind: 'success', message: m['admin.users.form.success_create']() });
			await users.reload();
			return null;
		} catch (cause) {
			return translate(adminErrorKey(cause, 'create'));
		}
	}

	async function updateAccount(input: UserFormDraft): Promise<string | null> {
		const user = editingUser;
		if (!user) return m['ux8.change_failed']();
		const result = userPatch(user, input);
		if (!result.ok && (result.error !== 'no_changes' || !input.password)) {
			return translate(`admin.users.form.error.${result.error}`);
		}
		const patch = result.ok ? result.patch : {};
		actionError = '';
		let failing: 'reset' | 'update' = input.password ? 'reset' : 'update';
		try {
			const self = user.id === currentAccount();
			if (input.password) {
				await withSessionLock(async () => {
					await resetUserPassword(user.id, input.password);
					if (self) await deactivateOffline();
				});
			}
			failing = 'update';
			if (Object.keys(patch).length > 0) await updateUser(user.id, patch);
			if (self && input.password) {
				window.location.assign('/login');
				return null;
			}
			if (self) {
				window.location.reload();
				return null;
			}
			// Close first so the receipt is not pushed behind the modal's top layer.
			editingUser = null;
			pushToast({
				kind: 'success',
				message: input.password
					? m['admin.users.form.success_password_reset']()
					: m['admin.users.form.success_update']()
			});
			await users.reload();
			return null;
		} catch (cause) {
			return translate(adminErrorKey(cause, failing));
		}
	}

	async function bulk(action: 'enable' | 'disable' | 'revoke' | 'delete') {
		if (busy || selected.length === 0) return;
		const targets = selected
			.filter((user) => action === 'enable' ? user.disabled : action === 'disable' ? !user.disabled : true)
			.sort((a, b) => Number(a.id === currentAccount()) - Number(b.id === currentAccount()));
		if (targets.length === 0) return;
		if (action === 'delete') {
			deleteTargets = targets;
			return;
		}
		const labels = {
			enable: m['admin.users.enable'](), disable: m['admin.users.disable'](),
			revoke: m['ux8.revoke']()
		};
		const warning = action === 'disable' || action === 'revoke' ? m['admin.users.bulk_credentials_warning']() : '';
		if (!await confirmAction(m['admin.users.bulk_confirm']({
			action: labels[action], users: targets.map((user) => user.username).join(', '), warning
		}))) return;
		actionInProgress = true;
		actionError = '';
		let completed = 0;
		let failed = false;
		try {
			for (const user of targets) {
				const self = user.id === currentAccount();
				if (action === 'revoke') {
					await withSessionLock(async () => {
						await revokeUserCredentials(user.id);
						if (self) await deactivateOffline();
					});
				} else {
					await updateUser(user.id, { disabled: action === 'disable' });
				}
				completed += 1;
				selectedIDs = selectedIDs.filter((id) => id !== user.id);
				if (self && action === 'revoke') {
					window.location.assign('/login');
					return;
				}
			}
		} catch (cause) {
			failed = true;
			actionError = translate(adminErrorKey(cause, 'update'));
		} finally {
			await users.reload();
			actionInProgress = false;
		}
		// A partial failure still carries the count; the error box names the failure.
		pushToast({
			kind: failed ? 'warning' : 'success',
			message: m['admin.users.bulk_completed']({ count: completed })
		});
	}

	async function usersDeleted(deleted: User[]) {
		if (deleted.length === 0) return;
		selectedIDs = selectedIDs.filter((id) => !deleted.some((user) => user.id === id));
		pushToast({ kind: 'success', message: m['admin.users.bulk_completed']({ count: deleted.length }) });
		await users.reload();
	}

	async function revokeSingle(): Promise<string | null> {
		const user = editingUser;
		if (!user || actionInProgress) return null;
		const confirmed = await confirmAction(m['admin.users.bulk_confirm']({
			action: m['ux8.revoke'](),
			users: user.username,
			warning: m['admin.users.bulk_credentials_warning']()
		}));
		if (!confirmed) return null;
		actionInProgress = true;
		actionError = '';
		try {
			const self = user.id === currentAccount();
			await withSessionLock(async () => {
				await revokeUserCredentials(user.id);
				if (self) await deactivateOffline();
			});
			editingUser = null;
			selectedIDs = selectedIDs.filter((id) => id !== user.id);
			await users.reload();
			if (self) window.location.assign('/login');
			else pushToast({ kind: 'success', message: m['admin.users.bulk_completed']({ count: 1 }) });
			return null;
		} catch (cause) {
			return translate(adminErrorKey(cause, 'update'));
		} finally {
			actionInProgress = false;
		}
	}
</script>

<svelte:head>
	<title>{m['admin.users.heading']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-8" aria-labelledby="users-heading">
	<h1 id="users-heading" class="sr-only">{m['admin.users.heading']()}</h1>
	{#if actionError}<AdminAlert message={actionError} />{/if}

	<UserDialog open={creating} mode="create" onclose={() => (creating = false)} onsave={createAccount} />
	{#if editingUser}
		<UserDialog open mode="edit" user={editingUser} onclose={() => (editingUser = null)} onsave={updateAccount} onrevoke={revokeSingle} />
	{/if}
	<UserDeleteDialog users={deleteTargets} onclose={() => (deleteTargets = null)} ondeleted={usersDeleted} />

	<section class={panelClass} aria-busy={users.status === 'loading'}>
		<div class="flex flex-wrap items-center gap-2">
			<form role="search" aria-label={m['admin.users.search']()} class="flex min-w-0 w-full max-w-xs sm:max-w-sm" onsubmit={search}>
				<SearchField
					id="admin-users-search"
					name="q"
					class="min-w-0 flex-1"
					label={m['admin.users.search']()}
					placeholder={m['admin.users.selector.search_placeholder']()}
					bind:value={query}
					disabled={busy}
					onclear={clearSearch}
				/>
			</form>
			{#if selected.length > 0}
				<span class="text-sm text-slate-600">{m['admin.users.selected_count']({ count: selected.length })}</span>
			{/if}
			<div class="ml-auto flex items-center gap-2">
				<HelpPopover popoverId="users-help" label={m['admin.accounts.heading']()}>
					{#snippet trigger({ expanded, controls, toggle })}
						<button
							type="button"
							class={helpControlClass}
							aria-label={m['admin.accounts.heading']()}
							title={m['admin.accounts.heading']()}
							aria-expanded={expanded}
							aria-controls={controls}
							onclick={toggle}
						>
							<Icon name="info" class={controlIconClass} />
						</button>
					{/snippet}
					<p>{m['admin.accounts.cli']()}</p>
					<ul class="list-disc space-y-1 pl-6">
						<li><code class="rounded bg-slate-100 px-1">pandalibrary user create --username &lt;name&gt;</code></li>
						<li><code class="rounded bg-slate-100 px-1">pandalibrary user reset-password --username &lt;name&gt;</code></li>
					</ul>
					<p>{m['admin.accounts.ids']()}</p>
				</HelpPopover>
				<button
					type="button"
					class={iconControlClass}
					aria-label={m['admin.users.edit']()}
					title={m['admin.users.edit']()}
					disabled={busy || !single}
					onclick={() => (editingUser = single)}
				>
					<Icon name="pencil" class={controlIconClass} />
				</button>
				<button
					type="button"
					class={iconControlClass}
					aria-label={bulkToggleLabel}
					title={bulkToggleLabel}
					disabled={busy || bulkToggleDisabled}
					onclick={() => bulk(bulkToggle)}
				>
					<Icon name="ban" class={controlIconClass} />
				</button>
				<button
					type="button"
					class={`${iconControlClass} control-danger`}
					aria-label={m['admin.users.delete']()}
					title={m['admin.users.delete']()}
					disabled={busy || selected.length === 0}
					onclick={() => bulk('delete')}
				>
					<Icon name="trash" class={controlIconClass} />
				</button>
				<button
					type="button"
					class={primaryIconControlClass}
					aria-label={m['admin.users.create_label']()}
					title={m['admin.users.create_label']()}
					disabled={busy}
					onclick={() => (creating = true)}
				>
					<Icon name="plus" class={controlIconClass} />
				</button>
			</div>
			</div>
			{#if users.status === 'error'}
			<AdminAlert message={translate(adminErrorKey(users.error, 'load'))} error={users.error} onretry={() => users.retry()} />
		{:else if users.status !== 'ready'}
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.users.list_loading']()}</p>
		{:else if users.empty}
			<p class="text-slate-600">{m['admin.users.list_empty']()}</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="border-b border-slate-200 text-slate-600"><tr>
						<th scope="col" class="py-2 pr-4">
							<div class="flex items-center gap-2">
								<input type="checkbox" aria-label={m['admin.users.select_all']()} checked={allSelected}
									indeterminate={selected.length > 0 && !allSelected} disabled={busy}
									onchange={(event) => (selectedIDs = event.currentTarget.checked ? users.items.map((user) => user.id) : [])} />
								#
							</div>
						</th>
						<th scope="col" class="py-2 pr-4">{m['admin.users.username_label']()}</th>
						<th scope="col" class="py-2 pr-4">{m['admin.users.display_name_label']()}</th>
						<th scope="col" class="py-2 pr-4">{m['admin.users.role_label']()}</th>
						<th scope="col" class="py-2 pr-4">{m['admin.users.email_label']()}</th>
						<th scope="col" class="py-2 pr-4">{m['ux8.status']()}</th>
						<th scope="col" class="py-2 pr-4">{m['admin.users.created_label']()}</th>
						<th scope="col" class="py-2 pr-4">{m['admin.users.updated_label']()}</th>
					</tr></thead>
					<tbody>
						{#each users.items as user, index (user.id)}
							<tr class={`border-b border-slate-100 ${selectedIDs.includes(user.id) ? 'bg-slate-50' : ''}`}>
								<td class="py-2 pr-4"><div class="flex items-center gap-2">
									<input type="checkbox" aria-label={m['admin.users.select_user']({ username: user.username })}
										checked={selectedIDs.includes(user.id)} disabled={busy} onchange={(event) => select(user.id, event.currentTarget.checked)} />
									<span>{index + 1}</span>
								</div></td>
								<td class="py-2 pr-4 font-mono">{user.username}</td>
								<td class="py-2 pr-4">{user.display_name || '—'}</td>
								<td class="py-2 pr-4">{user.role === 'admin' ? m['admin.users.role_admin']() : m['admin.users.role_user']()}</td>
								<td class="py-2 pr-4">{user.email || '—'}</td>
								<td class="py-2 pr-4">{user.disabled ? m['admin.users.status_disabled']() : user.must_change_password ? m['admin.users.status_pending']() : m['admin.users.status_enabled']()}</td>
								<td class="py-2 pr-4">{formatTimestamp(user.created_at)}</td>
								<td class="py-2 pr-4">{formatTimestamp(user.updated_at)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
			<PagerFooter pager={users} loadMoreLabel={m['admin.users.load_more']()} />
		{/if}
	</section>
</section>
