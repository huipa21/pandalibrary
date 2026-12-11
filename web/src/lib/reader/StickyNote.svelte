<script lang="ts">
	import { onMount, tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import Icon, { type IconName } from '#lib/bookview/Icon.svelte';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';
	import { NOTE_COLORS, NOTE_HEX, noteBackground, noteColor, type NoteColor } from './annotations.js';
	import { renderNoteMarkdown } from './markdown.js';
	import { noteColorName } from './note-labels.js';
	import { toggleBullets, toggleInline, type InlineFormat } from './note-format.js';
	import { prepareAnnotationImage, uploadAnnotationAsset } from './assets/assets-api.js';
	import { AnnotationImageError } from './assets/errors.js';
	import AnnotationImage from './AnnotationImage.svelte';
	import {
		canRedo, canUndo, createHistory, recordEdit, redoStep, resetHistory, undoStep,
		type NoteHistory, type NoteSnapshot
	} from './note-history.js';

	let { initial, editing, color = 'yellow', disabled = false, saving = false, error = null,
	floating = false, asset = null, onsave, oncancel, onchange, oncolor, ondelete }: {
		initial: string;
		/**
		 * Whether this note already exists. Hosts flip this after a successful save, so the dialog title
		 * moves from "Add comment" to "Edit comment" without the card closing.
		 */
		editing: boolean;
		color?: string;
		disabled?: boolean;
		saving?: boolean;
		error?: string | null;
		/** True when a positioned wrapper controls the card size; the card then fills it. */
		floating?: boolean;
		/** Committed image attachment hash, or null for a text-only note. */
		asset?: string | null;
		onsave: (body: string, asset: string | null) => void;
		oncancel: (body: string, asset: string | null) => void;
		onchange?: (body: string, asset: string | null) => void;
		oncolor?: (color: NoteColor) => void;
		ondelete?: () => void;
	} = $props();

	// svelte-ignore state_referenced_locally
	let body = $state(initial);
	// Snapshot of the prop as last consumed, so an external `initial` change reaches the textarea
	// without overwriting what the reader is typing.
	// svelte-ignore state_referenced_locally
	let consumed = initial;
	// svelte-ignore state_referenced_locally
	let image = $state<string | null>(asset);
	/** Committed asset as last consumed, so an external removal or swap reaches the card. */
	// svelte-ignore state_referenced_locally
	let consumedAsset = asset;
	let uploading = $state(false);
	let imageError = $state<string | null>(null);
	let fileInput = $state<HTMLInputElement>();
	let selectionStart = $state(0);
	let selectionEnd = $state(0);
	let paletteOpen = $state(false);
	/** Markdown stays the stored format: preview only renders it, the textarea is the editor. */
	let mode = $state<'write' | 'preview'>('write');

	let textarea = $state<HTMLTextAreaElement>();
	let root: HTMLDivElement;
	let paletteRow: HTMLDivElement | undefined = $state();
	let paletteTrigger: HTMLButtonElement | undefined = $state();
	/** Element that owned focus when the palette opened; it gets focus back when the row closes. */
	let paletteReturnFocus: HTMLElement | null = null;
	let composing = false;
	let applying = false;

	/** Palette tiles are laid out in five columns, so vertical arrows step one row. */
	const PALETTE_COLUMNS = 5;
	/** Clipboard gestures are always their own step, however quickly they follow typing. */
	const CLIPBOARD_INPUT = /paste|drop|cut/i;
	// svelte-ignore state_referenced_locally
	let history = $state<NoteHistory>(createHistory({ body: initial, start: 0, end: 0 }));
	/** Palette tile that owns the row's tab stop, so arrows and Tab agree on one tile. */
	let focusedOption = $state<NoteColor | null>(null);

	const paletteId = $props.id();
	const current = $derived(noteColor(color));
	const background = $derived(noteBackground(color));
	const undoable = $derived(canUndo(history));
	const redoable = $derived(canRedo(history));
	const formats: readonly { kind: InlineFormat | 'bullets'; icon: IconName; label: () => string }[] = [
		{ kind: 'bold', icon: 'bold', label: m['reader.note.bold'] },
		{ kind: 'italic', icon: 'italic', label: m['reader.note.italic'] },
		{ kind: 'underline', icon: 'underline', label: m['reader.note.underline'] },
		{ kind: 'strikethrough', icon: 'strikethrough', label: m['reader.note.strikethrough'] },
		{ kind: 'bullets', icon: 'list', label: m['reader.note.bullets'] }
	];
	/** A marker is active when toggling it at the current selection would remove one. */
	const pressed = $derived.by(() => {
		const active = (kind: InlineFormat | 'bullets'): boolean => {
			const next = kind === 'bullets'
				? toggleBullets(body, selectionStart, selectionEnd)
				: toggleInline(body, selectionStart, selectionEnd, kind);
			return next.value.length < body.length;
		};
		return new Set(formats.filter((format) => active(format.kind)).map((format) => format.kind));
	});

	$effect(() => {
		if (initial === consumed) return;
		consumed = initial;
		// A post-save sync lands here with the value the reader already has; resetting the history for
		// it would throw away every step taken since the card opened.
		if (initial === body) return;
		body = initial;
		history = resetHistory({ body: initial, start: 0, end: 0 });
	});

	$effect(() => {
		if (asset === consumedAsset) return;
		consumedAsset = asset;
		// An upload in flight is the reader's newer intent; it must not be replaced by a stale prop.
		if (uploading) return;
		if (asset === image) return;
		image = asset;
	});

	onMount(() => {
		// Preview unmounts the field, so every textarea access has to tolerate it being absent.
		if (!textarea) return;
		textarea.focus({ preventScroll: true });
		syncSelection();
	});

	function syncSelection() {
		if (!textarea) return;
		selectionStart = textarea.selectionStart;
		selectionEnd = textarea.selectionEnd;
	}

	function oninput(event: Event) {
		if (!textarea) return;
		const value = textarea.value;
		body = value;
		syncSelection();
		if (composing || applying) return;
		onchange?.(value, image);
		captureEdit(!CLIPBOARD_INPUT.test(event instanceof InputEvent ? event.inputType : ''));
	}

	function oncompositionstart() {
		composing = true;
	}

	function oncompositionend() {
		composing = false;
		syncSelection();
		// An IME commit is one finished edit, never part of the surrounding typing burst.
		captureEdit(false);
	}

	/** The field's current value and caret, or `null` while preview has unmounted the field. */
	function fieldSnapshot(): NoteSnapshot | null {
		if (!textarea) return null;
		return { body: textarea.value, start: textarea.selectionStart, end: textarea.selectionEnd };
	}

	/**
	 * Records the field's current state as an undo step. `coalesce` merges a keystroke into the step on
	 * top while typing continues; either way that step ends up holding the latest text.
	 */
	function captureEdit(coalesce: boolean) {
		if (applying || composing) return;
		const snapshot = fieldSnapshot();
		if (!snapshot) return;
		history = recordEdit(history, snapshot, { coalesce, now: Date.now() });
	}

	/**
	 * Pushes the latest keystroke before a step is taken. Coalescing leaves the top step stale for part
	 * of a typing burst, so without this Undo would skip text the reader can still see and Redo could
	 * not put it back.
	 */
	function commitLiveEdit() {
		const snapshot = fieldSnapshot();
		if (!snapshot) return;
		if (history.entries[history.index]?.body === snapshot.body) return;
		history = recordEdit(history, snapshot, { coalesce: false, now: Date.now() });
	}

	/** Writes a whole value into the field without recording it as an edit. */
	function writeValue(value: string, start: number, end: number) {
		if (!textarea) return;
		// Selecting or replacing the whole value scrolls the field, so the reader's position returns last.
		const scrollTop = textarea.scrollTop;
		applying = true;
		textarea.focus({ preventScroll: true });
		textarea.value = value;
		textarea.dispatchEvent(new Event('input', { bubbles: true }));
		applying = false;
		body = value;
		const caretStart = Math.min(start, value.length);
		const caretEnd = Math.min(end, value.length);
		textarea.setSelectionRange(caretStart, caretEnd);
		selectionStart = caretStart;
		selectionEnd = caretEnd;
		textarea.scrollTop = scrollTop;
	}

	/**
	 * Writes a snapshot into the field. `keepCaret` is set only for the history's base step, which carries
	 * no caret of its own: restoring its bare 0/0 would drop the reader at the start of the note, so the
	 * live caret is kept, clamped into the text. Undo/redo is a field action, so an open palette closes
	 * without returning focus — the textarea takes it back below.
	 */
	async function applySnapshot(snapshot: NoteSnapshot, keepCaret: boolean) {
		paletteOpen = false;
		focusedOption = null;
		paletteReturnFocus = null;
		if (mode !== 'write') await showWrite();
		if (!textarea) return;
		const start = keepCaret ? Math.min(textarea.selectionStart, snapshot.body.length) : snapshot.start;
		const end = keepCaret ? Math.min(textarea.selectionEnd, snapshot.body.length) : snapshot.end;
		writeValue(snapshot.body, start, end);
		// The input event path skips the change callback while the snapshot is being applied.
		onchange?.(snapshot.body, image);
	}

	async function undo() {
		if (disabled || saving || composing) return;
		commitLiveEdit();
		if (!canUndo(history)) return;
		history = undoStep(history);
		await applySnapshot(history.entries[history.index], history.index === 0);
	}

	async function redo() {
		if (disabled || saving || composing) return;
		commitLiveEdit();
		if (!canRedo(history)) return;
		history = redoStep(history);
		await applySnapshot(history.entries[history.index], history.index === 0);
	}

	/** Saving leaves the card open, so focus and caret go straight back to the field. */
	async function save() {
		if (disabled || saving || (!body.trim() && !image)) return;
		onsave(body, image);
		await tick();
		if (!textarea) return;
		textarea.focus({ preventScroll: true });
		const start = Math.min(selectionStart, textarea.value.length);
		const end = Math.min(selectionEnd, textarea.value.length);
		textarea.setSelectionRange(start, end);
		syncSelection();
	}

	/** Formatting is a write-mode action: the field comes back focused with the caret it had. */
	async function showWrite() {
		if (mode === 'write') return;
		mode = 'write';
		await tick();
		if (!textarea) return;
		textarea.focus({ preventScroll: true });
		textarea.setSelectionRange(selectionStart, selectionEnd);
		syncSelection();
	}

	function showPreview() {
		// Remember the caret before the field unmounts, so switching back lands where the reader left it.
		if (textarea) {
			selectionStart = textarea.selectionStart;
			selectionEnd = textarea.selectionEnd;
		}
		mode = 'preview';
	}

	function togglePalette() {
		if (disabled || saving) return;
		if (paletteOpen) {
			closePalette();
			return;
		}
		paletteReturnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		paletteOpen = true;
	}

	function closePalette() {
		paletteOpen = false;
		focusedOption = null;
		const target = paletteReturnFocus;
		paletteReturnFocus = null;
		target?.focus();
	}

	function chooseColor(option: NoteColor) {
		if (option !== current) oncolor?.(option);
		paletteOpen = false;
		focusedOption = null;
		paletteReturnFocus = null;
		// Picking a colour is a formatting step, not a dismissal: the caret must stay in the note so
		// the reader can keep typing, and typing must continue where it stopped.
		if (!textarea) {
			paletteTrigger?.focus({ preventScroll: true });
			return;
		}
		textarea.focus({ preventScroll: true });
		textarea.setSelectionRange(selectionStart, selectionEnd);
	}

	async function applyFormat(kind: InlineFormat | 'bullets') {
		if (disabled || saving || composing) return;
		if (mode !== 'write') await showWrite();
		if (!textarea) return;
		const next = kind === 'bullets'
			? toggleBullets(textarea.value, textarea.selectionStart, textarea.selectionEnd)
			: toggleInline(textarea.value, textarea.selectionStart, textarea.selectionEnd, kind);

		// Formatting is one discrete undo step: the history owns it, so the field is written directly
		// instead of going through the browser's own editing command stack.
		writeValue(next.value, next.selectionStart, next.selectionEnd);
		captureEdit(false);
		onchange?.(next.value, image);
	}

	/** Opens the hidden picker; the input's change handler runs the upload. */
	function pickImage() {
		if (disabled || saving || uploading) return;
		fileInput?.click();
	}

	/** Uploads the picked file and swaps the note's image for its content hash. */
	async function insertImage(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0] ?? null;
		// Reset first, so picking the same file again still fires a change event.
		input.value = '';
		if (!file || disabled || saving || uploading) return;
		uploading = true;
		imageError = null;
		try {
			const prepared = await prepareAnnotationImage(file);
			const uploaded = await uploadAnnotationAsset(prepared);
			image = uploaded.sha256;
			onchange?.(body, image);
		} catch (error) {
			// `AnnotationImageError` already carries the localised catalogue message (offline included).
			imageError = error instanceof AnnotationImageError ? error.message
				: error instanceof Error ? error.message : m['reader.error.save']();
		} finally {
			uploading = false;
		}
	}

	/** Drops the attachment; an empty body then makes the note save as a plain mark again. */
	function removeImage() {
		if (disabled || saving || uploading) return;
		image = null;
		imageError = null;
		onchange?.(body, null);
	}

	/**
	 * The palette is one composite widget: horizontal arrows step one tile and wrap, vertical arrows
	 * step one row of the five-column grid and wrap, Home/End jump, Escape closes only the row.
	 */
	function movePaletteFocus(event: KeyboardEvent): boolean {
		if (!paletteOpen || !paletteRow || !(event.target instanceof Node)) return false;
		const onTrigger = event.target === paletteTrigger;
		if (!onTrigger && !paletteRow.contains(event.target)) return false;
		if (event.key === 'Escape') {
			event.preventDefault();
			event.stopPropagation();
			closePalette();
			return true;
		}
		const steps: Record<string, number> = {
			ArrowRight: 1,
			ArrowLeft: -1,
			ArrowDown: PALETTE_COLUMNS,
			ArrowUp: -PALETTE_COLUMNS
		};
		const step = steps[event.key] ?? 0;
		if (step === 0 && event.key !== 'Home' && event.key !== 'End') return false;
		const options = [...paletteRow.querySelectorAll<HTMLButtonElement>('[role="radio"]:not(:disabled)')];
		if (options.length === 0) return false;
		const checked = options.findIndex((option) => option.getAttribute('aria-checked') === 'true');
		// The trigger owns no tile, so the row starts at the checked colour. A tile that already holds
		// focus (or last held it) is where the arrows continue from.
		const focused = options.indexOf(document.activeElement as HTMLButtonElement);
		const from = onTrigger || focused < 0 ? Math.max(checked, 0) : focused;
		const next = event.key === 'Home' ? 0
			: event.key === 'End' ? options.length - 1
			: (from + step + options.length) % options.length;
		event.preventDefault();
		options[next].focus();
		return true;
	}

	function onkeydown(event: KeyboardEvent) {
		if (paletteOpen && movePaletteFocus(event)) return;
		if (!composing && !disabled && !saving && (event.metaKey || event.ctrlKey) && !event.altKey) {
			const key = event.key.toLowerCase();
			if (key === 'z' || key === 'y') {
				// The card owns undo: the browser's own textarea stack knows nothing about snapshots.
				event.preventDefault();
				event.stopPropagation();
				void (key === 'y' || event.shiftKey ? redo() : undo());
				return;
			}
		}
		if (event.key === 'Escape') {
			event.preventDefault();
			event.stopPropagation();
			oncancel(body, image);
		} else if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
			event.preventDefault();
			event.stopPropagation();
			void save();
		} else if (event.key === 'Tab') {
			const next = nextTrappedFocus(focusableWithin(root), document.activeElement, event.shiftKey);
			if (next) { event.preventDefault(); next.focus(); }
		}
	}
</script>

<div
	bind:this={root}
	class="sticky-note"
	class:sticky-note-floating={floating}
	style:--note-bg={background}
	role="dialog"
	tabindex="-1"
	aria-label={editing ? m['pv8.edit_comment']() : m['pv8.add_comment']()}
	{onkeydown}
>
	<div class="sticky-note-header" data-note-drag>
		<div class="sticky-note-header-group">
			<button
				type="button"
				class="sticky-note-action"
				aria-label={m['reader.note.undo']()}
				title={m['reader.note.undo']()}
				disabled={disabled || saving || !undoable}
				onmousedown={(event) => event.preventDefault()}
				onclick={() => void undo()}
			>
				<Icon name="undo" class="size-[18px]" />
			</button>
			<button
				type="button"
				class="sticky-note-action"
				aria-label={m['reader.note.redo']()}
				title={m['reader.note.redo']()}
				disabled={disabled || saving || !redoable}
				onmousedown={(event) => event.preventDefault()}
				onclick={() => void redo()}
			>
				<Icon name="redo" class="size-[18px]" />
			</button>
		</div>
		<div class="sticky-note-header-group">
			<button
				type="button"
				class="sticky-note-action"
				aria-label={m['reader.note.preview']()}
				title={m['reader.note.preview']()}
				aria-pressed={mode === 'preview'}
				onclick={() => (mode === 'preview' ? void showWrite() : showPreview())}
			>
				<Icon name={mode === 'preview' ? 'eye-off' : 'eye'} class="size-[18px]" />
			</button>
			<button
				bind:this={paletteTrigger}
				type="button"
				class="sticky-note-action"
				aria-label={m['reader.note.color']()}
				aria-expanded={paletteOpen}
				aria-controls={paletteOpen ? paletteId : undefined}
				title={m['reader.note.color']()}
				disabled={disabled || saving}
				onclick={togglePalette}
			>
				<Icon name="palette" class="size-[18px]" />
			</button>
			{#if ondelete}
				<button
					type="button"
					class="sticky-note-action"
					aria-label={m['reader.note.delete']()}
					title={m['reader.note.delete']()}
					disabled={disabled || saving}
					onclick={ondelete}
				>
					<Icon name="trash" class="size-[18px]" />
				</button>
			{/if}
			<button
				type="button"
				class="sticky-note-action"
				aria-label={m['reader.note.cancel']()}
				title={m['reader.note.close']()}
				onclick={() => oncancel(body, image)}
			>
				<Icon name="x" class="size-[18px]" />
			</button>
		</div>
	</div>

	{#if paletteOpen}
		<div
			bind:this={paletteRow}
			id={paletteId}
			class="sticky-note-palette"
			role="radiogroup"
			aria-label={m['reader.note.color']()}
		>
			{#each NOTE_COLORS as option (option)}
				<button
					type="button"
					class="sticky-note-swatch"
					role="radio"
					aria-checked={option === current}
					aria-label={noteColorName(option)}
					title={noteColorName(option)}
					tabindex={(focusedOption ?? current) === option ? 0 : -1}
					disabled={disabled || saving}
					style:--swatch-color={NOTE_HEX[option]}
					onmousedown={(event) => event.preventDefault()}
					onfocus={() => { focusedOption = option; }}
					onclick={() => chooseColor(option)}
				>
					{#if option === current}<Icon name="check" class="size-3" />{/if}
				</button>
			{/each}
		</div>
	{/if}

	<div class="sticky-note-content">
		{#if mode === 'write'}
			{#if image}
				<div class="sticky-note-image">
					<AnnotationImage sha256={image} alt={m['reader.note.image']()} class="max-h-40 w-auto rounded border border-slate-200" />
					<button
						type="button"
						class="sticky-note-action"
						aria-label={m['reader.note.remove_image']()}
						title={m['reader.note.remove_image']()}
						disabled={disabled || saving || uploading}
						onclick={removeImage}
					>
						<Icon name="x" class="size-[18px]" />
					</button>
				</div>
			{/if}
			<textarea
				bind:this={textarea}
				bind:value={body}
				class="sticky-note-input"
				aria-label={m['pv8.comment']()}
				readonly={disabled || saving}
				{oninput}
				onselect={syncSelection}
				onkeyup={syncSelection}
				onclick={syncSelection}
				oncompositionstart={oncompositionstart}
				oncompositionend={oncompositionend}
			></textarea>
		{:else}
			<!-- Focusable so a long preview scrolls with the keyboard; axe requires scrollable regions to be reachable. -->
			<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
			<div class="sticky-note-preview" tabindex="0">
				{#if image}
					<div class="sticky-note-preview-image">
						<AnnotationImage sha256={image} alt={m['reader.note.image']()} />
					</div>
				{/if}
				{#if body.trim()}
					{@html renderNoteMarkdown(body)}
				{:else if !image}
					<p class="sticky-note-preview-empty">{m['reader.note.empty_preview']()}</p>
				{/if}
			</div>
		{/if}
	</div>

	{#if imageError || error}
		<p class="sticky-note-error" role="alert">{imageError ?? error}</p>
	{/if}

	<div class="sticky-note-footer">
		<div class="sticky-note-tools" role="group" aria-label={m['reader.note.formatting']()}>
			{#each formats as format (format.kind)}
				<button
					type="button"
					class="sticky-note-action"
					aria-label={format.label()}
					aria-pressed={pressed.has(format.kind)}
					title={format.label()}
					disabled={disabled || saving}
					onmousedown={(event) => event.preventDefault()}
					onclick={() => void applyFormat(format.kind)}
				>
					<Icon name={format.icon} class="size-[18px]" />
				</button>
			{/each}
			<button
				type="button"
				class="sticky-note-action"
				aria-label={m['reader.note.insert_image']()}
				title={m['reader.note.insert_image']()}
				disabled={disabled || saving || uploading}
				onmousedown={(event) => event.preventDefault()}
				onclick={pickImage}
			>
				<Icon name="image" class="size-[18px]" />
			</button>
		</div>
		<input
			bind:this={fileInput}
			type="file"
			accept="image/png,image/jpeg,image/webp"
			class="sr-only"
			tabindex="-1"
			onchange={insertImage}
		/>
		{#if uploading}
			<span class="sticky-note-status" role="status">{m['reader.note.image_uploading']()}</span>
		{/if}
		<button
			type="button"
			class="sticky-note-action"
			aria-label={saving ? m['reader.note.saving']() : m['reader.note.save']()}
			title={saving ? m['reader.note.saving']() : m['reader.note.save']()}
			disabled={disabled || saving || (!body.trim() && !image)}
			onclick={() => void save()}
		>
			<Icon name="save" class="size-[18px]" />
		</button>
	</div>
</div>

<style>
	.sticky-note {
		--note-bg: #fff3af;
		box-sizing: border-box;
		display: flex;
		flex-direction: column;
		width: 100%;
		max-width: 100%;
		border-radius: 2px 2px 14px 2px;
		background: var(--note-bg);
		color: #493d1b;
		box-shadow: 0 8px 22px rgb(0 0 0 / 18%);
		font-size: 14px;
		line-height: 1.5;
	}
	.sticky-note-floating { width: 100%; height: 100%; min-height: 0; }
	.sticky-note-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 2px;
		width: 100%;
		padding: 6px 8px;
	}
	/* Two groups: undo/redo stay top-left, the card actions sit top-right. */
	.sticky-note-header-group { display: flex; align-items: center; gap: 2px; flex: none; }
	/* The header is the card's drag handle when the wrapper positions the card. */
	.sticky-note-floating [data-note-drag] {
		cursor: grab;
		user-select: none;
		-webkit-user-select: none;
		touch-action: none;
	}
	.sticky-note-floating [data-note-drag]:active { cursor: grabbing; }
	/* The tiles are laid out like the notes themselves: five columns of pastel cards spanning the card.
	   The side padding matches the field and preview so the row lines up with the note text. */
	.sticky-note-palette {
		display: grid;
		grid-template-columns: repeat(5, minmax(0, 1fr));
		gap: 6px;
		justify-content: start;
		padding: 4px 16px 8px;
	}
	.sticky-note-content {
		display: flex;
		flex-direction: column;
		flex: 1 1 auto;
		min-height: 0;
	}
	.sticky-note-floating .sticky-note-content { overflow: hidden; }
	.sticky-note-input {
		box-sizing: border-box;
		display: block;
		flex: 1 1 auto;
		width: 100%;
		min-height: 9rem;
		max-height: 40vh;
		padding: 0 16px;
		resize: none;
		border: 0;
		border-radius: 0;
		background: transparent;
		box-shadow: none;
		outline: none;
		color: #493d1b;
		font: inherit;
		line-height: 1.5;
	}
	/* The app shell paints a dark ring on every focused field. On the note card that reads as a black
	   border, so the field keeps its paper colour and shows no focus ring of its own. Both selectors
	   stay: the shell's `textarea:focus` rule would otherwise bring the dark outline back. */
	.sticky-note .sticky-note-input:focus,
	.sticky-note .sticky-note-input:focus-visible {
		border: 0;
		outline: none;
		box-shadow: none;
	}
	.sticky-note-floating .sticky-note-input { min-height: 0; max-height: none; }
	/* The attachment sits above the field, with its remove action right-aligned on the thumbnail. */
	.sticky-note-image {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 8px;
		padding: 4px 16px 0;
	}
	.sticky-note-preview-image { margin-bottom: 0.35rem; }
	.sticky-note-preview {
		box-sizing: border-box;
		flex: 1 1 auto;
		min-height: 9rem;
		max-height: 40vh;
		overflow: auto;
		padding: 0 16px;
		color: #493d1b;
		font: inherit;
		overflow-wrap: anywhere;
	}
	.sticky-note-floating .sticky-note-preview { min-height: 0; max-height: none; }
	.sticky-note-preview:focus-visible {
		outline: none;
		box-shadow: inset 0 0 0 2px color-mix(in oklab, #493d1b 22%, transparent);
	}
	.sticky-note-preview :global(h1),
	.sticky-note-preview :global(h2),
	.sticky-note-preview :global(h3),
	.sticky-note-preview :global(h4),
	.sticky-note-preview :global(h5),
	.sticky-note-preview :global(h6) {
		margin: 0.5rem 0 0.25rem;
		font-size: 1em;
		font-weight: 700;
	}
	.sticky-note-preview :global(p) { margin: 0.35rem 0; }
	.sticky-note-preview :global(p:first-child) { margin-top: 0; }
	.sticky-note-preview :global(ul),
	.sticky-note-preview :global(ol) { margin: 0.35rem 0; padding-inline-start: 1.25rem; }
	.sticky-note-preview :global(ul) { list-style: disc outside; }
	.sticky-note-preview :global(ol) { list-style: decimal outside; }
	.sticky-note-preview :global(li) { margin: 0.1rem 0; }
	.sticky-note-preview :global(strong) { font-weight: 600; }
	.sticky-note-preview :global(u) { text-decoration: underline; text-underline-offset: 2px; }
	.sticky-note-preview :global(s),
	.sticky-note-preview :global(del) { text-decoration: line-through; }
	.sticky-note-preview :global(code) { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.875em; }
	.sticky-note-preview :global(blockquote) {
		margin: 0.35rem 0;
		padding-inline-start: 0.6rem;
		border-inline-start: 2px solid color-mix(in oklab, #493d1b 35%, transparent);
	}
	.sticky-note-preview-empty {
		margin: 0;
		color: color-mix(in oklab, #493d1b 70%, transparent);
	}
	.sticky-note-error { margin: 0; padding: 0 16px 8px; color: #b91c1c; font-size: 0.75rem; }
	.sticky-note-footer { display: flex; align-items: center; gap: 4px; padding: 6px 8px; }
	/* The left group holds the formatting actions and the image upload; its auto end margin is what
	   keeps the Save action pinned to the far right of the footer. */
	.sticky-note-tools { display: flex; align-items: center; gap: 2px; margin-inline-end: auto; }
	.sticky-note-status { padding: 0 4px; color: color-mix(in oklab, #493d1b 70%, transparent); font-size: 0.75rem; white-space: nowrap; }
	.sticky-note-action {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex: none;
		width: 30px;
		height: 30px;
		padding: 0;
		border: 0;
		border-radius: 8px;
		background: transparent;
		color: inherit;
		font: inherit;
		cursor: pointer;
	}
	.sticky-note-action:hover:not(:disabled) { background: rgb(0 0 0 / 6%); }
	.sticky-note-action[aria-pressed='true'] { background: color-mix(in oklab, #493d1b 14%, transparent); }
	.sticky-note-action:focus-visible { outline: 2px solid currentColor; outline-offset: 1px; }
	.sticky-note-action:disabled { opacity: 0.4; cursor: default; }
	.sticky-note-swatch {
		display: grid;
		place-items: center;
		box-sizing: border-box;
		width: 100%;
		height: 24px;
		padding: 0;
		border: 0;
		border-radius: 4px;
		background: var(--swatch-color);
		/* Pastel on pastel: a hairline ring keeps even the note's own tint readable on the card. */
		box-shadow: inset 0 0 0 1px rgb(0 0 0 / 18%);
		color: #493d1b;
		cursor: pointer;
		/* A colour swatch conveys meaning only through colour, so keep it in forced colours mode. */
		forced-color-adjust: none;
	}
	.sticky-note-swatch:hover:not(:disabled) {
		box-shadow: inset 0 0 0 1px rgb(0 0 0 / 18%), 0 0 0 2px rgb(0 0 0 / 8%);
	}
	.sticky-note-swatch[aria-checked='true'] {
		box-shadow: inset 0 0 0 1px rgb(0 0 0 / 35%), 0 0 0 2px color-mix(in oklab, #493d1b 55%, transparent);
	}
	.sticky-note-swatch:focus-visible { outline: 2px solid currentColor; outline-offset: 2px; }
	.sticky-note-swatch:disabled { opacity: 0.4; cursor: default; }
</style>
