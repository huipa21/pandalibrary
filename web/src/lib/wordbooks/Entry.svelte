<script lang="ts">
	import type { WordbookEntry } from './api.js';
	import type { DictionaryEntry } from '#lib/dictionary/types.js';
	import * as m from '#lib/paraglide/messages.js';
	import Volume2 from '@lucide/svelte/icons/volume-2';
	import { entryPreview } from './preview.js';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import EntryDetail from './EntryDetail.svelte';

	let { entry, disabled = false, readonly = false, language = '', meaningLanguage = '', meaningLanguages, onsave, ondelete }: {
		entry: WordbookEntry;
		disabled?: boolean;
		readonly?: boolean;
		showSources?: boolean;
		language?: string;
		meaningLanguage?: string;
		meaningLanguages?: string[];
		onsave: (id: number, changes: { kind?: WordbookEntry['kind']; text: string; definition?: string; note?: string; dictionary_entries?: DictionaryEntry[] }) => Promise<boolean>;
		ondelete: (id: number) => Promise<void>;
	} = $props();
	let open = $state(false);
	const preview = $derived(entryPreview(entry, language, meaningLanguages ?? meaningLanguage));

	function pronounce() {
		if (typeof speechSynthesis === 'undefined' || typeof SpeechSynthesisUtterance === 'undefined') {
			pushToast({ kind: 'error', message: m['wordbooks.pronunciationUnavailable']() });
			return;
		}
		try {
			const utterance = new SpeechSynthesisUtterance(entry.text);
			if (preview.speechLanguage) utterance.lang = preview.speechLanguage;
			utterance.onerror = (event) => {
				if (event.error !== 'canceled' && event.error !== 'interrupted') {
					pushToast({ kind: 'error', message: m['wordbooks.pronunciationError']() });
				}
			};
			speechSynthesis.cancel();
			speechSynthesis.speak(utterance);
		} catch {
			pushToast({ kind: 'error', message: m['wordbooks.pronunciationError']() });
		}
	}
</script>

<article class="relative min-w-0" data-entry-preview>
	<button type="button" class="entry w-full rounded text-left" aria-label={entry.text} onclick={() => open = true}>
		<p class="preview-text text-lg font-medium" data-entry-text>{preview.text}</p>
		<p class="preview-metadata text-sm text-slate-600" class:has-speaker={!preview.reading} data-entry-metadata>{preview.metadata}</p>
		<ul class="preview-meaning list-disc pl-5 text-sm" data-entry-meaning>
			{#each preview.meanings as meaning}<li class="whitespace-pre-wrap break-words">{meaning}</li>{/each}
		</ul>
	</button>
	{#if !preview.reading}
		<button type="button" class="speaker rounded text-slate-600" aria-label={m['wordbooks.pronounce']()} onclick={pronounce}><Volume2 size={16} /></button>
	{/if}
	{#if open}
		<EntryDetail {entry} {language} {meaningLanguage} {meaningLanguages} {disabled} {readonly} {onsave} {ondelete} onclose={() => open = false} />
	{/if}
</article>

<style>
	.entry { display: block; min-height: 6rem; }
	.preview-text, .preview-metadata { height: 1.5rem; line-height: 1.5rem; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
	.has-speaker { padding-right: 1.75rem; }
	/* Text and metadata take one row each; the meanings fill the remaining two. */
	.preview-meaning {
		display: -webkit-box; -webkit-box-orient: vertical; line-clamp: 2; -webkit-line-clamp: 2;
		overflow: hidden; overflow-wrap: anywhere; line-height: 1.5rem;
	}
	.speaker { position: absolute; top: 1.5rem; right: 0; height: 1.5rem; width: 1.5rem; display: grid; place-items: center; }
	.entry:focus-visible, .speaker:focus-visible { outline: 2px solid currentColor; outline-offset: 3px; }
</style>
