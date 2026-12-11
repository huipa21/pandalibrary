<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import { iconControlClass } from '#lib/catalog/filter-styles.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { deleteMessages, listMessages, markMessageRead, type Message } from './api.js';

	interface Props {
		open: boolean;
		onclose: () => void;
	}

	let { open, onclose }: Props = $props();

	let items = $state<Message[]>([]);
	let cursor = $state<string | null>(null);
	let unread = $state(0);
	let loading = $state(false);
	let error = $state('');
	let expandedIDs = $state<Set<number>>(new Set());
	let selectedIDs = $state<Set<number>>(new Set());
	let deleting = $state(false);
	let epoch = 0;

	const allSelected = $derived(
		items.length > 0 && items.every((item) => selectedIDs.has(item.id))
	);

	$effect(() => {
		if (!open) return;
		expandedIDs = new Set();
		selectedIDs = new Set();
		void reload();
	});

	async function reload() {
		const request = ++epoch;
		loading = true;
		error = '';
		try {
			const page = await listMessages(null);
			if (request !== epoch) return;
			items = page.items;
			cursor = page.next_cursor;
			unread = page.unread;
		} catch {
			if (request !== epoch) return;
			error = m['messages.error']();
		} finally {
			if (request === epoch) loading = false;
		}
	}

	async function loadMore() {
		if (!cursor) return;
		const request = epoch;
		try {
			const page = await listMessages(cursor);
			if (request !== epoch) return;
			items = [...items, ...page.items];
			cursor = page.next_cursor;
			unread = page.unread;
		} catch {
			error = m['messages.error']();
		}
	}

	function toggleExpanded(message: Message) {
		const next = new Set(expandedIDs);
		if (next.has(message.id)) {
			next.delete(message.id);
			expandedIDs = next;
			return;
		}
		next.add(message.id);
		expandedIDs = next;
		if (message.read_at === null) void markRead(message);
	}

	async function markRead(message: Message) {
		try {
			const result = await markMessageRead(message.id);
			items = items.map((item) =>
				item.id === message.id ? { ...item, read_at: result.message.read_at } : item
			);
			unread = Math.max(0, unread - 1);
		} catch {
			// The full text stays readable even when marking it read fails.
		}
	}

	function toggleSelected(id: number, checked: boolean) {
		const next = new Set(selectedIDs);
		if (checked) next.add(id);
		else next.delete(id);
		selectedIDs = next;
	}

	function toggleSelectAll() {
		selectedIDs = allSelected ? new Set() : new Set(items.map((item) => item.id));
	}

	async function removeSelected() {
		if (deleting || selectedIDs.size === 0) return;
		const removing = new Set(selectedIDs);
		const accepted = await confirmAction(m['messages.delete_confirm']({ count: removing.size }));
		if (!accepted) return;
		deleting = true;
		error = '';
		try {
			await deleteMessages([...removing]);
			items = items.filter((item) => !removing.has(item.id));
			expandedIDs = new Set([...expandedIDs].filter((id) => !removing.has(id)));
			selectedIDs = new Set();
			pushToast({ kind: 'success', message: m['messages.deleted']() });
			await reload();
		} catch {
			error = m['messages.error']();
		} finally {
			deleting = false;
		}
	}

	function messageDate(value: string): string {
		return new Date(value).toLocaleString();
	}

	function titleClass(message: Message, expanded: boolean): string {
		const wrapper = expanded ? 'whitespace-normal break-words' : 'truncate';
		const weight =
			message.read_at === null ? 'font-semibold text-slate-900' : 'font-normal text-slate-600';
		return `${wrapper} ${weight}`;
	}
</script>

<DialogShell
	{open}
	id="messages"
	title={m['messages.title']()}
	size="wide"
	onclose={onclose}
>
	<div class="space-y-3">
		{#if error}<AppMessage kind="error" inline message={error} />{/if}

		{#if loading && items.length === 0}
			<p class="py-6 text-center text-sm text-slate-600" role="status">{m['messages.loading']()}</p>
		{:else if items.length === 0}
			<p class="py-6 text-center text-sm text-slate-600">{m['messages.empty']()}</p>
		{:else}
			<div class="flex flex-wrap items-center gap-2">
				<button
					type="button"
					class={iconControlClass}
					aria-pressed={allSelected}
					aria-label={allSelected ? m['messages.clear_selection']() : m['messages.select_all']()}
					title={allSelected ? m['messages.clear_selection']() : m['messages.select_all']()}
					disabled={deleting}
					onclick={toggleSelectAll}
				>
					<Icon name="check" class="size-4" />
				</button>
				{#if selectedIDs.size > 0}
					<span class="text-xs text-slate-600" aria-live="polite">
						{m['messages.selected_count']({ count: selectedIDs.size })}
					</span>
					<button
						type="button"
						class={`${iconControlClass} control-danger`}
						aria-label={m['messages.delete_selected']()}
						title={m['messages.delete_selected']()}
						disabled={deleting}
						onclick={() => void removeSelected()}
					>
						<Icon name="trash" class="size-4" />
					</button>
				{/if}
			</div>

			<ul class="divide-y divide-slate-200 rounded-md border border-slate-200">
				{#each items as message (message.id)}
					{@const expanded = expandedIDs.has(message.id)}
					<li class="min-w-0 px-3 py-2 hover:bg-slate-50">
						<div class="flex min-w-0 items-start gap-3">
							<input
								type="checkbox"
								class="mt-0.5 size-4 shrink-0"
								aria-label={m['messages.select_message']({ title: message.title })}
								checked={selectedIDs.has(message.id)}
								onchange={(event) => toggleSelected(message.id, event.currentTarget.checked)}
							/>
							<div class="min-w-0 flex-1">
								<button
									type="button"
									class="block w-full min-w-0 text-left text-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
									aria-expanded={expanded}
									onclick={() => toggleExpanded(message)}
								>
									<span class={`block ${titleClass(message, expanded)}`}>{message.title}</span>
								</button>
								{#if expanded}
									<div class="mt-2 min-w-0 space-y-2">
										<p class="text-xs text-slate-500">{messageDate(message.created_at)}</p>
										<p class="whitespace-pre-wrap break-words text-sm text-slate-800">{message.body}</p>
										{#if message.entity_kind === 'book' && message.entity_id !== null}
											<a
												class="text-sm text-emerald-800 underline underline-offset-2"
												href={`/books/${message.entity_id}`}
												onclick={onclose}
											>{m['messages.open']()}</a>
										{/if}
									</div>
								{/if}
							</div>
						</div>
					</li>
				{/each}
			</ul>

			{#if cursor}
				<div class="flex justify-center">
					<button
						type="button"
						class="rounded-md border border-slate-300 px-3 py-1.5 text-sm font-medium hover:bg-slate-100"
						onclick={() => void loadMore()}
					>{m['messages.load_more']()}</button>
				</div>
			{/if}
		{/if}
	</div>
</DialogShell>
