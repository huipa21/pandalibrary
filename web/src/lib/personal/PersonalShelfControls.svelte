<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import HeapDialog from '#lib/bookheap/HeapDialog.svelte';
	import BookheapButton from '#lib/bookheap/BookheapButton.svelte';
	import UploadButton from '#lib/bookheap/UploadButton.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { iconControlClass } from '#lib/catalog/filter-styles.js';
	import { BOOKHEAP_CHANGED_EVENT } from '#lib/bookheap/events.js';
	import {
		lockPersonalShelf,
		unlockPersonalShelf
	} from '#lib/catalog/api.js';
	import PersonalShelfUsage from './PersonalShelfUsage.svelte';

	let { unlocked, onunlocked, onlocked, onuploaded }: {
		unlocked: boolean;
		onunlocked: () => void;
		onlocked: () => void;
		onuploaded: () => void;
	} = $props();

	let unlockOpen = $state(false);
	let password = $state('');
	let busy = $state(false);
	let error = $state('');
	let lockBusy = $state(false);
	let usage = $state<{ refresh: () => void } | null>(null);

	$effect(() => {
		// Uploads, assignments and deletes all dispatch this after the queue/dialog finishes.
		const changed = () => {
			usage?.refresh();
			onuploaded();
		};
		window.addEventListener(BOOKHEAP_CHANGED_EVENT, changed);
		return () => window.removeEventListener(BOOKHEAP_CHANGED_EVENT, changed);
	});

	function openUnlock() {
		unlockOpen = true;
		password = '';
		error = '';
	}

	function close() {
		if (busy) return;
		unlockOpen = false;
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
			unlockOpen = false;
			onunlocked();
		} catch (cause) {
			console.error('Could not unlock the private shelf', cause);
			error = m['catalog.private_shelf.unlock_failure']();
		} finally {
			busy = false;
		}
	}
</script>

<div class="flex min-w-0 flex-wrap items-center gap-1.5" data-testid="private-shelf-controls">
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
	<UploadButton
		mode="personal"
		label={m['catalog.private_shelf.upload']()}
		testid="private-shelf-upload"
	/>
	<BookheapButton mode="personal" testid="private-shelf-heap" />
	<PersonalShelfUsage bind:this={usage} />
</div>

<HeapDialog
	open={unlockOpen}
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
		<div class="mt-5 flex justify-end border-t border-slate-200 pt-4">
			<button
				type="submit"
				class="rounded-md bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60"
				disabled={busy || password === ''}
			>{m['catalog.private_shelf.unlock']()}</button>
		</div>
	</form>
</HeapDialog>
