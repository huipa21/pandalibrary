<script lang="ts">
	import { ApiError, api } from '#lib/api/client.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';

	let currentPassword = $state('');
	let newPassword = $state('');
	let confirmation = $state('');
	let showCurrent = $state(false);
	let showNew = $state(false);
	let showConfirmation = $state(false);
	let error = $state('');
	let submitting = $state(false);
	let signingOut = $state(false);
	let busy = $derived(submitting || signingOut);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		error = '';
		const length = Array.from(newPassword).length;
		if (length < 8) {
			error = m['auth.password.too_short']();
			return;
		}
		if (length > 32) {
			error = m['auth.password.too_long']();
			return;
		}
		if (newPassword === currentPassword) {
			error = m['auth.reset_required.same_password']();
			document.getElementById('reset-password-new')?.focus();
			return;
		}
		if (newPassword !== confirmation) {
			error = m['auth.setup.password_mismatch']();
			document.getElementById('reset-password-confirm')?.focus();
			return;
		}
		submitting = true;
		try {
			await api.request<{ changed: boolean }, { current_password: string; new_password: string }>(
				'/me/password',
				{ method: 'POST', body: { current_password: currentPassword, new_password: newPassword } }
			);
			window.location.assign('/');
		} catch (cause) {
			if (cause instanceof ApiError && cause.status === 400) {
				error = m['auth.reset_required.current_incorrect']();
			} else if (cause instanceof TypeError) {
				error = m['auth.error.connection']();
			} else {
				error = m['auth.reset_required.failure']();
			}
			submitting = false;
		}
	}

	async function signOut() {
		error = '';
		signingOut = true;
		try {
			await api.request<{ logged_out: boolean }>('/auth/logout', { method: 'POST', body: {} });
			window.location.assign('/login');
		} catch {
			error = m['auth.error.logout']();
			signingOut = false;
		}
	}
</script>

<section class="mx-auto max-w-md">
	<h1 class="text-3xl font-semibold tracking-tight">{m['auth.reset_required.title']()}</h1>
	<p class="mt-2 text-slate-600">{m['auth.reset_required.description']()}</p>
	<form class="mt-8 space-y-5" onsubmit={submit}>
		<div class="space-y-2">
			<label class="block text-sm font-medium" for="reset-password-current">{m['auth.reset_required.current']()}</label>
			<div class="relative">
				<input
					id="reset-password-current"
					class="w-full rounded-md border border-slate-300 px-3 py-2 pr-11"
					type={showCurrent ? 'text' : 'password'}
					autocomplete="current-password"
					minlength="8"
					maxlength="32"
					required
					bind:value={currentPassword}
				/>
				<button
					type="button"
					class="absolute inset-y-0 right-0 flex w-11 items-center justify-center rounded-r-md text-slate-500 hover:text-slate-800 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-slate-700"
					aria-label={showCurrent ? m['auth.setup.hide_password']() : m['auth.setup.show_password']()}
					aria-pressed={showCurrent}
					title={showCurrent ? m['auth.setup.hide_password']() : m['auth.setup.show_password']()}
					onclick={() => (showCurrent = !showCurrent)}
				>
					<Icon name={showCurrent ? 'eye-off' : 'eye'} class="size-5" />
				</button>
			</div>
		</div>
		<div class="space-y-2">
			<label class="block text-sm font-medium" for="reset-password-new">{m['auth.password.new']()}</label>
			<div class="relative">
				<input
					id="reset-password-new"
					class="w-full rounded-md border border-slate-300 px-3 py-2 pr-11"
					type={showNew ? 'text' : 'password'}
					autocomplete="new-password"
					minlength="8"
					maxlength="32"
					required
					aria-describedby="reset-password-help"
					bind:value={newPassword}
				/>
				<button
					type="button"
					class="absolute inset-y-0 right-0 flex w-11 items-center justify-center rounded-r-md text-slate-500 hover:text-slate-800 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-slate-700"
					aria-label={showNew ? m['auth.setup.hide_password']() : m['auth.setup.show_password']()}
					aria-pressed={showNew}
					title={showNew ? m['auth.setup.hide_password']() : m['auth.setup.show_password']()}
					onclick={() => (showNew = !showNew)}
				>
					<Icon name={showNew ? 'eye-off' : 'eye'} class="size-5" />
				</button>
			</div>
			<p id="reset-password-help" class="text-sm font-normal text-slate-600">{m['auth.setup.password_help']()}</p>
		</div>
		<div class="space-y-2">
			<label class="block text-sm font-medium" for="reset-password-confirm">{m['auth.password.confirm']()}</label>
			<div class="relative">
				<input
					id="reset-password-confirm"
					class="w-full rounded-md border border-slate-300 px-3 py-2 pr-11"
					type={showConfirmation ? 'text' : 'password'}
					autocomplete="new-password"
					minlength="8"
					maxlength="32"
					required
					bind:value={confirmation}
				/>
				<button
					type="button"
					class="absolute inset-y-0 right-0 flex w-11 items-center justify-center rounded-r-md text-slate-500 hover:text-slate-800 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-slate-700"
					aria-label={showConfirmation ? m['auth.setup.hide_password']() : m['auth.setup.show_password']()}
					aria-pressed={showConfirmation}
					title={showConfirmation ? m['auth.setup.hide_password']() : m['auth.setup.show_password']()}
					onclick={() => (showConfirmation = !showConfirmation)}
				>
					<Icon name={showConfirmation ? 'eye-off' : 'eye'} class="size-5" />
				</button>
			</div>
		</div>
		{#if error}
			<AppMessage kind="error" inline message={error} />
		{/if}
		<button
			class="button-primary w-full rounded-md px-4 py-2 font-medium disabled:opacity-60"
			type="submit"
			disabled={busy}
		>
			{submitting ? m['auth.reset_required.submitting']() : m['auth.reset_required.submit']()}
		</button>
		<button
			class="button-secondary w-full rounded-md border border-slate-300 px-4 py-2 font-medium disabled:opacity-60"
			type="button"
			disabled={busy}
			onclick={signOut}
		>
			{m['auth.logout.submit']()}
		</button>
	</form>
</section>
