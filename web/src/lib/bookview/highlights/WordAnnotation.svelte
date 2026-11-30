<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';
	import { annotationTagClass } from '#lib/notes/entry.js';
	import type { WordbookEntry } from '#lib/wordbooks/api.js';
	import { lexicalEntry, sourceHref } from '#lib/wordbooks/management.js';

	let { entry }: { entry: WordbookEntry } = $props();
	const kindLabels = {
		word: m['wordbooks.word'], phrase: m['wordbooks.phrase'],
		sentence: m['wordbooks.sentence'], passage: m['wordbooks.passage']
	};
	const label = $derived(kindLabels[entry.kind]());
	const definition = $derived(lexicalEntry(entry) ? entry.definition : '');
	const href = $derived(sourceHref(entry.source));
</script>

<article class="min-w-0 py-4" data-book-word data-entry-id={entry.id}>
	<div class="space-y-1">
		<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
			<span class="rounded-full px-2 py-0.5 text-xs font-semibold {annotationTagClass(entry.kind)}">{label}</span>
			<time class="text-xs text-slate-500" datetime={entry.created_at}>{formatDisplayDateTime(entry.created_at)}</time>
			{#if entry.source.chapter}<span class="break-words text-xs text-slate-500">{entry.source.chapter}</span>{/if}
		</div>
		<p class="min-w-0 whitespace-pre-wrap break-words text-sm font-medium text-slate-900" data-entry-text>{entry.text}</p>
		{#if definition}
			<p class="whitespace-pre-wrap break-words text-sm text-slate-700">{definition}</p>
		{/if}
		{#if entry.note}
			<p class="whitespace-pre-wrap break-words text-sm text-slate-700">{entry.note}</p>
		{/if}
		<div class="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-xs text-slate-600">
			{#if href}
				<a class="underline underline-offset-2 focus-visible:outline-2" {href}>{m['wordbooks.context']()}</a>
			{:else}
				<span>{m['wordbooks.source_unavailable']()}</span>
			{/if}
			<a class="underline underline-offset-2 focus-visible:outline-2" href={`/wordbooks?id=${entry.wordbook_id}`}>{m['wordbooks.open_wordbook']()}</a>
		</div>
	</div>
</article>
