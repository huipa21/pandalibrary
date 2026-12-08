<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { onDestroy, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import PagerFooter from '#lib/admin/PagerFooter.svelte';
	import UserSelector from '#lib/admin/users/UserSelector.svelte';
	import { listLibraryAccess, revokeLibraryAccess, setLibraryAccessRole } from '#lib/admin/api.js';
	import {
		listLibraryMembers,
		removeLibraryMember,
		setLibraryMemberRole
	} from '#lib/libraries/api.js';
	import { adminErrorKey, parsePositiveID } from '#lib/admin/form.js';
	import { formatTimestamp } from '#lib/admin/jobs.js';
	import type { AccessEntry } from '#lib/admin/types.js';
	import type { LibraryDetail, LibraryRole } from '#lib/libraries/types.js';
	import { LIBRARY_ROLES, MEMBER_MANAGED_ROLES } from '#lib/libraries/types.js';
	import { inputClass, primaryButton, smallDangerButton, warningBox } from '#lib/admin/ui.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import { translate } from '#lib/paging/translate.js';

	let {
		library,
		adminMode = false,
		showHeading = true
	}: {
		library: LibraryDetail;
		/** Administrators may assign owner/editor/reader; owners only editor/reader. */
		adminMode?: boolean;
		/** The admin library page supplies its own focusable heading and close control. */
		showHeading?: boolean;
	} = $props();

	const access = new CursorPager<AccessEntry>();
	const headingID = 'library-access-heading';
	const assignableRoles = $derived(adminMode ? LIBRARY_ROLES : MEMBER_MANAGED_ROLES);
	const hasOwner = $derived(access.status !== 'ready' || access.items.some((entry) => entry.role === 'owner'));
	let selectedRole = $state<LibraryRole>('reader');
	let error = $state('');
	let manualID = $state('');
	let addingManual = $state(false);
	let revoking = $state<number | null>(null);
	let updating = $state<number | null>(null);

	$effect(() => {
		const id = library.id;
		const admin = adminMode;
		untrack(() => {
			error = '';
			selectedRole = 'reader';
			manualID = '';
			void access.reset((cursor, signal) => admin
				? listLibraryAccess(id, { cursor, signal })
				: listLibraryMembers(id, { cursor, signal }));
		});
	});
	onDestroy(() => access.dispose());

	function roleLabel(role: LibraryRole | string): string {
		if (role === 'owner') return m['admin.access.role_owner']();
		if (role === 'editor') return m['admin.access.role_editor']();
		return m['admin.access.role_reader']();
	}

	function entryEditable(entry: AccessEntry): boolean {
		return adminMode || entry.role !== 'owner';
	}

	async function transferOwner(role: LibraryRole): Promise<boolean> {
		if (!adminMode || role !== 'owner' || !hasOwner) return true;
		return confirmAction(m['admin.access.owner_transfer_confirm']({ library: library.name }));
	}

	async function add(user: { id: number }): Promise<string | null> {
		const current = library;
		const role = selectedRole;
		error = '';
		if (!await transferOwner(role)) return null;
		try {
			if (adminMode) await setLibraryAccessRole(current.id, user.id, role);
			else await setLibraryMemberRole(current.id, user.id, role);
			pushToast({
				kind: 'success',
				message: role === 'owner'
					? m['admin.access.owner_assigned']({ user: user.id, library: current.name })
					: m['admin.access.granted']({ user: user.id, role: roleLabel(role), library: current.name })
			});
			void access.reload();
			return null;
		} catch (cause) {
			return translate(adminErrorKey(cause, 'grant'));
		}
	}

	async function addByID(event: SubmitEvent) {
		event.preventDefault();
		if (addingManual) return;
		const id = parsePositiveID(manualID);
		if (id === null) {
			error = m['admin.access.user_id_invalid']();
			return;
		}
		addingManual = true;
		try {
			const failure = await add({ id });
			if (failure) error = failure;
			else manualID = '';
		} finally {
			addingManual = false;
		}
	}

	async function changeRole(entry: AccessEntry, role: LibraryRole): Promise<boolean> {
		if (entry.role === role || updating !== null) return false;
		const current = library;
		if (!await transferOwner(role)) return false;
		error = '';
		updating = entry.user_id;
		try {
			if (adminMode) await setLibraryAccessRole(current.id, entry.user_id, role);
			else await setLibraryMemberRole(current.id, entry.user_id, role);
			pushToast({
				kind: 'success',
				message: role === 'owner'
					? m['admin.access.owner_assigned']({ user: entry.user_id, library: current.name })
					: m['admin.access.role_updated']({ user: entry.user_id, role: roleLabel(role), library: current.name })
			});
			void access.reload();
			return true;
		} catch (cause) {
			error = translate(adminErrorKey(cause, 'grant'));
			void access.reload();
			return false;
		} finally {
			updating = null;
		}
	}

	async function revoke(entry: AccessEntry) {
		if (revoking !== null) return;
		const current = library;
		if (!await confirmAction(m['admin.access.revoke_confirm']({ user: entry.user_id, library: current.name }))) return;
		error = '';
		revoking = entry.user_id;
		try {
			if (adminMode) await revokeLibraryAccess(current.id, entry.user_id);
			else await removeLibraryMember(current.id, entry.user_id);
			pushToast({ kind: 'success', message: m['admin.access.revoked']({ user: entry.user_id, library: current.name }) });
			void access.reload();
		} catch (cause) {
			error = translate(adminErrorKey(cause, 'revoke'));
		} finally {
			revoking = null;
		}
	}
</script>

<section
	class="space-y-4"
	aria-labelledby={showHeading ? headingID : undefined}
	aria-busy={access.status === 'loading'}
>
	{#if showHeading}
		<h2 id={headingID} class="text-xl font-semibold">{m['admin.libraries.manage_access']()}</h2>
	{/if}
	<p class={warningBox}>{adminMode ? m['admin.access.admin_note']() : m['admin.access.owner_note']()}</p>

	<div class="max-w-xs">
		<label for="library-access-role" class="mb-1 block text-sm font-medium">{m['admin.access.role_label']()}</label>
		<select id="library-access-role" class={inputClass} bind:value={selectedRole}>
			{#each assignableRoles as role (role)}
				<option value={role}>{roleLabel(role)}</option>
			{/each}
		</select>
	</div>
	{#if adminMode && selectedRole === 'owner' && hasOwner}
		<p class={warningBox} role="status">{m['admin.access.owner_transfer_warning']()}</p>
	{/if}

	{#if adminMode}
		<UserSelector
			idPrefix="library-grant-user"
			searchable
			label={m['admin.access.user_id']()}
			submitLabel={m['admin.access.grant']()}
			busyLabel={m['admin.access.granting']()}
			resetOnSuccess
			onsubmit={(user) => add(user)}
		/>
	{:else}
		<form class="max-w-xs space-y-2" onsubmit={addByID}>
			<label for="library-member-id" class="block text-sm font-medium">{m['admin.access.user_id']()}</label>
			<input id="library-member-id" class={inputClass} inputmode="numeric" autocomplete="off"
				aria-describedby="library-member-id-hint" bind:value={manualID} />
			<p id="library-member-id-hint" class="text-xs text-slate-500">{m['admin.access.user_id_hint']()}</p>
			<button type="submit" class={primaryButton} disabled={addingManual}>
				{addingManual ? m['admin.access.granting']() : m['admin.access.grant']()}
			</button>
		</form>
	{/if}
	{#if error}<AppMessage kind="error" message={error} />{/if}

	<h3 class="font-semibold">{m['admin.access.list_heading']()}</h3>
	{#if access.status === 'error'}
		<AdminAlert message={translate(adminErrorKey(access.error, 'load_access'))} error={access.error} onretry={() => access.retry()} />
	{:else if access.status !== 'ready'}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.access.loading']()}</p>
	{:else if access.empty}
		<p class="text-slate-600">{m['admin.access.empty']()}</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-slate-200 text-slate-600">
					<tr>
						<th scope="col" class="py-2 pr-4 font-medium">{m['admin.access.user_column']()}</th>
						<th scope="col" class="py-2 pr-4 font-medium">{m['admin.access.role_column']()}</th>
						<th scope="col" class="py-2 pr-4 font-medium">{m['admin.access.granted_column']()}</th>
						<th scope="col" class="py-2 font-medium"><span class="sr-only">{m['admin.actions']()}</span></th>
					</tr>
				</thead>
				<tbody>
					{#each access.items as entry (entry.user_id)}
						<tr class="border-b border-slate-100">
							<td class="py-2 pr-4 font-mono">{entry.user_id}</td>
							<td class="py-2 pr-4">
								{#if entryEditable(entry)}
									<select
										class={`${inputClass} py-1`}
										aria-label={m['admin.access.role_label']()}
										value={entry.role}
										disabled={updating === entry.user_id || revoking !== null}
										onchange={async (event) => {
											const select = event.currentTarget;
											const ok = await changeRole(entry, select.value as LibraryRole);
											if (!ok) select.value = entry.role;
										}}
									>
										{#each assignableRoles as role (role)}
											<option value={role}>{roleLabel(role)}</option>
										{/each}
									</select>
								{:else}
									<span class="inline-flex rounded-md border border-slate-300 bg-slate-50 px-2 py-0.5 text-xs font-medium">{roleLabel(entry.role)}</span>
								{/if}
							</td>
							<td class="py-2 pr-4">{formatTimestamp(entry.granted_at)}</td>
							<td class="py-2 text-right">
								{#if entryEditable(entry)}
									<button type="button" class={smallDangerButton} disabled={revoking !== null || updating !== null} onclick={() => revoke(entry)}>
										{revoking === entry.user_id ? m['admin.access.revoking']() : m['admin.access.revoke']()}<span class="sr-only"> {m['admin.access.user_label']({ user: entry.user_id })}</span>
									</button>
								{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		<PagerFooter pager={access} loadMoreLabel={m['admin.access.load_more']()} />
	{/if}
</section>
