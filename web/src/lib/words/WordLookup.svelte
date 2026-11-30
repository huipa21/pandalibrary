<script lang="ts">
	import Icon from '#lib/bookview/Icon.svelte';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';
	import * as m from '#lib/paraglide/messages.js';
	import { lookupHref, type LookupWord } from './api.js';

	let { word, deleting = false, ondelete }: {
		word: LookupWord;
		deleting?: boolean;
		ondelete: () => void | Promise<void>;
	} = $props();

	let confirming = $state(false);
	const label = $derived(word.kind === 'word' ? m['wordbooks.word']() : m['wordbooks.phrase']());
	const href = $derived(lookupHref(word));
</script>

<article class="min-w-0 py-4" data-word-id={word.id}>
	<div class="space-y-2">
		<div class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
			<span class="text-xs font-medium text-slate-500">{label}</span>
			<p class="min-w-0 whitespace-pre-wrap break-words text-sm font-medium text-slate-900" data-word-text>{word.text}</p>
			<span class="text-xs text-slate-500">
				{word.lookup_count === 1 ? m['bv4.words.looked_up_one']() : m['bv4.words.looked_up']({ count: word.lookup_count })}
			</span>
			{#if word.status === 'no_result'}
				<span class="rounded-full bg-slate-200 px-2 py-0.5 text-xs font-semibold text-slate-800">{m['bv4.words.no_result']()}</span>
			{/if}
		</div>

		<p class="text-xs text-slate-500">{m['bv4.words.last_looked_up']({ date: formatDisplayDateTime(word.last_looked_at) })}</p>

		{#if word.wordbooks.length > 0}
			<div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-600" data-wordbooks>
				<span class="inline-flex items-center gap-1 font-medium">
					<Icon name="notebook" class="size-4" />
					{m['bv4.words.saved_in']()}
				</span>
				{#each word.wordbooks as book, index (book.id)}
					{#if index > 0}<span aria-hidden="true">·</span>{/if}
					<a class="underline underline-offset-2 focus-visible:outline-2" href={`/wordbooks?id=${book.id}`}>{book.name}</a>
					{#if book.archived}<span>({m['bv4.words.archived']()})</span>{/if}
				{/each}
			</div>
		{/if}

		{#if word.entries.length === 0}
			<p class="text-sm text-slate-600">{m['bv4.words.no_result']()}</p>
		{:else}
			<ol class="space-y-2">
				{#each word.entries as entry, index (index)}
					<li class="text-sm">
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
								<li>{definition}</li>
							{/each}
						</ol>
					</li>
				{/each}
			</ol>
		{/if}

		<div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-slate-600">
			{#if word.source.chapter}<span class="break-words">{word.source.chapter}</span>{/if}
			{#if href}
				<a class="underline underline-offset-2 focus-visible:outline-2" {href}>{m['wordbooks.context']()}</a>
			{:else}
				<span>{m['wordbooks.source_unavailable']()}</span>
			{/if}
			{#if confirming}
				<span>{m['bv4.words.delete_confirm']()}</span>
				<button type="button" disabled={deleting} class="underline underline-offset-2 focus-visible:outline-2 disabled:opacity-50" onclick={ondelete}>
					{m['wordbooks.delete']()}
				</button>
				<button type="button" disabled={deleting} class="underline underline-offset-2 focus-visible:outline-2 disabled:opacity-50" onclick={() => { confirming = false; }}>
					{m['wordbooks.cancel']()}
				</button>
			{:else}
				<button type="button" class="underline underline-offset-2 focus-visible:outline-2" onclick={() => { confirming = true; }}>
					{m['wordbooks.delete']()}
				</button>
			{/if}
		</div>
	</div>
</article>
