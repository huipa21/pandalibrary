<script lang="ts">
	import { onMount } from 'svelte';
	import { ApiError, api } from '#lib/api/client.js';
	import * as m from '#lib/paraglide/messages.js';
	import { formatDisplayDate } from '#lib/display/preferences.svelte.js';

	interface AppPassword {
		id: number;
		kind: 'opds' | 'kosync';
		label: string;
		created_at: string;
		last_used_at?: string;
		secret?: string;
	}

	let passwords = $state<AppPassword[]>([]);
	let kind = $state<'opds' | 'kosync'>('opds');
	let label = $state('');
	let newSecret = $state('');
	let error = $state('');
	let notice = $state('');
	let busy = $state(false);

	onMount(async () => {
		try {
			const response = await api.request<{ app_passwords: AppPassword[] }>('/me/app-passwords');
			passwords = response.app_passwords;
		} catch (cause) {
			if (cause instanceof ApiError && cause.status === 401) {
				window.location.assign('/login');
				return;
			}
			error = m['auth.error.connection']();
		}
	});

	async function createPassword(event: SubmitEvent) {
		event.preventDefault();
		error = '';
		notice = '';
		newSecret = '';
		busy = true;
		try {
			const response = await api.request<{ app_password: AppPassword }, { kind: string; label: string }>(
				'/me/app-passwords',
				{ method: 'POST', body: { kind, label } }
			);
			newSecret = response.app_password.secret ?? '';
			passwords = [{ ...response.app_password, secret: undefined }, ...passwords];
			label = '';
			notice = m['auth.app_password.created']();
		} catch {
			error = m['auth.app_password.failure']();
		} finally {
			busy = false;
		}
	}

	async function revokePassword(id: number) {
		error = '';
		notice = '';
		try {
			await api.request<{ revoked: boolean }>(`/me/app-passwords/${id}`, { method: 'DELETE' });
			passwords = passwords.filter((password) => password.id !== id);
			notice = m['auth.app_password.revoked']();
		} catch {
			error = m['auth.app_password.failure']();
		}
	}
</script>

<section class="space-y-5" aria-labelledby="settings-app-passwords-heading">
	<div>
		<h3 id="settings-app-passwords-heading" class="text-lg font-semibold">{m['auth.app_password.title']()}</h3>
		<p class="mt-1 text-sm text-slate-600">{m['auth.app_password.description']()}</p>
	</div>
	{#if error}<p class="rounded-md border border-red-200 bg-red-50 p-3 text-red-800" role="alert">{error}</p>{/if}
	{#if notice}<p class="rounded-md border border-green-200 bg-green-50 p-3 text-green-800" role="status">{notice}</p>{/if}
	<form class="grid gap-4 sm:grid-cols-[1fr_1fr_auto]" onsubmit={createPassword}>
		<label class="block space-y-2 text-sm font-medium" for="app-password-kind">
			<span>{m['auth.app_password.kind']()}</span>
			<select id="app-password-kind" class="w-full rounded-md border border-slate-300 px-3 py-2" bind:value={kind}>
				<option value="opds">OPDS</option>
				<option value="kosync">KOReader</option>
			</select>
		</label>
		<label class="block space-y-2 text-sm font-medium" for="app-password-label">
			<span>{m['auth.app_password.label']()}</span>
			<input id="app-password-label" class="w-full rounded-md border border-slate-300 px-3 py-2"
				maxlength="64" required bind:value={label} />
		</label>
		<button class="button-primary self-end rounded-md px-4 py-2 font-medium disabled:opacity-60" disabled={busy}>
			{m['auth.app_password.create']()}
		</button>
	</form>
	{#if newSecret}
		<div class="rounded-md border border-amber-300 bg-amber-50 p-4" role="status">
			<p class="font-semibold">{m['auth.app_password.save_once']()}</p>
			<code class="mt-2 block select-all text-lg tracking-wide">{newSecret}</code>
		</div>
	{/if}
	{#if passwords.length}
		<ul class="divide-y divide-slate-200 rounded-md border border-slate-200">
			{#each passwords as password (password.id)}
				<li class="flex items-center justify-between gap-4 p-4">
					<div>
						<p class="font-medium">{password.label}</p>
						<p class="text-sm text-slate-600">{password.kind} · {formatDisplayDate(password.created_at)}</p>
					</div>
					<button class="text-sm font-medium text-red-700 underline-offset-4 hover:underline" type="button"
						onclick={() => revokePassword(password.id)}>
						{m['auth.app_password.revoke']()}
					</button>
				</li>
			{/each}
		</ul>
	{:else}
		<p class="text-sm text-slate-600">{m['auth.app_password.empty']()}</p>
	{/if}
</section>
