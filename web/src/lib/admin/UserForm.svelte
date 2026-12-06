<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { translate } from '#lib/paging/translate.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { generatePassword, validateUserDraft, type UserFormDraft } from './form.js';
	import { inputClass, primaryButton, secondaryButton } from './ui.js';
	import type { User } from './types.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, iconControlClass } from '#lib/catalog/filter-styles.js';

	interface Props {
		mode: 'create' | 'edit';
		user?: User;
		onsubmit: (input: UserFormDraft) => Promise<string | null>;
		oncancel: () => void;
		/** Edit mode only: revoke the user's credentials; returns an error message or null. */
		onrevoke?: () => Promise<string | null>;
	}

	const { mode, user, onsubmit, oncancel, onrevoke }: Props = $props();
	const initial = untrack(() => user);
	let username = $state(initial?.username ?? '');
	let displayName = $state(initial?.display_name ?? '');
	let email = $state(initial?.email ?? '');
	let password = $state('');
	let role = $state(initial?.role ?? 'user');
	const locale = untrack(() => initial?.locale ?? 'en');
	let busy = $state(false);
	let revoking = $state(false);
	let copied = $state(false);
	let errors = $state<Record<string, string>>({});

	onMount(() => {
		if (mode === 'create') password = generatePassword();
	});

	function regenerate() {
		password = generatePassword();
		copied = false;
		errors = {};
	}

	async function copyPassword() {
		if (!password) return;
		try {
			await navigator.clipboard.writeText(password);
			copied = true;
		} catch {
			copied = false;
		}
	}

	async function handleRevoke() {
		if (!onrevoke || revoking) return;
		revoking = true;
		try {
			const error = await onrevoke();
			if (error) errors.form = error;
		} finally {
			revoking = false;
		}
	}

	async function handleSubmit(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		errors = {};
		const result = validateUserDraft({ username, displayName, email, password, role, locale }, mode !== 'edit');
		if (!result.ok) {
			errors = { [result.field]: translate(`admin.users.form.error.${result.error}`) };
			document.getElementById(`field-${result.field}`)?.focus();
			return;
		}
		busy = true;
		try {
			const error = await onsubmit(result.draft);
			if (error) errors.form = error;
			else password = '';
		} catch (error) {
			console.error('Account form submission failed', error);
			errors.form = m['ux8.change_failed']();
		} finally {
			busy = false;
		}
	}
</script>

<form onsubmit={handleSubmit} novalidate class="space-y-4">
	<div class="grid gap-3 sm:grid-cols-2">
		<div>
			<label for="field-username" class="block text-sm font-medium text-slate-700">{m['admin.users.username_label']()}</label>
			<input id="field-username" type="text" bind:value={username} class={`${inputClass} w-full`} disabled={busy || mode === 'edit'}
				autocomplete="username" aria-invalid={errors.username ? 'true' : 'false'}
				aria-describedby={errors.username ? 'error-username' : mode === 'edit' ? 'hint-username' : undefined} />
			{#if errors.username}<p id="error-username" class="mt-1 text-sm text-red-600">{errors.username}</p>{/if}
			{#if mode === 'edit'}<p id="hint-username" class="mt-1 text-sm text-slate-600">{m['admin.users.form.username_locked']()}</p>{/if}
		</div>
		<div>
			<label for="field-display_name" class="block text-sm font-medium text-slate-700">{m['admin.users.display_name_label']()}</label>
			<input id="field-display_name" type="text" bind:value={displayName} class={`${inputClass} w-full`} disabled={busy}
				aria-invalid={errors.display_name ? 'true' : 'false'}
				aria-describedby={errors.display_name ? 'error-display_name' : undefined} />
			{#if errors.display_name}<p id="error-display_name" class="mt-1 text-sm text-red-600">{errors.display_name}</p>{/if}
		</div>
		<div>
			<label for="field-email" class="block text-sm font-medium text-slate-700">{m['admin.users.email_label']()}</label>
			<input id="field-email" type="email" bind:value={email} class={`${inputClass} w-full`} disabled={busy}
				autocomplete="email" aria-invalid={errors.email ? 'true' : 'false'}
				aria-describedby={errors.email ? 'error-email' : undefined} />
			{#if errors.email}<p id="error-email" class="mt-1 text-sm text-red-600">{errors.email}</p>{/if}
		</div>
		<div>
			<label for="field-role" class="block text-sm font-medium text-slate-700">{m['admin.users.role_label']()}</label>
			<select id="field-role" bind:value={role} class={`${inputClass} w-full`} disabled={busy}>
				<option value="user">{m['admin.users.role_user']()}</option>
				<option value="admin">{m['admin.users.role_admin']()}</option>
			</select>
			{#if errors.role}<p class="mt-1 text-sm text-red-600">{errors.role}</p>{/if}
		</div>
	</div>
	<div>
		<label for="field-password" class="block text-sm font-medium text-slate-700">
			{mode === 'create' ? m['admin.users.form.password_label']() : m['admin.users.form.password_new']()}
		</label>
		<div class="flex gap-2">
			<input id="field-password" type="text" bind:value={password} class={`${inputClass} min-w-0 flex-1 font-mono`} readonly
				autocomplete="new-password" spellcheck="false" aria-invalid={errors.password ? 'true' : 'false'}
				aria-describedby={errors.password ? 'error-password' : 'hint-password'} />
			<button type="button" class={iconControlClass} disabled={busy || !password}
				aria-label={copied ? m['admin.users.form.password_copied']() : m['admin.users.form.password_copy']()}
				title={copied ? m['admin.users.form.password_copied']() : m['admin.users.form.password_copy']()}
				onclick={copyPassword}>
				<Icon name="copy" class={controlIconClass} />
			</button>
			<button type="button" class={iconControlClass} disabled={busy}
				aria-label={m['admin.users.form.password_regenerate']()} title={m['admin.users.form.password_regenerate']()}
				onclick={regenerate}>
				<Icon name="refresh" class={controlIconClass} />
			</button>
			{#if mode === 'edit' && onrevoke}
				<button type="button" class={iconControlClass} disabled={busy || revoking}
					aria-label={m['ux8.revoke']()} title={m['ux8.revoke']()}
					onclick={handleRevoke}>
					<Icon name="lock" class={controlIconClass} />
				</button>
			{/if}
		</div>
		<p id="hint-password" class="mt-1 text-sm text-slate-600">
			{mode === 'create' ? m['admin.users.form.password_generated_help']() : m['admin.users.form.password_edit_help']()}
		</p>
		{#if errors.password}<p id="error-password" class="mt-1 text-sm text-red-600">{errors.password}</p>{/if}
	</div>
	{#if errors.form}<AppMessage kind="error" inline message={errors.form} />{/if}
	<div class="flex gap-2">
		<button type="submit" class={primaryButton} disabled={busy}>
			{mode === 'create' ? m['admin.users.form.submit_create']() : m['admin.users.form.submit_save']()}
		</button>
		<button type="button" class={secondaryButton} disabled={busy}
			onclick={() => { password = ''; oncancel(); }}>{m['admin.users.form.cancel']()}</button>
	</div>
</form>
