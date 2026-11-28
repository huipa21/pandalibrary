<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { ApiError, api } from '#lib/api/client.js';
	import * as m from '#lib/paraglide/messages.js';
	import ResetPasswordDialog from './ResetPasswordDialog.svelte';
	import type { ProfileUser } from './types.js';

	interface Props {
		viewer: ProfileUser;
		onupdated: (user: ProfileUser) => void;
	}

	let { viewer, onupdated }: Props = $props();
	let loaded = $state<ProfileUser>({ ...untrack(() => viewer), email: untrack(() => viewer.email) ?? '' });
	let displayName = $state(untrack(() => loaded.display_name));
	let email = $state(untrack(() => loaded.email));
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');
	let passwordOpen = $state(false);
	const dirty = $derived(displayName !== loaded.display_name || email !== (loaded.email ?? ''));

	onMount(refresh);

	async function refresh() {
		error = '';
		try {
			const response = await api.request<{ user: ProfileUser }>(
				`/me/profile?id=${encodeURIComponent(viewer.id)}`,
				{ cache: 'no-store' }
			);
			loaded = response.user;
			resetFields();
		} catch (cause) {
			if (cause instanceof ApiError && cause.status === 401) {
				window.location.assign('/login');
				return;
			}
			error = m['auth.error.connection']();
		}
	}

	function resetFields() {
		displayName = loaded.display_name;
		email = loaded.email ?? '';
		notice = '';
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!dirty) return;
		error = '';
		notice = '';
		busy = true;
		try {
			const response = await api.request<{ user: ProfileUser }, { display_name: string; email: string }>(
				'/me/profile',
				{ method: 'PATCH', body: { display_name: displayName, email } }
			);
			loaded = response.user;
			displayName = response.user.display_name;
			email = response.user.email ?? '';
			onupdated(response.user);
			notice = m['auth.profile.saved']();
		} catch {
			error = m['auth.profile.failure']();
		} finally {
			busy = false;
		}
	}
</script>

<section class="space-y-6">
	<p class="text-sm text-slate-600">{m['settings.profile.description']()}</p>
	{#if error}<p class="rounded-md border border-red-200 bg-red-50 p-3 text-red-800" role="alert">{error}</p>{/if}
	{#if notice}<p class="rounded-md border border-green-200 bg-green-50 p-3 text-green-800" role="status">{notice}</p>{/if}
	<form class="space-y-4" onsubmit={save}>
		<label class="block space-y-2 text-sm font-medium" for="settings-profile-username">
			<span>{m['auth.profile.username']()}</span>
			<input id="settings-profile-username" class="w-full rounded-md border border-slate-300 bg-slate-100 px-3 py-2"
				value={loaded.username} readonly />
		</label>
		<label class="block space-y-2 text-sm font-medium" for="settings-profile-display-name">
			<span>{m['auth.profile.display_name']()}</span>
			<input id="settings-profile-display-name" class="w-full rounded-md border border-slate-300 px-3 py-2"
				autocomplete="name" bind:value={displayName} disabled={busy} />
		</label>
		<label class="block space-y-2 text-sm font-medium" for="settings-profile-email">
			<span>{m['auth.profile.email']()}</span>
			<input id="settings-profile-email" class="w-full rounded-md border border-slate-300 px-3 py-2"
				type="email" autocomplete="email" bind:value={email} disabled={busy} />
		</label>
		<div>
			<button type="button" class="button-secondary rounded-md border border-slate-300 px-4 py-2 font-medium"
				onclick={() => (passwordOpen = true)}>
				{m['auth.profile.reset_password']()}
			</button>
		</div>
		<div class="flex flex-wrap gap-2 pt-2">
			<button class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60" disabled={busy || !dirty}>
				{m['settings.save']()}
			</button>
			<button type="button" class="button-secondary rounded-md border border-slate-300 px-4 py-2 font-medium disabled:opacity-60"
				disabled={busy || !dirty} onclick={resetFields}>
				{m['settings.restore']()}
			</button>
		</div>
	</form>
</section>

<ResetPasswordDialog
	open={passwordOpen}
	onclose={() => (passwordOpen = false)}
	onchanged={() => (notice = m['auth.password.changed']())}
/>
