<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import type { Shelf } from '#lib/shelves/types.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import Icon from '../Icon.svelte';
	import type { createBookShelves } from './book-shelves.svelte.js';

	let { shelves, bookTitle, offline = false }: {
		shelves: ReturnType<typeof createBookShelves>;
		bookTitle: string;
		offline?: boolean;
	} = $props();
	const labelId = $props.id();
	let root: HTMLDivElement;
	let label: HTMLParagraphElement;
	let error = $state('');

	// Deriveds only notify on value changes, so refreshing the parent's book object clears the error.
	const currentTitle = $derived(bookTitle);
	const currentShelves = $derived(shelves);

	$effect(() => {
		currentTitle;
		currentShelves;
		error = '';
	});

	function shelfName(shelf: Shelf): string {
		return shelf.system_key === 'favorites' ? m['ux3.shelves.favorites']() : shelf.name;
	}

	async function remove(shelf: Shelf) {
		const name = shelfName(shelf);
		if (offline || !await confirmAction(m['bd5.remove_confirm']({ title: bookTitle, shelf: name }))) return;
		const title = bookTitle;
		const ids = shelves.memberIds;
		const index = ids.indexOf(shelf.id);
		const nextId = ids[index + 1] ?? ids[index - 1];
		error = '';
		try {
			const removal = shelves.remove(shelf);
			await Promise.all([removal, tick().then(() => {
				if (title === bookTitle) {
					(root.querySelector<HTMLElement>(`[data-shelf-id="${nextId}"] > a, [data-shelf-id="${nextId}"] > span`) ?? label).focus();
				}
			})]);
			if (title === bookTitle) {
				pushToast({
					kind: 'success',
					message: shelf.system_key === 'favorites' ? m['bd5.removed_favorites']() : m['bd5.removed']({ shelf: name })
				});
			}
		} catch (cause) {
			if (title === bookTitle) {
				error = cause instanceof Error ? cause.message : m['shelves.error.api']();
			}
		}
	}
</script>

<div bind:this={root} class="space-y-2">
	<p bind:this={label} id={labelId} tabindex="-1" class="sr-only focus:not-sr-only focus-visible:outline-2 focus-visible:outline-emerald-700">{m['bd5.shelves']()}</p>
	{#if shelves.status === 'loading'}
		<p use:showLoadingAfterDelay class="text-sm text-slate-500" role="status">{m['shelves.book.loading']()}</p>
	{:else if shelves.status === 'error'}
		<AppMessage kind="error" inline message={shelves.error}
			action={{ label: m['shelves.retry'](), onclick: () => shelves.reload() }} />
	{/if}
	{#if shelves.items.length}
		<ul aria-labelledby={labelId} class="flex flex-wrap gap-3">
			{#each shelves.items as shelf (shelf.id)}
				<li data-shelf-id={shelf.id} class="shelf-chip group relative inline-flex max-w-full rounded-full bg-slate-100 text-xs font-medium text-slate-700 hover:bg-slate-200">
					{#if shelf.system_key === 'favorites'}
						<span
							tabindex="-1"
							class="inline-flex max-w-full items-center gap-1.5 rounded-full px-3 py-1"
							title={`${m['bd5.shelves']()}: ${shelfName(shelf)}`}
						><Icon name="bookmark" class="size-3.5 shrink-0" /><span class="truncate">{shelfName(shelf)}</span></span>
					{:else}
						<a
							href={`/shelves/${shelf.id}`}
							class="inline-flex max-w-full items-center gap-1.5 rounded-full px-3 py-1 focus-visible:outline-2 focus-visible:outline-emerald-700"
							title={`${m['bd5.shelves']()}: ${shelfName(shelf)}`}
						><Icon name="bookmark" class="size-3.5 shrink-0" /><span class="truncate">{shelfName(shelf)}</span></a>
					{/if}
					{#if !offline && shelves.canRemove(shelf)}
						<button
							type="button"
							aria-label={m['bd5.remove_from']({ shelf: shelfName(shelf) })}
							class="shelf-remove absolute -top-1.5 -right-1.5 inline-flex size-4 items-center justify-center rounded-full bg-white text-slate-600 opacity-0 shadow ring-1 ring-black/10 group-hover:opacity-100 group-focus-within:opacity-100 hover:text-red-700 focus-visible:outline-2 focus-visible:outline-emerald-700"
							onclick={() => void remove(shelf)}
						><Icon name="x" class="size-3" /></button>
					{/if}
				</li>
			{/each}
		</ul>
	{:else if shelves.status === 'ready'}
		<p class="text-sm text-slate-500">{m['bd5.none']()}</p>
	{/if}
	{#if error}<AppMessage kind="error" message={error} />{/if}
</div>

<style>
	@media (hover: none) {
		.shelf-chip .shelf-remove { opacity: 1; }
	}
</style>
