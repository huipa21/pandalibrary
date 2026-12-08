<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import HeapDialog from '#lib/bookheap/HeapDialog.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { iconControlClass } from '#lib/catalog/filter-styles.js';
	import { UPLOAD_ACCEPT } from '#lib/bookheap/upload-checks.js';
	import {
		lockPersonalShelf,
		unlockPersonalShelf,
		uploadPersonalShelfBook
	} from '#lib/catalog/api.js';

	let { unlocked, onunlocked, onlocked, onuploaded }: {
		unlocked: boolean;
		onunlocked: () => void;
		onlocked: () => void;
		onuploaded: () => void;
	} = $props();

	let dialog = $state<'unlock' | 'upload' | null>(null);
	let password = $state('');
	let file = $state<File | null>(null);
	let busy = $state(false);
	let error = $state('');
	let lockBusy = $state(false);

	function openUnlock() {
		dialog = 'unlock';
		password = '';
		error = '';
	}

	function openUpload() {
		dialog = 'upload';
		file = null;
		error = '';
	}

	function close() {
		if (busy) return;
		dialog = null;
	}

	async function toggle() {
		if (lockBusy) return;
		if (!unlocked) {
			openUnlock();
			return;
		}
		lockBusy = true;
		error = '';
		try {
			await lockPersonalShelf();
			pushToast({ kind: 'success', message: m['catalog.private_shelf.lock_success']() });
			onlocked();
		} catch (cause) {
			console.error('Could not lock the private shelf', cause);
			pushToast({ kind: 'error', message: m['catalog.private_shelf.lock_failure']() });
		} finally {
			lockBusy = false;
		}
	}

	async function submitUnlock(event: SubmitEvent) {
		event.preventDefault();
		if (busy || password === '') return;
		busy = true;
		error = '';
		try {
			await unlockPersonalShelf(password);
			pushToast({ kind: 'success', message: m['catalog.private_shelf.unlock_success']() });
			dialog = null;
			onunlocked();
		} catch (cause) {
			console.error('Could not unlock the private shelf', cause);
			error = m['catalog.private_shelf.unlock_failure']();
		} finally {
			busy = false;
		}
	}

	async function submitUpload(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		if (!file) {
			error = m['catalog.private_shelf.no_file']();
			return;
		}
		busy = true;
		error = '';
		try {
			await uploadPersonalShelfBook(file);
			pushToast({ kind: 'success', message: m['catalog.private_shelf.upload_success']() });
			dialog = null;
			onuploaded();
		} catch (cause) {
			console.error('Could not upload to the private shelf', cause);
			error = m['catalog.private_shelf.upload_failure']();
		} finally {
			busy = false;
		}
	}

	function choose(event: Event) {
		file = (event.currentTarget as HTMLInputElement).files?.[0] ?? null;
		error = '';
	}
</script>

<button
	type="button"
	class={iconControlClass}
	aria-label={unlocked ? m['catalog.private_shelf.lock']() : m['catalog.private_shelf.show_hidden']()}
	title={unlocked ? m['catalog.private_shelf.lock']() : m['catalog.private_shelf.show_hidden']()}
	aria-pressed={unlocked}
	disabled={lockBusy}
	onclick={() => void toggle()}
	data-testid="private-shelf-eye"
>
	<Icon name={unlocked ? 'eye-off' : 'eye'} class="size-5" />
</button>
<button
	type="button"
	class={iconControlClass}
	aria-label={m['catalog.private_shelf.upload']()}
	title={m['catalog.private_shelf.upload']()}
	onclick={openUpload}
	data-testid="private-shelf-upload"
>
	<Icon name="upload" class="size-5" />
</button>

<HeapDialog
	open={dialog === 'unlock'}
	id="private-shelf-unlock"
	title={m['catalog.private_shelf.unlock_title']()}
	{busy}
	initialFocus="#private-shelf-password"
	onclose={close}
>
	<form onsubmit={submitUnlock} novalidate>
		<p class="mt-3 text-sm text-slate-600">{m['catalog.private_shelf.password_hint']()}</p>
		<label class="mt-4 grid gap-2 text-sm font-medium">
			<span>{m['catalog.private_shelf.password_label']()}</span>
			<input
				id="private-shelf-password"
				type="password"
				class="control-field"
				autocomplete="current-password"
				bind:value={password}
				disabled={busy}
			/>
		</label>
		{#if error}<AppMessage kind="error" class="mt-3" message={error} />{/if}
		<div class="mt-5 flex justify-end gap-3 border-t border-slate-200 pt-4">
			<button type="button" class="rounded-md px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-60" disabled={busy} onclick={close}>{m['bh3.close']()}</button>
			<button
				type="submit"
				class="rounded-md bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60"
				disabled={busy || password === ''}
			>{m['catalog.private_shelf.unlock']()}</button>
		</div>
	</form>
</HeapDialog>

<HeapDialog
	open={dialog === 'upload'}
	id="private-shelf-upload-dialog"
	title={m['catalog.private_shelf.upload_title']()}
	{busy}
	initialFocus="#private-shelf-file"
	onclose={close}
>
	<form onsubmit={submitUpload} novalidate>
		<p class="mt-3 text-sm text-slate-600">{m['catalog.private_shelf.upload_hint']()}</p>
		<label class="mt-4 grid gap-2 text-sm font-medium">
			<span>{m['catalog.private_shelf.choose_file']()}</span>
			<input
				id="private-shelf-file"
				type="file"
				class="control-field"
				accept={UPLOAD_ACCEPT}
				disabled={busy}
				onchange={choose}
			/>
		</label>
		{#if file}<p class="mt-2 text-sm text-slate-600">{file.name}</p>{/if}
		{#if error}<AppMessage kind="error" class="mt-3" message={error} />{/if}
		<div class="mt-5 flex justify-end gap-3 border-t border-slate-200 pt-4">
			<button type="button" class="rounded-md px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-60" disabled={busy} onclick={close}>{m['bh3.close']()}</button>
			<button
				type="submit"
				class="rounded-md bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60"
				disabled={busy}
			>{m['catalog.private_shelf.upload']()}</button>
		</div>
	</form>
</HeapDialog>
