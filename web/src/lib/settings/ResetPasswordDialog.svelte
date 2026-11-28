<script lang="ts">
	import { ApiError, api } from '#lib/api/client.js';
	import HeapDialog from '#lib/bookheap/HeapDialog.svelte';
	import * as m from '#lib/paraglide/messages.js';

	interface Props {
		open: boolean;
		onclose: () => void;
		onchanged: () => void;
	}

	let { open, onclose, onchanged }: Props = $props();
	let currentPassword = $state('');
	let newPassword = $state('');
	let confirmPassword = $state('');
	let busy = $state(false);
	let error = $state('');

	$effect(() => {
		if (!open) {
			currentPassword = '';
			newPassword = '';
			confirmPassword = '';
			error = '';
			busy = false;
		}
	});

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		error = '';
		if (Array.from(newPassword).length < 8) {
			error = m['auth.password.too_short']();
			return;
		}
		if (Array.from(newPassword).length > 32) {
			error = m['auth.password.too_long']();
			return;
		}
		if (newPassword !== confirmPassword) {
			error = m['ux8.password_mismatch']();
			return;
		}
		busy = true;
		try {
			await api.request<{ changed: boolean }, { current_password: string; new_password: string }>(
				'/me/password',
				{ method: 'POST', body: { current_password: currentPassword, new_password: newPassword } }
			);
			onchanged();
			onclose();
		} catch (cause) {
			error = cause instanceof ApiError && cause.status === 400
				? m['auth.password.current_incorrect']()
				: m['auth.password.failure']();
		} finally {
			busy = false;
		}
	}
</script>

<HeapDialog
	id="reset-password-dialog"
	title={m['auth.password.title']()}
	{open}
	{busy}
	onclose={() => { if (!busy) onclose(); }}
	initialFocus="#reset-current-password"
>
	<form class="mt-4 space-y-4" onsubmit={submit}>
		{#if error}<p class="text-sm text-red-700" role="alert">{error}</p>{/if}
		<label class="block space-y-2 text-sm font-medium" for="reset-current-password">
			<span>{m['auth.password.current']()}</span>
			<input id="reset-current-password" class="w-full rounded-md border border-slate-300 px-3 py-2" type="password"
				autocomplete="current-password" bind:value={currentPassword} disabled={busy} required />
		</label>
		<label class="block space-y-2 text-sm font-medium" for="reset-new-password">
			<span>{m['auth.password.new']()}</span>
			<input id="reset-new-password" class="w-full rounded-md border border-slate-300 px-3 py-2" type="password"
				autocomplete="new-password" bind:value={newPassword} disabled={busy} required />
		</label>
		<label class="block space-y-2 text-sm font-medium" for="reset-confirm-password">
			<span>{m['auth.password.confirm']()}</span>
			<input id="reset-confirm-password" class="w-full rounded-md border border-slate-300 px-3 py-2" type="password"
				autocomplete="new-password" bind:value={confirmPassword} disabled={busy} required />
		</label>
		<div class="flex justify-end gap-2 pt-2">
			<button type="button" class="button-secondary rounded-md border border-slate-300 px-4 py-2 font-medium" disabled={busy}
				onclick={onclose}>{m['settings.cancel']()}</button>
			<button class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60" disabled={busy}>
				{m['auth.password.save']()}
			</button>
		</div>
	</form>
</HeapDialog>
