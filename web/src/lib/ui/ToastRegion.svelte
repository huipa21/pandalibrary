<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import DialogCloseButton from '#lib/shell/DialogCloseButton.svelte';
	import { readerChrome } from '#lib/shell/reader-chrome.js';
	import { messageBox, messageIcon, messageRole } from './message.js';
	import { dismissToast, pauseToast, resumeToast, toasts } from './toast.svelte.js';

	const items = $derived(toasts());
	/** Ids the pointer or focus is holding; the visibility handler must not un-pause these. */
	const held = new Set<number>();
	// The reader toolbar is fixed at 44px with z-index 100, so full-screen chrome clears it instead.
	const topOffset = $derived(
		$readerChrome === 'full' ? 'calc(44px + 0.5rem)' : 'calc(var(--spacing-shell-header) + 0.75rem)'
	);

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
		class="message-surface pointer-events-none fixed left-1/2 z-50 flex w-[min(100%_-_1.5rem,28rem)] -translate-x-1/2 flex-col gap-2"
		style={`top: ${topOffset}`}
		data-testid="toast-region"
	>
		{#each items as toast (toast.id)}
			<div
				class={`${messageBox(toast.kind)} toast-card pointer-events-auto flex items-start gap-2`}
				role={messageRole(toast.kind)}
				aria-atomic="true"
				data-testid="toast"
				data-kind={toast.kind}
				data-toast-id={toast.id}
				onpointerenter={() => hold(toast.id)}
				onpointerleave={() => release(toast.id)}
				onfocusin={() => hold(toast.id)}
				onfocusout={() => release(toast.id)}
			>
				<Icon name={messageIcon(toast.kind)} class="mt-0.5 size-4 shrink-0" />
				<p class="min-w-0 flex-1 break-words">{toast.message}</p>
				{#if toast.action}
					<button
						type="button"
						class="shrink-0 rounded-sm underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
						onclick={() => {
							toast.action?.onclick();
							dismissToast(toast.id);
						}}>{toast.action.label}</button
					>
				{/if}
				<DialogCloseButton
					label={m['common.close']()}
					onclick={() => dismissToast(toast.id)}
					testid="toast-close"
					class="shrink-0"
				/>
			</div>
		{/each}
	</div>
{/if}

<style>
	.toast-card {
		animation: toast-drop 160ms ease-out;
	}

	@keyframes toast-drop {
		from {
			opacity: 0;
			transform: translateY(-8px);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.toast-card {
			animation: none;
		}
	}
</style>
