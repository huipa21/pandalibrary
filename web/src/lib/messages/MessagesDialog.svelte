<script lang="ts">
	import { tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import {
		listMessages,
		markMessageRead,
		sendMessage,
		type Message,
		type MessageFilter
	} from './api.js';

	interface Props {
		open: boolean;
		onclose: () => void;
		isAdmin?: boolean;
	}

	let { open, onclose, isAdmin = false }: Props = $props();

	const tabs: { id: MessageFilter; label: () => string }[] = [
		{ id: 'all', label: () => m['messages.tab.all']() },
		{ id: 'unread', label: () => m['messages.tab.unread']() },
		{ id: 'read', label: () => m['messages.tab.read']() }
	];

	let tab = $state<MessageFilter>('all');
	let items = $state<Message[]>([]);
	let cursor = $state<string | null>(null);
	let unread = $state(0);
	let loading = $state(false);
	let error = $state('');
	let selected = $state<Message | null>(null);
	let composing = $state(false);
	let sending = $state(false);
	let sent = $state(false);
	let composeAll = $state(true);
	let composeUsers = $state('');
	let composeTitle = $state('');
	let composeBody = $state('');
	let composeError = $state('');
	let epoch = 0;

	$effect(() => {
		if (!open) return;
		selected = null;
		composing = false;
		void reload();
	});

	$effect(() => {
		if (!open) return;
		const onKey = (event: KeyboardEvent) => {
			if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
			const index = tabs.findIndex((item) => item.id === tab);
			let next = index;
			if (event.key === 'ArrowLeft') next = (index - 1 + tabs.length) % tabs.length;
			if (event.key === 'ArrowRight') next = (index + 1) % tabs.length;
			if (event.key === 'Home') next = 0;
			if (event.key === 'End') next = tabs.length - 1;
			event.preventDefault();
			void focusTab(tabs[next].id);
		};
		const list = document.getElementById('messages-tablist');
		list?.addEventListener('keydown', onKey);
		return () => list?.removeEventListener('keydown', onKey);
	});

	async function focusTab(id: MessageFilter) {
		tab = id;
		await tick();
		document.getElementById(`messages-tab-${id}`)?.focus();
		void reload();
	}

	async function reload() {
		const request = ++epoch;
		loading = true;
		error = '';
		try {
			const page = await listMessages(tab);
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
			const page = await listMessages(tab, cursor);
			if (request !== epoch) return;
			items = [...items, ...page.items];
			cursor = page.next_cursor;
			unread = page.unread;
		} catch {
			error = m['messages.error']();
		}
	}

	async function select(message: Message) {
		selected = message;
		if (message.read_at !== null) return;
		try {
			const result = await markMessageRead(message.id);
			selected = result.message;
			unread = Math.max(0, unread - 1);
			items = items.map((item) =>
				item.id === message.id ? { ...item, read_at: result.message.read_at } : item
			);
		} catch {
			// Reading the detail is still useful when marking read fails.
		}
	}

	async function send() {
		if (sending) return;
		const userIDs = composeUsers
			.split(',')
			.map((value) => Number(value.trim()))
			.filter((value) => Number.isSafeInteger(value) && value > 0);
		if (!composeAll && userIDs.length === 0) {
			composeError = m['messages.compose_user_ids']();
			return;
		}
		sending = true;
		composeError = '';
		try {
			await sendMessage({
				all: composeAll,
				user_ids: composeAll ? [] : userIDs,
				title: composeTitle,
				body: composeBody
			});
			sent = true;
			composing = false;
			composeTitle = '';
			composeBody = '';
			composeUsers = '';
			await reload();
		} catch {
			composeError = m['messages.error']();
		} finally {
			sending = false;
		}
	}

	function messageDate(value: string): string {
		return new Date(value).toLocaleString();
	}

</script>

<DialogShell
	{open}
	id="messages"
	title={m['messages.title']()}
	size="wide"
	onclose={onclose}
	initialFocus="#messages-tab-all"
>
	{#if selected}
		<div class="space-y-4">
			<button
				type="button"
				class="text-sm font-medium text-emerald-800 underline underline-offset-2 hover:text-emerald-900"
				onclick={() => (selected = null)}
			>{m['messages.back']()}</button>
			<article class="min-w-0 space-y-2" aria-live="polite">
				<h3 class="text-base font-semibold break-words">{selected.title}</h3>
				<p class="text-xs text-slate-600">{messageDate(selected.created_at)}</p>
				<p class="whitespace-pre-wrap text-sm break-words text-slate-800">{selected.body}</p>
				{#if selected.entity_kind && selected.entity_id !== null}
					{#if selected.entity_kind === 'book'}
						<a
							class="text-sm text-emerald-800 underline underline-offset-2"
							href={`/books/${selected.entity_id}`}
							onclick={onclose}
						>{m['messages.open']()}</a>
					{/if}
				{/if}
			</article>
		</div>
	{:else if composing}
		<form class="space-y-3" onsubmit={(event) => { event.preventDefault(); void send(); }}>
			<h3 class="text-base font-semibold">{m['messages.compose_title']()}</h3>
			<fieldset class="flex flex-wrap gap-4 text-sm">
				<label class="inline-flex items-center gap-2">
					<input type="radio" name="recipients" checked={composeAll} onchange={() => (composeAll = true)} />
					<span>{m['messages.compose_all']()}</span>
				</label>
				<label class="inline-flex items-center gap-2">
					<input type="radio" name="recipients" checked={!composeAll} onchange={() => (composeAll = false)} />
					<span>{m['messages.compose_specific']()}</span>
				</label>
			</fieldset>
			{#if !composeAll}
				<label class="grid gap-1 text-sm font-medium">
					<span>{m['messages.compose_user_ids']()}</span>
					<input class="control-field" bind:value={composeUsers} inputmode="numeric" />
				</label>
			{/if}
			<label class="grid gap-1 text-sm font-medium">
				<span>{m['messages.compose_title_field']()}</span>
				<input class="control-field" bind:value={composeTitle} required maxlength="200" />
			</label>
			<label class="grid gap-1 text-sm font-medium">
				<span>{m['messages.compose_body']()}</span>
				<textarea class="control-field min-h-24" bind:value={composeBody} maxlength="10000"></textarea>
			</label>
			{#if composeError}<AppMessage kind="error" inline message={composeError} />{/if}
			<div class="flex flex-wrap justify-end gap-2">
				<button
					type="button"
					class="rounded-md border border-slate-300 px-3 py-2 text-sm font-medium hover:bg-slate-100"
					onclick={() => (composing = false)}
				>{m['messages.back']()}</button>
				<button
					type="submit"
					class="rounded-md bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60"
					disabled={sending || composeTitle.trim() === ''}
				>{m['messages.send']()}</button>
			</div>
		</form>
	{:else}
		<div class="space-y-3">
			<div class="flex items-center justify-between gap-3">
				<div
					id="messages-tablist"
					role="tablist"
					tabindex="-1"
					aria-label={m['messages.title']()}
					class="flex flex-wrap gap-1 border-b border-slate-200"
				>
					{#each tabs as item (item.id)}
						<button
							id={`messages-tab-${item.id}`}
							type="button"
							role="tab"
							aria-selected={tab === item.id}
							aria-controls={`messages-panel-${item.id}`}
							tabindex={tab === item.id ? 0 : -1}
							class="rounded-t-md px-3 py-2 text-sm font-medium {tab === item.id
								? 'border-b-2 border-emerald-600 text-emerald-800'
								: 'text-slate-600 hover:text-slate-900'}"
							onclick={() => void focusTab(item.id)}
						>{item.label()}</button>
					{/each}
				</div>
				{#if isAdmin}
					<button
						type="button"
						class="shrink-0 rounded-md border border-slate-300 px-3 py-1.5 text-sm font-medium hover:bg-slate-100"
						onclick={() => { composing = true; sent = false; }}
					>{m['messages.new']()}</button>
				{/if}
			</div>

			{#if sent}<AppMessage kind="success" inline message={m['messages.sent']()} />{/if}
			{#if error}<AppMessage kind="error" inline message={error} />{/if}

			<div
				id={`messages-panel-${tab}`}
				role="tabpanel"
				aria-labelledby={`messages-tab-${tab}`}
				class="min-h-24"
			>
				{#if loading && items.length === 0}
					<p class="py-6 text-center text-sm text-slate-600" role="status">{m['messages.loading']()}</p>
				{:else if items.length === 0}
					<p class="py-6 text-center text-sm text-slate-600">
						{tab === 'unread' ? m['messages.empty_unread']() : tab === 'read' ? m['messages.empty_read']() : m['messages.empty']()}
					</p>
				{:else}
					<ul class="divide-y divide-slate-200 rounded-md border border-slate-200">
						{#each items as message (message.id)}
							<li>
								<button
									type="button"
									class="flex w-full min-w-0 items-center gap-3 px-3 py-2 text-left hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-600"
									onclick={() => void select(message)}
								>
									<span
										class="size-2 shrink-0 rounded-full {message.read_at === null ? 'bg-emerald-600' : 'bg-slate-300'}"
										aria-hidden="true"
									></span>
									<span class="min-w-0 flex-1 truncate text-sm font-medium {message.read_at === null ? 'text-slate-900' : 'text-slate-600'}">
										{message.title}
									</span>
									<span class="shrink-0 text-xs text-slate-500">{messageDate(message.created_at)}</span>
								</button>
							</li>
						{/each}
					</ul>
					{#if cursor}
						<div class="mt-3 flex justify-center">
							<button
								type="button"
								class="rounded-md border border-slate-300 px-3 py-1.5 text-sm font-medium hover:bg-slate-100"
								onclick={() => void loadMore()}
							>{m['messages.load_more']()}</button>
						</div>
					{/if}
				{/if}
			</div>
			{#if unread > 0}
				<p class="text-xs text-slate-500">{m['messages.unread_badge']({ count: unread })}</p>
			{/if}
		</div>
	{/if}
</DialogShell>
