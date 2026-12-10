<script lang="ts">
	import { onMount } from 'svelte';
	import { tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import { iconControlClass } from '#lib/catalog/filter-styles.js';
	import { unreadMessageCount } from './api.js';
	import MessagesDialog from './MessagesDialog.svelte';

	let { isAdmin = false }: { isAdmin?: boolean } = $props();

	const POLL_INTERVAL_MS = 60_000;
	let unread = $state(0);
	let open = $state(false);
	let button = $state<HTMLButtonElement | null>(null);
	let timer: ReturnType<typeof setInterval> | null = null;

	async function refresh(signal?: AbortSignal) {
		try {
			const result = await unreadMessageCount(signal);
			unread = Math.max(0, result.unread);
		} catch {
			// The badge is best-effort; the dialog reports load failures.
		}
	}

	/** Poll only while the tab is visible, and refresh immediately on focus. */
	function startPolling() {
		stopPolling();
		if (document.visibilityState !== 'visible') return;
		timer = setInterval(() => {
			if (document.visibilityState === 'visible') void refresh();
		}, POLL_INTERVAL_MS);
	}

	function stopPolling() {
		if (timer !== null) clearInterval(timer);
		timer = null;
	}

	onMount(() => {
		const controller = new AbortController();
		void refresh(controller.signal);
		startPolling();
		const onVisibility = () => {
			if (document.visibilityState === 'visible') {
				void refresh();
				startPolling();
			} else {
				stopPolling();
			}
		};
		const onFocus = () => void refresh();
		document.addEventListener('visibilitychange', onVisibility);
		window.addEventListener('focus', onFocus);
		return () => {
			controller.abort();
			stopPolling();
			document.removeEventListener('visibilitychange', onVisibility);
			window.removeEventListener('focus', onFocus);
		};
	});

	async function close() {
		open = false;
		await tick();
		button?.focus();
		void refresh();
	}
</script>

<button
	bind:this={button}
	type="button"
	class={`${iconControlClass} relative`}
	aria-label={unread > 0 ? m['messages.unread_badge']({ count: unread }) : m['messages.button_label']()}
	title={m['messages.button_label']()}
	onclick={() => (open = true)}
	data-testid="messages-button"
>
	<Icon name="message" class="size-5" />
	{#if unread > 0}
		<span
			class="absolute -top-0.5 -right-0.5 grid min-w-4 place-items-center rounded-full bg-emerald-700 px-1 text-[10px] font-semibold leading-4 text-white"
			aria-hidden="true"
			data-testid="messages-unread-badge"
		>{unread > 99 ? '99+' : unread}</span>
	{/if}
</button>

<MessagesDialog {open} {isAdmin} onclose={close} />

