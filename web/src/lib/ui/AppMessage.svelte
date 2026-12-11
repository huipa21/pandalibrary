<script lang="ts">
	import type { Snippet } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import DialogCloseButton from '#lib/shell/DialogCloseButton.svelte';
	import { messageBadge, messageBox, messageIcon, messageRail, messageRole, messageTitle } from './message.js';
	import { pushToast, type ToastAction, type ToastKind } from './toast.svelte.js';

	interface Props {
		kind: ToastKind;
		/** Message copy; ignored when a `children` snippet supplies richer content. */
		message?: string;
		/** Title Case heading; defaults to the kind's label. */
		title?: string;
		children?: Snippet;
		action?: ToastAction;
		dismissable?: boolean;
		onclose?: () => void;
		/**
		 * Keep the message anchored to the control it describes instead of raising a top-right
		 * notification. Required for form validation, load-state blocks and anything whose copy
		 * must stay next to the surface that failed.
		 */
		inline?: boolean;
		class?: string;
		testid?: string;
	}

	let {
		kind,
		message,
		title,
		children,
		action,
		dismissable = false,
		onclose,
		inline,
		class: className = '',
		testid
	}: Props = $props();

	/** Any rich children stay anchored in place; a localized message's single action reaches a toast via ToastAction. */
	const anchored = $derived(inline ?? children !== undefined);

	/** The last raised notification's identity, so re-renders of the parent never re-arm its timer. */
	let raised = '';
	let raisedTitle: string | undefined;
	let raisedAction: ToastAction | undefined;

	$effect(() => {
		if (anchored) return;
		if (!message) {
			raised = '';
			raisedTitle = undefined;
			raisedAction = undefined;
			return;
		}
		const key = `${kind}\u0000${message}`;
		if (key === raised && title === raisedTitle && action === raisedAction) return;
		raised = key;
		raisedTitle = title;
		raisedAction = action;
		pushToast({
			kind,
			message,
			...(title ? { title } : {}),
			...(action ? { action } : {})
		});
	});
</script>

{#if anchored}
	<div
		class={`${messageBox(kind)} message-surface relative flex flex-wrap items-center gap-3 overflow-hidden py-2.5 pr-3 pl-4 ${className}`.trim()}
		role={messageRole(kind)}
		aria-atomic="true"
		data-testid={testid}
	>
		<span class={`absolute inset-y-0 left-0 w-[3px] ${messageRail(kind)}`} aria-hidden="true"></span>
		<span
			class={`grid size-6 shrink-0 place-items-center rounded-full ${messageBadge(kind)}`}
			aria-hidden="true"
		>
			<Icon name={messageIcon(kind)} class="size-3.5" />
		</span>
		{#if children}
			<div class="min-w-0 flex-1 text-[13px] leading-snug text-slate-600">{@render children()}</div>
		{:else if message}
			<p class="min-w-0 flex-1 text-[13px] leading-snug text-slate-700">
				<span class="font-semibold text-slate-900">{title ?? messageTitle(kind)}.</span>
				{message}
			</p>
		{/if}
		{#if action}
			<button
				type="button"
				class="shrink-0 rounded-sm text-[13px] font-medium text-slate-700 underline underline-offset-4 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
				onclick={action.onclick}>{action.label}</button
			>
		{/if}
		{#if dismissable && onclose}
			<DialogCloseButton
				label={m['common.close']()}
				onclick={() => onclose?.()}
				testid="app-message-close"
				class="shrink-0"
			/>
		{/if}
	</div>
{/if}
