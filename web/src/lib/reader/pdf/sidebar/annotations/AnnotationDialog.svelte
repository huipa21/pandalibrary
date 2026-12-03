<script lang="ts">
	import { confirmAction, type DraftGuard } from '#lib/shell/confirmation.js';
	import { onMount, tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';
	import { annotationAssetUrl, releaseAnnotationAssetUrl } from '../../../assets/asset-cache.js';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';
	import type { Highlight, HighlightStyle, TextData } from '../../../types.js';
	import type { NoteDraft, ReaderController } from '../../../session/reader-controller.svelte.js';
	import StickyNote from '../../../StickyNote.svelte';
	import { highlightColor, noteBackground, noteColor, type NoteColor } from '../../../annotations.js';
	import { renderNoteMarkdown } from '../../../markdown.js';
	import ColorPalette from '../../marks/ColorPalette.svelte';
	import { strokePath } from '../../insert/ink.js';
	import { isMarkEntry, type AnnotationEntry } from './annotations-list.js';
	import { entryLabel, markColorName } from './labels.js';
	import { noteColorName } from '../../../note-labels.js';
	import DeleteButton from './DeleteButton.svelte';

	let { entry, readonly, controller, registerGuard, ondeleteComment, onclose, onjump, ondelete, editComments = false }: {
		entry: AnnotationEntry;
		readonly: boolean;
		controller: ReaderController;
		registerGuard: (guard: DraftGuard) => () => void;
		ondeleteComment: (row: Highlight) => Promise<void>;
		onclose: (restoreFocus: boolean, checkDraft?: boolean) => void;
		onjump: (entry: AnnotationEntry) => Promise<boolean>;
		ondelete: (entry: AnnotationEntry) => Promise<boolean>;
		editComments?: boolean;
	} = $props();
	let dialog = $state<HTMLDialogElement>();
	let closeButton = $state<HTMLButtonElement>();
	let imageUrl = $state<string | null>(null);
	let imageError = $state(false);
	let imageLoading = $state(false);
	let retryImage = $state(0);
	let draft = $state<NoteDraft | null>(null);
	/** Owned by this dialog's note save/delete/colour writes only, so unrelated controller writes cannot lock the editor. */
	let noteSaving = $state(false);
	let textDraft = $state<TextData | null>(null);
	let textOriginal = $state('');
	/**
	 * Flushes the comment draft and answers whether a dirty text draft may be dropped. Closing a
	 * never-saved comment leaves its mark on the page, which is what the surface Comment action created.
	 */
	async function guard(): Promise<boolean> {
		flushDraft();
		const dirty = textDraft && JSON.stringify(textDraft) !== textOriginal;
		return !dirty || await confirmAction(m['reader.note.discard_confirm']());
	}
	/** Writes the open comment draft through the controller and drops the editor; closing never prompts. */
	function flushDraft(): NoteDraft | null {
		const current = draft;
		if (!current) return null;
		draft = null;
		if (current.body.trim() === current.original.trim()) return current;
		controller.flushNoteDraft({ ...current, body: current.body });
		return current;
	}
	/** Every close path saves the comment first, so no typed body is lost on the way out. */
	function close(restoreFocus: boolean) {
		// The dialog closes only after the guard settles, so a dirty text draft asks once and then obeys.
		void guard().then((ok) => { if (ok) onclose(restoreFocus, false); });
	}
	/** The entry's own highlight row owns the comment body and its only colour. */
	function editComment() {
		if (!isMarkEntry(entry)) return;
		// Switching comments keeps this draft; it must not delete the mark of an unsaved blank one.
		flushDraft();
		draft = {
			id: entry.row.id, highlightId: entry.row.id, body: entry.row.body_md,
			original: entry.row.body_md, editing: entry.row.body_md.trim() !== '',
			color: noteColor(entry.row.color)
		};
	}
	async function changeNoteColor(color: NoteColor) {
		if (!draft) return;
		const row = controller.highlights.find((item) => item.id === draft?.highlightId);
		if (!row) {
			draft.color = color;
			return;
		}
		noteSaving = true;
		try {
			if (await controller.updateNoteColor(row, color)) draft.color = color;
		} finally {
			noteSaving = false;
		}
	}
	/** One annotation, one delete: the comment body lives on the row, so the row group goes. */
	async function deleteComment() {
		if (!isMarkEntry(entry)) return;
		const row = entry.row;
		// Deleting wins over flushing: dropping the draft first stops the guard from writing it back.
		draft = null;
		await ondeleteComment(row);
	}
	async function saveNote(body: string) {
		// The card can close while the write is in flight (Escape or close bypasses the saving guard and
		// clears `draft`), so the save owns the draft it started with and never touches a later one.
		const current = draft;
		if (!current) return;
		current.body = body;
		noteSaving = true;
		try {
			if (!await controller.saveNote(current)) return;
			if (draft !== current) return;
			// Keep the editor open and mounted; the committed body becomes the baseline, so a second
			// save updates this comment and closing has nothing left to flush.
			current.body = body;
			current.original = body;
			current.editing = true;
		} finally {
			noteSaving = false;
		}
	}
	async function saveText() {
		if (!textDraft || isMarkEntry(entry) || entry.row.kind !== 'text' || !textDraft.text.trim()) return;
		if (await controller.updatePageAnnotation(entry.row, { kind: 'text', data: { ...textDraft } })) textDraft = null;
	}
	const markStyles: { value: HighlightStyle; label: () => string }[] = [
		{ value: 'highlight', label: () => m['pv8.highlight']() },
		{ value: 'underline', label: () => m['pv8.underline']() },
		{ value: 'strikeout', label: () => m['pv8.strikeout']() }
	];
	const title = $derived(entry.page === null
		? m['rp7.title_other']({ kind: entryLabel(entry) })
		: m['rp7.title']({ kind: entryLabel(entry), page: entry.page }));
	const color = $derived(entry.kind === 'mark' ? entry.swatch.hex
		: entry.kind === 'comment' ? null
			: entry.row.kind === 'text' || entry.row.kind === 'ink' ? entry.row.data.color : null);
	/** The comment entry's own row, whose colour is the only colour the annotation has. */
	const commentTint = $derived(entry.kind === 'comment' ? entry.row.color : null);
	const imageHash = $derived(entry.kind === 'image' && entry.row.kind === 'image' ? entry.row.data.asset : null);

	function fullStamp(value: string) {
		return formatDisplayDateTime(value, { date: { kind: 'preset', id: 'full' } });
	}

	onMount(() => {
		const unregister = registerGuard(guard);
		dialog?.showModal();
		closeButton?.focus();
		if (editComments && isMarkEntry(entry) && !readonly) editComment();
		else if (editComments && !isMarkEntry(entry) && entry.row.kind === 'text' && !readonly) {
			textDraft = { ...entry.row.data };
			textOriginal = JSON.stringify(textDraft);
			void tick().then(() => dialog?.querySelector<HTMLTextAreaElement>('textarea')?.focus({ preventScroll: true }));
		}
		const escape = (event: KeyboardEvent) => {
			if (event.target instanceof Element && event.target.closest('#app-confirmation')) return;
			if (event.key !== 'Escape' || !dialog?.open) return;
			event.preventDefault();
			event.stopPropagation();
			close(true);
		};
		window.addEventListener('keydown', escape, true);
		return () => {
			unregister();
			window.removeEventListener('keydown', escape, true);
			if (dialog?.open) dialog.close();
		};
	});

	$effect(() => {
		const hash = imageHash;
		void retryImage;
		if (!hash) return;
		const abort = new AbortController();
		let acquired: string | null = null;
		imageUrl = null;
		imageError = false;
		imageLoading = true;
		void annotationAssetUrl(hash, abort.signal).then((url) => {
			if (abort.signal.aborted) releaseAnnotationAssetUrl(url);
			else { acquired = url; imageUrl = url; imageLoading = false; }
		}).catch((error: unknown) => {
			if (abort.signal.aborted) return;
			console.error('Could not load annotation image', error);
			imageError = true;
			imageLoading = false;
		});
		return () => {
			abort.abort();
			if (acquired) releaseAnnotationAssetUrl(acquired);
		};
	});

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.stopPropagation();
			return;
		}
		if (event.key !== 'Tab') return;
		const next = nextTrappedFocus(focusableWithin(dialog ?? null), document.activeElement, event.shiftKey);
		if (next) { event.preventDefault(); next.focus(); }
	}

	async function jump() {
		if (await onjump(entry)) onclose(false, false);
	}
	async function remove(): Promise<boolean> {
		if (!await ondelete(entry)) return false;
		onclose(false, false);
		return true;
	}
</script>

<dialog
	bind:this={dialog}
	class="rp7-dialog"
	aria-labelledby="rp7-dialog-title"
	oncancel={(event) => { event.preventDefault(); close(true); }}
	{onkeydown}
>
	<header class="rp7-dialog-header">
		<h2 id="rp7-dialog-title">{title}</h2>
		<button bind:this={closeButton} type="button" class="rp7-icon-button" aria-label={m['rp7.close']()} title={m['rp7.close']()} onclick={() => close(true)}>
			<Icon name="x" class="size-4" />
		</button>
	</header>
	<div class="rp7-dialog-body">
		{#if controller.actionError || controller.pendingError}
			<div role="alert" class="rp7-dialog-error">
				<p>{controller.actionError || controller.pendingError}</p>
				{#if controller.pendingError}
					<button type="button" class="rp7-link" onclick={() => controller.retryWrites()}>{m['reader.retry_saves']()}</button>
				{/if}
			</div>
		{/if}
		<dl class="rp7-metadata">
			{#if commentTint}
				<div><dt>{m['rp7.note_color']()}</dt><dd><span class="rp7-color-chip" style:background-color={noteBackground(commentTint)}></span>{noteColorName(noteColor(commentTint))}</dd></div>
			{:else if color}
				<div><dt>{m['rp7.color']()}</dt><dd><span class="rp7-color-chip" style:background-color={color}></span>{markColorName(color)}</dd></div>
			{/if}
			<div><dt>{m['rp7.created']()}</dt><dd><time datetime={entry.createdAt} title={entry.createdAt}>{fullStamp(entry.createdAt)}</time></dd></div>
			<div><dt>{m['rp7.updated']()}</dt><dd><time datetime={entry.updatedAt} title={entry.updatedAt}>{fullStamp(entry.updatedAt)}</time></dd></div>
		</dl>
		{#if isMarkEntry(entry)}
			<blockquote class="rp7-quote">{entry.row.text}</blockquote>
			{#if editComments && !readonly}
				{#if entry.row.style !== 'strikeout'}
					<ColorPalette value={highlightColor(entry.row.color)} label={m['reader.annotations.color']()} disabled={controller.busy} onpick={(color) => { if (isMarkEntry(entry)) void controller.updateHighlight(entry.row, { color }); }} />
				{/if}
				<div class="my-3 flex flex-wrap gap-2" role="group" aria-label={m['pv8.style']()}>
					{#each markStyles as style}
						<button type="button" class="rp7-footer-button" aria-pressed={(entry.row.style ?? 'highlight') === style.value} disabled={controller.busy} onclick={() => { if (isMarkEntry(entry)) void controller.updateHighlight(entry.row, { style: style.value }); }}>{style.label()}</button>
					{/each}
				</div>
			{/if}
		{:else if entry.row.kind === 'text'}
			{#if textDraft && !readonly}
				<form class="space-y-3" onsubmit={(event) => { event.preventDefault(); void saveText(); }}>
					<textarea class="min-h-36 w-full rounded border border-[var(--shell-border)] p-2" aria-label={m['pv9.text']()} maxlength="4000" bind:value={textDraft.text} readonly={controller.busy}></textarea>
					<div class="flex flex-wrap items-center gap-3">
						<label>{m['pv9.color']()} <input type="color" bind:value={textDraft.color} disabled={controller.busy} /></label>
						<label>{m['pv9.size']()} <select bind:value={textDraft.size} disabled={controller.busy}><option value={0.012}>S</option><option value={0.018}>M</option><option value={0.028}>L</option></select></label>
					</div>
					<div class="flex gap-3">
						<button type="submit" class="rp7-footer-button" disabled={controller.busy || !textDraft.text.trim()}>{m['pv9.done']()}</button>
						<button type="button" class="rp7-footer-button" disabled={controller.busy} onclick={async () => { if (await guard()) textDraft = null; }}>{m['reader.note.cancel']()}</button>
					</div>
				</form>
			{:else}
				<div class="rp7-full-text">{entry.row.data.text}</div>
			{/if}
		{:else if entry.row.kind === 'ink'}
			<svg
				class="rp7-ink-preview"
				role="img"
				aria-label={m['pv10.drawing']()}
				viewBox={`${entry.row.locator.rect.x} ${entry.row.locator.rect.y} ${entry.row.locator.rect.width} ${entry.row.locator.rect.height}`}
			>
				{#each entry.row.data.strokes as stroke}
					<path d={strokePath(stroke)} fill="none" stroke={entry.row.data.color} stroke-width={entry.row.data.width} stroke-linecap="round" stroke-linejoin="round" />
				{/each}
			</svg>
		{:else if entry.row.kind === 'image'}
			{#if imageLoading}
				<p role="status">{m['rp7.image_loading']()}</p>
			{:else if imageError}
				<div role="alert">
					<p>{m['rp7.image_error']()}</p>
					<button type="button" class="rp7-link" onclick={() => { retryImage += 1; }}>{m['rp7.retry_image']()}</button>
				</div>
			{:else if imageUrl}
				<img
					class="rp7-image-preview"
					src={imageUrl}
					alt={m['rp7.image_alt']()}
					onerror={() => { console.error('Could not decode annotation image'); imageError = true; imageUrl = null; }}
				/>
			{/if}
		{/if}
		{#if isMarkEntry(entry)}
			<section aria-labelledby="rp7-comments-title" class="rp7-dialog-comments">
				<h3 id="rp7-comments-title">{m['rp7.comments']()}</h3>
				{#if entry.row.body_md.trim()}
					<div class="rp7-note-card my-3" style:--note-bg={noteBackground(entry.row.color)} data-note-id={entry.row.id}>
						<div class="reader-markdown break-words text-sm">{@html renderNoteMarkdown(entry.row.body_md)}</div>
						{#if !readonly}
							<div class="mt-2 flex gap-3 text-xs">
								<button type="button" disabled={controller.busy} onclick={editComment}>{m['reader.note.edit']()}</button>
								<button type="button" disabled={controller.busy} onclick={() => void deleteComment()}>{m['reader.annotations.delete']()}</button>
							</div>
						{/if}
					</div>
				{/if}
				{#if draft}
					{#key draft.id}
						<StickyNote initial={draft.original} editing={draft.editing} color={draft.color} saving={noteSaving} onchange={(body) => { if (draft) draft.body = body; }} oncolor={(color) => void changeNoteColor(color)} ondelete={draft.editing ? () => void deleteComment() : undefined} onsave={(body) => { void saveNote(body); }} oncancel={(body) => { if (draft) draft.body = body; void guard(); }} />
					{/key}
				{:else if !readonly && !entry.row.body_md.trim()}
					<button type="button" class="rp7-link" disabled={controller.busy} onclick={editComment}>{m['rp7.add_comment']()}</button>
				{/if}
			</section>
		{/if}
	</div>
	<footer class="rp7-dialog-footer">
		{#if !readonly}
			<button type="button" class="rp7-footer-button" disabled={controller.busy} onclick={jump}>{m['rp7.go_to_page']()}</button>
			<DeleteButton excerpt={entry.kind === 'comment' ? entry.commentExcerpt || entryLabel(entry) : entry.excerpt || entryLabel(entry)} busy={controller.busy} twoStep={entry.kind !== 'comment'} ondelete={async () => { await remove(); }} icon={false} />
		{/if}
	</footer>
</dialog>
