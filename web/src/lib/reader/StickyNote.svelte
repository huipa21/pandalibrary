<script lang="ts">
	import { onMount, tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import Icon, { type IconName } from '#lib/bookview/Icon.svelte';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';
	import { NOTE_COLORS, NOTE_HEX, noteBackground, noteColor, type NoteColor } from './annotations.js';
	import { renderNoteMarkdown } from './markdown.js';
	import { toggleBullets, toggleInline, type InlineFormat } from './note-format.js';

	let { initial, editing, color = 'yellow', disabled = false, saving = false, error = null,
	floating = false, onsave, oncancel, onchange, oncolor, ondelete }: {
		initial: string;
		/** Whether this note already exists; the dialog keeps one name for its whole lifetime. */
		editing: boolean;
		color?: string;
		disabled?: boolean;
		saving?: boolean;
		error?: string | null;
		/** True when a positioned wrapper controls the card size; the card then fills it. */
		floating?: boolean;
		onsave: (body: string) => void;
		oncancel: (body: string) => void;
		onchange?: (body: string) => void;
		oncolor?: (color: NoteColor) => void;
		ondelete?: () => void;
	} = $props();

	// svelte-ignore state_referenced_locally
	let body = $state(initial);
	// Snapshot of the prop as last consumed, so an external `initial` change reaches the textarea
	// without overwriting what the reader is typing.
	// svelte-ignore state_referenced_locally
	let consumed = initial;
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

	const paletteId = $props.id();
	const current = $derived(noteColor(color));
	const background = $derived(noteBackground(color));
	const colorLabels: Record<NoteColor, () => string> = {
		yellow: () => m['rp3.yellow'](),
		green: () => m['rp3.green'](),
		blue: () => m['rp3.blue'](),
		pink: () => m['rp3.pink'](),
		orange: () => m['rp3.orange'](),
		purple: () => m['rp3.purple']()
	};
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
		if (initial !== consumed) {
			consumed = initial;
			body = initial;
		}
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

	function oninput() {
		if (!textarea) return;
		const value = textarea.value;
		body = value;
		syncSelection();
		if (!composing && !applying) onchange?.(value);
	}

	function oncompositionstart() {
		composing = true;
	}

	function oncompositionend() {
		composing = false;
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
		const target = paletteReturnFocus;
		paletteReturnFocus = null;
		target?.focus();
	}

	function chooseColor(option: NoteColor) {
		if (option !== current) oncolor?.(option);
		paletteOpen = false;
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

		// Replace the field through the native editing command so Ctrl/Cmd+Z undoes one format step.
		// Selecting the whole value scrolls the field, so the reader's scroll position is restored last.
		const scrollTop = textarea.scrollTop;
		applying = true;
		textarea.focus({ preventScroll: true });
		textarea.setSelectionRange(0, textarea.value.length);
		let inserted = false;
		try {
			inserted = document.execCommand('insertText', false, next.value);
		} catch {
			inserted = false;
		}
		if (!inserted) {
			textarea.value = next.value;
			textarea.dispatchEvent(new Event('input', { bubbles: true }));
		}
		applying = false;
		body = next.value;
		textarea.setSelectionRange(next.selectionStart, next.selectionEnd);
		textarea.scrollTop = scrollTop;
		syncSelection();
		onchange?.(next.value);
	}

	/** Palette rows are one composite widget: arrows wrap, Home/End jump, Escape closes only the row. */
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
		const step = event.key === 'ArrowRight' || event.key === 'ArrowDown' ? 1
			: event.key === 'ArrowLeft' || event.key === 'ArrowUp' ? -1 : 0;
		if (step === 0 && event.key !== 'Home' && event.key !== 'End') return false;
		const options = [...paletteRow.querySelectorAll<HTMLButtonElement>('[role="radio"]:not(:disabled)')];
		if (options.length === 0) return false;
		const checked = options.findIndex((option) => option.getAttribute('aria-checked') === 'true');
		const index = options.indexOf(document.activeElement as HTMLButtonElement);
		const next = event.key === 'Home' ? 0
			: event.key === 'End' ? options.length - 1
			: onTrigger ? Math.max(checked, 0)
			: (Math.max(index, 0) + step + options.length) % options.length;
		event.preventDefault();
		options[next].focus();
		return true;
	}

	function onkeydown(event: KeyboardEvent) {
		if (paletteOpen && movePaletteFocus(event)) return;
		if (event.key === 'Escape') {
			event.preventDefault();
			event.stopPropagation();
			oncancel(body);
		} else if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
			event.preventDefault();
			event.stopPropagation();
			if (!disabled && !saving && body.trim()) onsave(body);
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
			onclick={() => oncancel(body)}
		>
			<Icon name="x" class="size-[18px]" />
		</button>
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
					aria-label={colorLabels[option]()}
					title={colorLabels[option]()}
					tabindex={option === current ? 0 : -1}
					disabled={disabled || saving}
					onmousedown={(event) => event.preventDefault()}
					onclick={() => chooseColor(option)}
				>
					<span class="sticky-note-swatch-dot" style:background-color={NOTE_HEX[option]} aria-hidden="true">
						{#if option === current}<Icon name="check" class="size-3" />{/if}
					</span>
				</button>
			{/each}
		</div>
	{/if}

	<div class="sticky-note-content">
		{#if mode === 'write'}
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
				{#if body.trim()}
					{@html renderNoteMarkdown(body)}
				{:else}
					<p class="sticky-note-preview-empty">{m['reader.note.empty_preview']()}</p>
				{/if}
			</div>
		{/if}
	</div>

	{#if error}
		<p class="sticky-note-error" role="alert">{error}</p>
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
		</div>
		<button
			type="button"
			class="sticky-note-save"
			aria-label={saving ? m['reader.note.saving']() : m['reader.note.save']()}
			title={saving ? m['reader.note.saving']() : m['reader.note.save']()}
			disabled={disabled || saving || !body.trim()}
			onclick={() => onsave(body)}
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
		gap: 4px;
		align-self: flex-end;
		margin-inline-start: auto;
		padding: 6px 8px;
	}
	/* The header is the card's drag handle when the wrapper positions the card. */
	.sticky-note-floating [data-note-drag] {
		cursor: grab;
		user-select: none;
		-webkit-user-select: none;
		touch-action: none;
	}
	.sticky-note-floating [data-note-drag]:active { cursor: grabbing; }
	.sticky-note-floating .sticky-note-header {
		align-self: stretch;
		margin-inline-start: 0;
		justify-content: flex-end;
	}
	.sticky-note-palette { display: flex; flex-wrap: wrap; gap: 4px; padding: 4px 8px 8px; }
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
	.sticky-note-tools { display: flex; align-items: center; gap: 2px; margin-inline-end: auto; }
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
		width: 30px;
		height: 30px;
		padding: 0;
		border: 0;
		border-radius: 999px;
		background: transparent;
		cursor: pointer;
	}
	.sticky-note-swatch:hover:not(:disabled) { background: rgb(0 0 0 / 6%); }
	.sticky-note-swatch:focus-visible { outline: 2px solid currentColor; outline-offset: 1px; }
	.sticky-note-swatch:disabled { opacity: 0.4; cursor: default; }
	.sticky-note-swatch-dot {
		display: grid;
		place-items: center;
		width: 18px;
		height: 18px;
		border-radius: 999px;
		/* Pastel on pastel: the ring keeps even the note's own colour visible on the card. */
		box-shadow: inset 0 0 0 1px rgb(0 0 0 / 45%);
		color: #493d1b;
		/* A colour swatch conveys meaning only through colour, so keep it in forced colours mode. */
		forced-color-adjust: none;
	}
	.sticky-note-swatch[aria-checked='true'] .sticky-note-swatch-dot {
		box-shadow: inset 0 0 0 1px rgb(0 0 0 / 45%), 0 0 0 2px color-mix(in oklab, #493d1b 45%, transparent);
	}
	.sticky-note-save {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex: none;
		width: 30px;
		height: 30px;
		padding: 0;
		border: 0;
		border-radius: 8px;
		background: color-mix(in oklab, #493d1b 90%, transparent);
		color: var(--note-bg);
		font: inherit;
		font-weight: 600;
		cursor: pointer;
	}
	.sticky-note-save:hover:not(:disabled) { background: color-mix(in oklab, #493d1b 100%, transparent); }
	.sticky-note-save:focus-visible { outline: 2px solid currentColor; outline-offset: 1px; }
	.sticky-note-save:disabled { opacity: 0.4; cursor: default; }
</style>
