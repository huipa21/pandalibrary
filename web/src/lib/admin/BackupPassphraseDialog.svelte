<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import { inputClass, primaryButton, secondaryButton, warningBox } from '#lib/admin/ui.js';

	interface Props {
		open: boolean;
		mode: 'create' | 'restore';
		busy?: boolean;
		error?: string;
		/** Archive name or uploaded file name shown while restoring. */
		source?: string;
		/** Optional server-side progress or upload status shown while busy. */
		status?: string;
		/** False only for legacy .tar.gz archives that have no passphrase. */
		requiresPassphrase?: boolean;
		onclose: () => void;
		onsubmit: (passphrase: string) => void;
	}

	let { open, mode, busy = false, error = '', source = '', status = '', requiresPassphrase = true, onclose, onsubmit }: Props = $props();
	let passphrase = $state('');
	let confirmation = $state('');
	let localError = $state('');

	$effect(() => {
		if (!open) return;
		passphrase = '';
		confirmation = '';
		localError = '';
	});

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		localError = '';
		if (mode === 'create') {
			if ([...passphrase].length < 12) {
				localError = m['admin.backup.passphrase_too_short']();
				return;
			}
			if (passphrase !== confirmation) {
				localError = m['admin.backup.passphrase_mismatch']();
				return;
			}
		} else if (requiresPassphrase && passphrase === '') {
			localError = m['admin.backup.passphrase_required']();
			return;
		}
		onsubmit(passphrase);
	}
</script>

<DialogShell
	{open}
	id="backup-passphrase"
	title={mode === 'create' ? m['admin.backup.create_title']() : m['admin.backup.restore_title']()}
	{busy}
	{onclose}
	initialFocus="#backup-passphrase-input"
>
	<form class="mt-4 space-y-4" onsubmit={submit}>
		<p class="text-sm text-slate-700">
			{mode === 'create' ? m['admin.backup.passphrase_help']() : m['admin.backup.restore_passphrase_help']()}
		</p>
		{#if mode === 'restore' && source}
			<p class="break-all font-mono text-sm text-slate-600">{m['admin.backup.restoring_source']({ name: source })}</p>
		{/if}
		<p class={warningBox}>
			{mode === 'create' ? m['admin.backup.passphrase_warning']() : m['admin.backup.confirm_restore']()}
		</p>
		<label class="block space-y-1 text-sm font-medium" for="backup-passphrase-input">
			<span>{m['admin.backup.passphrase']()}</span>
			<input
				id="backup-passphrase-input"
				class={`${inputClass} w-full`}
				type="password"
				autocomplete={mode === 'create' ? 'new-password' : 'off'}
				spellcheck="false"
				bind:value={passphrase}
				required={mode === 'create' || requiresPassphrase}
			/>
		</label>
		{#if mode === 'create'}
			<label class="block space-y-1 text-sm font-medium" for="backup-passphrase-confirm">
				<span>{m['admin.backup.passphrase_confirm']()}</span>
				<input
					id="backup-passphrase-confirm"
					class={`${inputClass} w-full`}
					type="password"
					autocomplete="new-password"
					spellcheck="false"
					bind:value={confirmation}
					required
				/>
			</label>
		{/if}
		{#if status}
			<p class="text-sm text-slate-600" role="status">{status}</p>
		{/if}
		{#if localError || error}
			<AppMessage kind="error" message={localError || error} />
		{/if}
		<div class="flex flex-wrap justify-end gap-3">
			<button type="button" class={secondaryButton} disabled={busy} onclick={onclose}>{m['admin.cancel']()}</button>
			<button type="submit" class={primaryButton} disabled={busy}>
				{busy
					? m['admin.backup.submit_working']()
					: mode === 'create'
						? m['admin.backup.create_encrypted']()
						: m['admin.backup.restore_submit']()}
			</button>
		</div>
	</form>
</DialogShell>
