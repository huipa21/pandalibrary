<script lang="ts">
	import { onMount } from 'svelte';
	import { fly } from 'svelte/transition';
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import DialogCloseButton from '#lib/shell/DialogCloseButton.svelte';
	import { readerChrome } from '#lib/shell/reader-chrome.js';
	import { messageBadge, messageBox, messageIcon, messageRail, messageRole, messageTitle } from './message.js';
	import { dismissToast, pauseToast, resumeToast, toasts } from './toast.svelte.js';

	const items = $derived(toasts());
	/** Ids the pointer or focus is holding; the visibility handler must not un-pause these. */
	const held = new Set<number>();
	let region = $state<HTMLElement | null>(null);
	// The reader toolbar is fixed at 44px with z-index 100, so full-screen chrome clears it instead.
	const topOffset = $derived(
		$readerChrome === 'full' ? 'calc(44px + 0.5rem)' : 'calc(var(--spacing-shell-header) + 0.75rem)'
	);

	/**
	 * The region is a manual popover so it joins the top layer: notifications raised inside a
	 * `showModal()` dialog stay visible, stacked above the dialog instead of underneath it.
	 * Browsers without the Popover API render it as a plain fixed element. A popover keeps its
	 * place in the top layer, so a card raised after a dialog opened is re-shown to move the
	 * region to the end of the stack.
	 */
	function raiseRegion(element: HTMLElement) {
		if (typeof element.showPopover !== 'function') return;
		if (!element.matches(':popover-open')) {
			element.showPopover();
			return;
		}
		if (!document.querySelector('dialog[open]')) return;
		element.hidePopover();
		element.showPopover();
	}

	function motion(ms: number): number {
		if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return ms;
		return window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : ms;
	}

	onMount(() => {
		const syncVisibility = () => {
			for (const item of toasts()) {
				if (document.hidden) pauseToast(item.id);
				else if (!held.has(item.id)) resumeToast(item.id);
			}
		};
		document.addEventListener('visibilitychange', syncVisibility);
		return () => document.removeEventListener('visibilitychange', syncVisibility);
	});

	$effect(() => {
		// Reading each id subscribes to every push, including one that evicts a card and keeps the length.
		const ids = items.map((item) => item.id).join(',');
		if (!ids || !region) return;
		raiseRegion(region);
	});

	function hold(id: number) {
		held.add(id);
		pauseToast(id);
	}

	function release(id: number) {
		held.delete(id);
		resumeToast(id);
	}
</script>

{#if items.length}
	<div
		bind:this={region}
		popover="manual"
		class="toast-region pointer-events-none fixed right-3 z-50 flex w-[min(22rem,calc(100vw-1.5rem))] flex-col gap-2.5 sm:right-4"
		style={`top: ${topOffset}`}
		data-testid="toast-region"
	>
		{#each items as toast (toast.id)}
			<div
				class={`${messageBox(toast.kind)} toast-card message-surface pointer-events-auto relative overflow-hidden`}
				role={messageRole(toast.kind)}
				aria-atomic="true"
				data-testid="toast"
				data-kind={toast.kind}
				data-toast-id={toast.id}
				in:fly={{ x: motion(18), y: 0, duration: motion(180), opacity: 0 }}
				out:fly={{ x: motion(12), y: 0, duration: motion(140), opacity: 0 }}
				onpointerenter={() => hold(toast.id)}
				onpointerleave={() => release(toast.id)}
				onfocusin={() => hold(toast.id)}
				onfocusout={() => release(toast.id)}
			>
				<span class={`absolute inset-y-0 left-0 w-[3px] ${messageRail(toast.kind)}`} aria-hidden="true"></span>
				<div class="flex items-start gap-3 py-3 pr-1.5 pl-4">
					<span
						class={`mt-px grid size-7 shrink-0 place-items-center rounded-full ${messageBadge(toast.kind)}`}
						aria-hidden="true"
					>
						<Icon name={messageIcon(toast.kind)} class="size-4" />
					</span>
					<div class="min-w-0 flex-1">
						<p class="text-sm leading-5 font-semibold text-slate-900">{toast.title ?? messageTitle(toast.kind)}</p>
						<p class="mt-0.5 text-[13px] leading-snug break-words text-slate-600">{toast.message}</p>
						{#if toast.action}
							<button
								type="button"
								data-toast-control
								class="mt-1.5 rounded-sm text-[13px] leading-5 font-medium text-slate-700 underline underline-offset-4 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
								onclick={() => {
									toast.action?.onclick();
									dismissToast(toast.id);
								}}>{toast.action.label}</button
							>
						{/if}
					</div>
					<span data-toast-control class="shrink-0">
						<DialogCloseButton
							label={m['common.close']()}
							onclick={() => dismissToast(toast.id)}
							testid="toast-close"
							class="-mt-0.5"
						/>
					</span>
				</div>
			</div>
		{/each}
	</div>
{/if}

<style>
	/* Reset the UA popover box, then pin it to the top-right corner. */
	.toast-region {
		inset: auto 0.75rem auto auto;
		box-sizing: border-box;
		max-width: none;
		max-height: min(60dvh, 28rem);
		margin: 0;
		border: 0;
		padding: 0;
		overflow: visible;
		background: transparent;
		color: inherit;
	}

	.toast-region::backdrop {
		background: transparent;
		pointer-events: none;
	}

	/* A closed popover must not paint; browsers without the API keep the plain fixed element. */
	@supports selector(:popover-open) {
		.toast-region[popover] {
			display: none;
		}

		.toast-region[popover]:popover-open {
			display: flex;
		}
	}

	/*
	 * A `showModal()` dialog makes everything outside its own subtree inert, so a card painted
	 * above it cannot be clicked. Drop the controls there: the card becomes a receipt that
	 * expires on its own instead of showing dead buttons.
	 */
	:global(:root:has(dialog[open])) .toast-region [data-toast-control] {
		display: none;
	}
</style>
