<script lang="ts">
	import { untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import CoverEditor from '#lib/bookview/CoverEditor.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { coverCloth, randomCoverColor } from '#lib/bookview/cover.js';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';
	import DialogCloseButton from '#lib/shell/DialogCloseButton.svelte';
	import type { Wordbook, WordbookOptions } from './api.js';

	let { mode, book, onclose, onsave }: {
		mode: 'new' | 'rename';
		book?: Wordbook;
		onclose: () => void;
		onsave: (name: string, options: WordbookOptions) => Promise<void>;
	} = $props();
	let dialog = $state<HTMLDialogElement | null>(null);
	let name = $state(untrack(() => mode === 'rename' ? book?.name ?? '' : ''));
	let description = $state(untrack(() => mode === 'rename' ? book?.description ?? '' : ''));
	let language = $state(untrack(() => mode === 'rename' ? book?.language ?? '' : ''));
	const initialMeaningLanguages = untrack(() => {
		if (mode !== 'rename') return [];
		if (book?.meaning_languages) return book.meaning_languages;
		return book?.meaning_language && book.meaning_language !== 'all' ? [book.meaning_language] : [];
	});
	let meaningLanguages = $state([...initialMeaningLanguages]);
	const meaningOptions = [...new Set(['en', 'zh', 'ja', ...initialMeaningLanguages])];
	let color = $state(untrack(() => mode === 'rename' ? book?.cover_color || coverCloth(book?.id ?? 0).name : randomCoverColor()));
	let image = $state(untrack(() => mode === 'rename' ? book?.cover_image ?? '' : ''));
	let submitting = $state(false);
	let coverBusy = $state(false);
	let error = $state('');
	const busy = $derived(submitting || coverBusy);
	const label = $derived(mode === 'new' ? m['wordbooks.new']() : m['wordbooks.settings']());
	function languageName(value: string): string {
		const base = value.toLowerCase().split('-')[0];
		return base === 'en' ? m['dict.lang.en']() : base === 'zh' ? m['dict.lang.zh']() : base === 'ja' ? m['dict.lang.ja']() : value;
	}
	function meaningLabel(target: string): string {
		const targetName = ['en', 'zh', 'ja'].includes(target) ? languageName(target) : target;
		return language ? m['wordbooks.languagePair']({ source: languageName(language), target: targetName }) : targetName;
	}

	$effect(() => {
		if (!dialog) return;
		const element = dialog;
		const originalFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		element.showModal();
		element.querySelector<HTMLInputElement>('input[name="name"]')?.focus();
		return () => {
			if (element.open) element.close();
			if (originalFocus?.isConnected) originalFocus.focus();
		};
	});

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (busy || !name.trim()) return;
		submitting = true;
		error = '';
		try {
			await onsave(name.trim(), { description: description.trim(), cover_color: color, cover_image: image, language, meaning_languages: meaningLanguages });
			onclose();
		} catch (cause) {
			error = cause instanceof Error ? cause.message : String(cause);
		} finally {
			submitting = false;
		}
	}

	function cancel(event?: Event) {
		event?.preventDefault();
		if (!submitting) onclose();
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key !== 'Tab') return;
		const target = nextTrappedFocus(focusableWithin(dialog), document.activeElement, event.shiftKey);
		if (target) { event.preventDefault(); target.focus(); }
	}
</script>

<dialog bind:this={dialog} class="fixed inset-0 m-auto max-h-[90vh] w-full max-w-xl overflow-y-auto rounded-lg bg-white p-6 text-slate-950 shadow-lg" aria-label={label} aria-busy={busy} oncancel={cancel} {onkeydown}>
	<div class="mb-4 flex items-start justify-between gap-4">
		<h2 class="min-w-0 text-lg font-semibold">{label}</h2>
		<DialogCloseButton label={m['common.close']()} disabled={submitting} onclick={() => cancel()} />
	</div>
	<form class="space-y-4" aria-label={label} onsubmit={save}>
		<label class="grid gap-2"><span class="text-sm font-medium">{m['wordbooks.name']()}</span><input class="field" name="name" required maxlength="200" bind:value={name} disabled={submitting} /></label>
			<label class="grid gap-2"><span class="text-sm font-medium">{m['wordbooks.language']()}</span><select class="field" name="language" aria-label={m['wordbooks.language']()} bind:value={language} disabled={submitting}>
				<option value="">{m['wordbooks.languageUnspecified']()}</option>
				<option value="en">{m['dict.lang.en']()}</option>
				<option value="zh">{m['dict.lang.zh']()}</option>
				<option value="ja">{m['dict.lang.ja']()}</option>
				{#if language && !['en', 'zh', 'ja'].includes(language)}<option value={language}>{language}</option>{/if}
			</select></label>
		<fieldset class="grid gap-2">
			<legend class="text-sm font-medium">{m['wordbooks.meaningLanguage']()}</legend>
			{#each meaningOptions as target}
				<label class="flex items-center gap-2 text-sm"><input type="checkbox" value={target} bind:group={meaningLanguages} disabled={submitting} /> {meaningLabel(target)}</label>
			{/each}
			{#if meaningLanguages.length === 0}<p class="text-sm text-slate-600">{m['wordbooks.languageUnspecified']()}</p>{/if}
		</fieldset>
		<label class="grid gap-2"><span class="text-sm font-medium">{m['wordbooks.description']()}</span><textarea class="field" rows="2" maxlength="2000" bind:value={description} disabled={submitting}></textarea></label>
		<CoverEditor title={name} seed={mode === 'rename' ? book?.id ?? 0 : 0} bind:color bind:image disabled={submitting} onbusy={(value) => coverBusy = value} />
		{#if error}
			<AppMessage kind="error">
				<p class="min-w-0 flex-1 whitespace-pre-wrap break-words">{error}</p>
			</AppMessage>
		{/if}
		<div class="flex gap-3">
			<button class="button" type="submit" disabled={busy || !name.trim()}>{mode === 'new' ? m['wordbooks.create']() : m['wordbooks.save']()}</button>
			<button class="button" type="button" disabled={submitting} onclick={() => cancel()}>{m['wordbooks.cancel']()}</button>
		</div>
	</form>
</dialog>

<style>
	dialog::backdrop { background: rgb(15 23 42 / 0.6); }
	.field { display: block; width: 100%; min-width: 0; border: 1px solid #94a3b8; border-radius: .375rem; padding: .5rem; background: white; }
	@supports (appearance: base-select) {
		select.field { display: flex; flex-wrap: nowrap; align-items: center; }
	}
	.button { min-height: 2.5rem; border: 1px solid #cbd5e1; border-radius: .375rem; padding: .5rem .75rem; background: white; font-size: .875rem; }
	.button:disabled { opacity: .5; cursor: not-allowed; }
	.button:focus-visible, .field:focus-visible { outline: 2px solid var(--shell-active, #047857); outline-offset: 2px; }
</style>
