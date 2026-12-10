<script lang="ts">
	import type { Snippet } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import DialogCloseButton from '#lib/shell/DialogCloseButton.svelte';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';

	type DialogSize = 'default' | 'wide' | 'heap';

	interface Props {
		open: boolean;
		/** Unique ID prefix for the title and description elements. */
		id: string;
		title: string;
		/** While true, Escape does not close the dialog. */
		busy?: boolean;
		onclose: () => void;
		/** CSS selector of the element focused on open; defaults to the first focusable element. */
		initialFocus?: string;
		/**
		 * `default` is a single-column form, `wide` a multi-column form, and `heap` a large
		 * app-style panel: fixed header, scrolling body, full screen below the `sm` breakpoint.
		 */
		size?: DialogSize;
		/** Legacy alias for `size="wide"`, ignored when `size` is set. */
		wide?: boolean;
		/** Rendered beside the title in the header row; only `size="heap"` renders it. */
		headerActions?: Snippet;
		/** While false, no close button is rendered; Escape already obeys `busy`. */
		closeable?: boolean;
		/** Accessible name of the close button; defaults to the `common.close` message. */
		closeLabel?: string;
		/** data-testid of the close button; defaults to `dialog-close`. */
		closeTestId?: string;
		children: Snippet;
	}

	let {
		open,
		id,
		title,
		busy = false,
		onclose,
		initialFocus,
		size,
		wide = false,
		headerActions,
		closeable = true,
		closeLabel = m['common.close'](),
		closeTestId = 'dialog-close',
		children
	}: Props = $props();
	let dialogElement = $state<HTMLDialogElement | null>(null);

	const layout = $derived(size ?? (wide ? 'wide' : 'default'));

	const dialogClass = $derived(
		layout === 'heap'
			? 'flex max-h-[90dvh] w-[min(90vw,72rem)] max-w-none flex-col overflow-hidden rounded-lg bg-white p-0 text-slate-950 shadow-lg max-sm:m-0 max-sm:h-dvh max-sm:max-h-none max-sm:w-full max-sm:rounded-none max-sm:p-0'
			: `max-h-[90vh] w-[calc(100%-2rem)] overflow-y-auto rounded-lg bg-white p-6 text-slate-950 shadow-lg ${layout === 'wide' ? 'max-w-4xl' : 'max-w-lg'}`
	);

	$effect(() => {
		if (!open || !dialogElement) return;
		const dialog = dialogElement;
		const originalFocusElement = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		dialog.showModal();
		const preferred = initialFocus ? dialog.querySelector<HTMLElement>(initialFocus) : null;
		(preferred ?? focusableWithin(dialog)[0])?.focus();
		return () => {
			if (dialog.open) dialog.close();
			if (originalFocusElement?.isConnected) originalFocusElement.focus();
		};
	});

	function nestedDialogOpen(): boolean {
		return dialogElement?.querySelector('dialog[open]') !== null;
	}

	function canClose(): boolean {
		return !busy && !nestedDialogOpen();
	}

	function cancel(event: Event) {
		event.preventDefault();
		if (canClose()) onclose();
	}

	function requestClose() {
		if (!canClose()) return;
		onclose();
	}

	function onkeydown(event: KeyboardEvent) {
		if (nestedDialogOpen()) return;
		if (event.key !== 'Tab') return;
		const target = nextTrappedFocus(focusableWithin(dialogElement), document.activeElement, event.shiftKey);
		if (target) {
			event.preventDefault();
			target.focus();
		}
	}
</script>

{#if open}
	<dialog
		{id}
		bind:this={dialogElement}
		class="fixed inset-0 m-auto relative {dialogClass}"
		aria-labelledby={`${id}-title`}
		oncancel={cancel}
		{onkeydown}
	>
		{#if layout === 'heap'}
			<div class="flex shrink-0 items-center justify-between gap-4 border-b border-slate-200 px-4 py-3 sm:px-6 sm:py-4">
				<h2 id={`${id}-title`} class="min-w-0 text-lg font-semibold">{title}</h2>
				<div class="flex shrink-0 items-center gap-2">
					{@render headerActions?.()}
					{#if closeable}
						<DialogCloseButton label={closeLabel} testid={closeTestId} disabled={busy} onclick={requestClose} />
					{/if}
				</div>
			</div>
			<div class="min-h-0 flex-1 overflow-y-auto px-4 py-4 sm:px-6 sm:py-6">
				{@render children()}
			</div>
		{:else}
			<div class="flex items-start justify-between gap-4">
				<h2 id={`${id}-title`} class="min-w-0 text-lg font-semibold">{title}</h2>
				{#if closeable}
					<DialogCloseButton label={closeLabel} testid={closeTestId} disabled={busy} onclick={requestClose} />
				{/if}
			</div>
			{@render children()}
		{/if}
	</dialog>
{/if}

<style>
	dialog::backdrop {
		background: rgb(15 23 42 / 0.6);
	}
</style>
