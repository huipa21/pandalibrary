<script lang="ts">
	import Icon from '#lib/bookview/Icon.svelte';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';
	import * as m from '#lib/paraglide/messages.js';
	import DialogCloseButton from '#lib/shell/DialogCloseButton.svelte';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';
	import { lookupHref, type LookupWord } from './api.js';

	let { word, onclose, onjump }: {
		word: LookupWord;
		onclose: () => void;
		/** When provided, "Read in context" jumps in place instead of following the reader link. */
		onjump?: (word: LookupWord) => void;
	} = $props();

	let dialog = $state<HTMLDialogElement | null>(null);
	const label = $derived(word.kind === 'word' ? m['wordbooks.word']() : m['wordbooks.phrase']());
	const href = $derived(lookupHref(word));

	$effect(() => {
		if (!dialog) return;
		const element = dialog;
		const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		element.showModal();
		return () => {
			if (element.open) element.close();
			if (previous?.isConnected) previous.focus();
		};
	});

	function cancel(event: Event) {
		event.preventDefault();
		onclose();
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key !== 'Tab') return;
		const target = nextTrappedFocus(focusableWithin(dialog), document.activeElement, event.shiftKey);
		if (target) {
			event.preventDefault();
			target.focus();
		}
	}
</script>

<dialog
	bind:this={dialog}
	class="fixed inset-0 m-auto max-h-[90vh] w-[min(94vw,42rem)] overflow-y-auto rounded-lg bg-white p-6 text-slate-950 shadow-lg"
	aria-labelledby="book-word-details-title"
	oncancel={cancel}
	onclick={(event) => { if (event.target === event.currentTarget) onclose(); }}
	{onkeydown}
	data-word-details
	data-word-id={word.id}
>
	<article class="space-y-4">
		<div class="flex items-start justify-between gap-3">
			<div class="min-w-0">
				<p class="text-xs font-medium text-slate-600">{label}</p>
				<h2 id="book-word-details-title" class="break-words text-xl font-semibold" data-word-text>{word.text}</h2>
			</div>
			<DialogCloseButton label={m['bv4.words.close']()} title={m['bv4.words.close']()} onclick={onclose} />
		</div>

		<div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-slate-600">
			<span class="rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-700">
				{word.status === 'no_result' ? m['bv4.words.no_result']() : m['bv4.words.ok']()}
			</span>
			<span>{word.lookup_count === 1 ? m['bv4.words.looked_up_one']() : m['bv4.words.looked_up']({ count: word.lookup_count })}</span>
			<span>{m['bv4.words.last_looked_up']({ date: formatDisplayDateTime(word.last_looked_at) })}</span>
		</div>

		{#if word.wordbooks.length > 0}
			<div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-slate-600" data-wordbooks>
				<span class="inline-flex items-center gap-1 font-medium">
					<Icon name="notebook" class="size-4" />
					{m['bv4.words.saved_in']()}
				</span>
				{#each word.wordbooks as book, index (book.id)}
					{#if index > 0}<span aria-hidden="true">·</span>{/if}
					<a class="underline underline-offset-2 focus-visible:outline-2" href={`/others/wordbooks?id=${book.id}`}>{book.name}</a>
					{#if book.archived}<span>({m['bv4.words.archived']()})</span>{/if}
				{/each}
			</div>
		{/if}

		{#if word.entries.length === 0}
			<p class="rounded-md bg-slate-50 p-3 text-sm text-slate-600">{m['bv4.words.no_result']()}</p>
		{:else}
			<ol class="space-y-3" aria-label={m['wordbooks.dictionary']()}>
				{#each word.entries as entry, index (index)}
					<li class="rounded-md bg-slate-50 p-3 text-sm">
						<div class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
							<span class="font-medium text-slate-900">{entry.headword}</span>
							{#if entry.reading && entry.reading !== entry.headword}
								<span class="text-slate-500">{entry.reading}</span>
							{/if}
							{#if entry.partOfSpeech}<span class="text-xs text-slate-500">{entry.partOfSpeech}</span>{/if}
						</div>
						<p class="text-xs text-slate-500">
							{#if entry.from && entry.to}{entry.from.toUpperCase()} → {entry.to.toUpperCase()} · {/if}{entry.sourceName}
						</p>
						<ol class="list-disc pl-5 text-slate-700">
							{#each entry.definitions as definition, number (number)}
								<li class="whitespace-pre-wrap break-words">{definition}</li>
							{/each}
						</ol>
					</li>
				{/each}
			</ol>
		{/if}

		<div class="space-y-1 text-sm text-slate-600">
			{#if word.source.chapter}<p class="break-words">{word.source.chapter}</p>{/if}
			{#if onjump}
				<button type="button" class="underline underline-offset-2 focus-visible:outline-2" onclick={() => onjump(word)}>
					{m['wordbooks.context']()}
				</button>
			{:else if href}
				<a class="underline underline-offset-2 focus-visible:outline-2" {href}>{m['wordbooks.context']()}</a>
			{:else}
				<p>{m['wordbooks.source_unavailable']()}</p>
			{/if}
			<p class="text-xs">{m['bv4.words.first_looked_up']({ date: formatDisplayDateTime(word.first_looked_at) })}</p>
		</div>

		<div class="flex justify-end">
			<button type="button" class="rounded-md border border-slate-300 bg-white px-4 py-2 text-sm focus-visible:outline-2" onclick={onclose}>
				{m['bv4.words.close']()}
			</button>
		</div>
	</article>
</dialog>

<style>
	dialog::backdrop { background: rgb(15 23 42 / 0.6); }
</style>
