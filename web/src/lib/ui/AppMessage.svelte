<script lang="ts">
	import type { Snippet } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import DialogCloseButton from '#lib/shell/DialogCloseButton.svelte';
	import { messageBox, messageIcon, messageRole } from './message.js';
	import type { ToastKind } from './toast.svelte.js';

	interface Props {
		kind: ToastKind;
		/** Message copy; ignored when a `children` snippet supplies richer content. */
		message?: string;
		children?: Snippet;
		action?: { label: string; onclick: () => void };
		dismissable?: boolean;
		onclose?: () => void;
		class?: string;
		testid?: string;
	}

	let {
		kind,
		message,
		children,
		action,
		dismissable = false,
		onclose,
		class: className = '',
		testid
	}: Props = $props();
</script>

<div
	class={`${messageBox(kind)} message-surface flex flex-wrap items-center gap-3 ${className}`.trim()}
	role={messageRole(kind)}
	aria-atomic="true"
	data-testid={testid}
>
	<Icon name={messageIcon(kind)} class="size-4 shrink-0" />
	{#if children}
		{@render children()}
	{:else if message}
		<p class="min-w-0 flex-1">{message}</p>
	{/if}
	{#if action}
		<button
			type="button"
			class="shrink-0 rounded-sm underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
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
