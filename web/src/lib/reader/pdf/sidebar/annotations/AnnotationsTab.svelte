<script lang="ts">
	import { checkDraftGuards, type DraftGuard } from '#lib/shell/confirmation.js';
	import { onMount, tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import { isPdfLocator, type Note } from '../../../types.js';
	import { getPdfReaderContext } from '../../context.js';
	import { buildAnnotationList, filterEntries, isMarkEntry, type AnnotationEntry, type MarkEntry } from './annotations-list.js';
	import { VIRTUAL_THRESHOLD } from './virtual-window.js';
	import AnnotationDialog from './AnnotationDialog.svelte';
	import VirtualList from './VirtualList.svelte';
	import './annotations.css';

	const ctx = getPdfReaderContext();
	const controller = ctx.controller;
	let root = $state<HTMLElement>();
	let scrollRoot = $state<HTMLElement>();
	let query = $state('');
	let otherOpen = $state(false);
	let selected = $state<{ entry: AnnotationEntry; readonly: boolean; trigger: HTMLButtonElement; editing: boolean } | null>(null);
	let reveal = $state<{ id: string; seq: number; other: boolean } | null>(null);
	let flashed = $state<AnnotationEntry | null>(null);
	let undo = $state<Parameters<typeof controller.restoreDeletedAnnotation>[0] | null>(null);
	let undoTimer: ReturnType<typeof setTimeout> | undefined;
	let flashTimer: ReturnType<typeof setTimeout> | undefined;
	let jumpVersion = 0;
	let handledReveal = 0;
	const guards = new Set<DraftGuard>();

	const list = $derived(buildAnnotationList({
		highlights: controller.highlights, notes: controller.notes,
		pageAnnotations: [...controller.pageAnnotations, ...controller.otherPageAnnotations],
		fileId: controller.file?.id ?? -1
	}));
	const entries = $derived(filterEntries(list.entries, query));
	const other = $derived(filterEntries(list.otherFile, query));
	const virtual = $derived(entries.length + other.length > VIRTUAL_THRESHOLD);
	const dialogEntry = $derived.by(() => {
		const current = selected;
		if (!current) return null;
		// A comment entry flips back to a bare highlight when its last note goes, so match the row family.
		const live = [...list.entries, ...list.otherFile].find((entry) =>
			entry.id === current.entry.id && isMarkEntry(entry) === isMarkEntry(current.entry));
		if (live) return live;
		// A delete drops the local row before its push settles, so a rejection would restore a row whose
		// dialog the effect below already unmounted. Keep the cached entry for that window; once the write
		// settles, a still-missing row means the row is gone for good and never revives here.
		return controller.busy ? current.entry : null;
	});

	function registerGuard(guard: DraftGuard) {
		guards.add(guard);
		return () => { guards.delete(guard); };
	}
	/**
	 * Closing a note card auto-saves it, so the only remaining guard is the inserted-text draft; a note
	 * draft is written by the dialog's own guard before this returns true.
	 */
	function canDiscard() { return checkDraftGuards([...guards]); }

	onMount(() => {
		const unregisterDraft = controller.registerDraftGuard(canDiscard);
		const unregisterTab = ctx.sidebar.registerGuard(canDiscard);
		const unregisterPainter = ctx.engine.pageLayers.register({
			name: 'annotation-focus', z: 50,
			paint(context) {
				context.layer.style.pointerEvents = 'none';
				if (flashed?.page !== context.page) return;
				const rects = isMarkEntry(flashed) && isPdfLocator(flashed.row.locator)
					? flashed.row.locator.rects : flashed.rect ? [flashed.rect] : undefined;
				for (const rect of rects?.length ? rects : [{ x: 0.02, y: 0.02, width: 0.96, height: 0.96 }]) {
					const outline = document.createElement('div');
					outline.dataset.panelFlash = flashed.id;
					outline.className = 'rp7-page-flash';
					Object.assign(outline.style, {
						position: 'absolute', outline: '3px solid #10b981', outlineOffset: '3px',
						...context.toCss(rect)
					});
					context.layer.append(outline);
				}
			}
		});
		return () => {
			jumpVersion += 1;
			clearTimeout(undoTimer);
			clearTimeout(flashTimer);
			unregisterPainter();
			unregisterTab();
			unregisterDraft();
		};
	});

	async function jump(entry: AnnotationEntry): Promise<boolean> {
		if (entry.page === null || entry.row.book_file_id !== controller.file?.id) return false;
		const version = ++jumpVersion;
		try {
			await ctx.engine.goToPage(entry.page, entry.y);
			if (version !== jumpVersion) return false;
			const previous = flashed?.page;
			clearTimeout(flashTimer);
			flashed = entry;
			if (previous && previous !== entry.page) ctx.engine.pageLayers.repaint(previous);
			ctx.engine.pageLayers.repaint(entry.page);
			flashTimer = setTimeout(() => {
				flashed = null;
				if (entry.page !== null) ctx.engine.pageLayers.repaint(entry.page);
			}, 1000);
			if (!ctx.sidebar.docked) ctx.sidebar.collapse();
			return true;
		} catch (error) {
			console.error('Could not jump to annotation', error);
			ctx.announce(m['reader.error.render']());
			return false;
		}
	}

	async function dialogJump(entry: AnnotationEntry): Promise<boolean> {
		// Jumping navigates away, so the dialog guard flushes its dirty note draft before the move.
		return await canDiscard() && await jump(entry);
	}

	function offerUndo(value: NonNullable<typeof undo>) {
		undo = value;
		clearTimeout(undoTimer);
		undoTimer = setTimeout(() => { undo = null; }, 8000);
		ctx.announce(m['pv10.deleted']());
	}
	async function remove(entry: AnnotationEntry): Promise<boolean> {
		if (!await canDiscard()) return false;
		if (isMarkEntry(entry)) {
			// Closing a dialog with a never-saved blank comment already removed its own highlight.
			if (!controller.highlights.some((row) => row.id === entry.row.id)) return true;
			// A comment deletes as one unit and the controller asks with the comment wording; the row's
			// own two-step button is the confirmation for a plain highlight.
			const removed = entry.kind === 'comment'
				? await controller.removeHighlight(entry.row)
				: await controller.removeHighlight(entry.row, { confirm: false });
			if (removed) {
				offerUndo({ kind: 'mark', row: entry.row, rows: entry.rows ?? [entry.row], notes: entry.notes });
				return true;
			}
		} else if (await controller.removePageAnnotation(entry.row)) {
			offerUndo({ kind: 'insert', row: entry.row });
			return true;
		}
		return false;
	}
	async function removeNote(note: Note) {
		if (!await canDiscard()) return;
		// Capture the owning group first: the delete drops the note from the list.
		const owner = [...list.entries, ...list.otherFile]
			.find((entry): entry is MarkEntry => isMarkEntry(entry) && entry.notes.some((row) => row.id === note.id));
		if (!await controller.deleteNote(note)) return;
		// The last comment of a group takes the highlight with it, so note-only undo would throw.
		if (owner && !controller.highlights.some((row) => row.id === owner.row.id)) {
			// The cascade also dropped the highlight this dialog edits, so close it before the undo offer:
			// an editor left on a dead `highlightId` would swallow every later save without a word.
			void closeDialog(false, false);
			offerUndo({ kind: 'mark', row: owner.row, rows: owner.rows ?? [owner.row], notes: owner.notes });
			return;
		}
		offerUndo({ kind: 'note', row: note });
	}
	async function restore() {
		if (!undo) return;
		if (await controller.restoreDeletedAnnotation(undo)) {
			clearTimeout(undoTimer);
			undo = null;
		}
	}

	function expand(entry: AnnotationEntry, trigger: HTMLButtonElement, readonly: boolean) {
		selected = { entry, readonly, trigger, editing: false };
	}
	async function edit(entry: AnnotationEntry, trigger: HTMLButtonElement) {
		if (!await canDiscard()) return;
		if (entry.kind === 'ink' || entry.kind === 'image') {
			if (await jump(entry)) {
				ctx.engine.viewport.dispatchEvent(new CustomEvent('reader-edit-insert', { detail: entry.id }));
			}
			return;
		}
		selected = { entry, readonly: false, trigger, editing: true };
	}
	async function closeDialog(restoreFocus: boolean, checkDraft = true) {
		// A cascade delete closes the dialog while it is still awaiting, so a late second close is a no-op
		// instead of moving focus again.
		if (!selected) return;
		if (checkDraft && !await canDiscard()) return;
		const trigger = selected?.trigger;
		selected = null;
		if (restoreFocus) void tick().then(() => { if (trigger?.isConnected) trigger.focus({ preventScroll: true }); });
		else if (!ctx.sidebar.open) ctx.engine.viewport.focus({ preventScroll: true });
	}

	/**
	 * A note delete cascades into a highlight delete, so the open row can vanish from the list. The dialog
	 * closes instead of keeping an editor whose `highlightId` no longer exists; `closeDialog` is idempotent,
	 * so a delete path that already closed it is unaffected. `dialogEntry` holds the cached entry while a
	 * write is in flight, so this only fires once the write settled: a restored row keeps its dialog, a row
	 * still missing after a successful delete closes it.
	 */
	$effect(() => {
		if (selected && !dialogEntry) void closeDialog(false, false);
	});

	$effect(() => {
		const target = ctx.sidebar.target;
		if (!target || target.seq === handledReveal || !ctx.sidebar.open || ctx.sidebar.tab !== 'annotations') return;
		const matches = (entry: AnnotationEntry) => target.kind === 'note'
			? isMarkEntry(entry) && entry.notes.some((note) => note.id === target.id)
			: target.kind === 'mark' ? isMarkEntry(entry) && entry.id === target.id
				: target.kind === 'insert' && !isMarkEntry(entry) && entry.id === target.id;
		const current = list.entries.find(matches);
		const fromOther = current ? undefined : list.otherFile.find(matches);
		const found = current ?? fromOther;
		if (found) {
			handledReveal = target.seq;
			if (!filterEntries([found], query).length) query = '';
			if (fromOther) otherOpen = true;
			reveal = { id: found.id, seq: target.seq, other: !!fromOther };
		}
	});
</script>

<div class="rp7-tab" bind:this={root}>
	<header class="rp7-header">
		<form class="min-w-0 flex-1" role="search" onsubmit={(event) => event.preventDefault()}>
			<SearchField label={m['pv10.search']()} placeholder={m['pv10.search']()} bind:value={query} clear={query.trim() !== ''} onclear={() => (query = '')} />
		</form>
		<span class="rp7-count">{m['rp7.count']({ count: list.count })}</span>
	</header>
	{#if controller.actionError || controller.pendingError}
		<div role="alert" class="rp7-error">
			<p>{controller.actionError || controller.pendingError}</p>
			{#if controller.pendingError}
				<button type="button" class="rp7-link" onclick={() => controller.retryWrites()}>{m['reader.retry_saves']()}</button>
			{/if}
		</div>
	{/if}
	<div class="rp7-content" bind:this={scrollRoot}>
		{#if !entries.length && (!query.trim() || !other.length)}
			<p class="rp7-empty">{query.trim() ? m['rp7.no_match']() : m['rp7.empty']()}</p>
		{/if}
		<VirtualList
			{entries}
			{scrollRoot}
			{virtual}
			busy={controller.busy}
			target={reveal && !reveal.other ? reveal : null}
			onjump={jump}
			onedit={edit}
			ondelete={remove}
			onexpand={expand}
		/>
		{#if other.length}
			<details class="rp7-other" bind:open={otherOpen}>
				<summary>{m['rp7.other_files']()} ({other.length})</summary>
				<VirtualList
					entries={other}
					{scrollRoot}
					{virtual}
					readonly
					busy={controller.busy}
					target={reveal?.other ? reveal : null}
					onjump={jump}
					ondelete={remove}
					onexpand={expand}
				/>
			</details>
		{/if}
	</div>
	{#if undo}
		<div role="status" class="rp7-undo">
			{m['pv10.deleted']()}
			<button type="button" class="rp7-link" disabled={controller.busy} onclick={restore}>{m['pv10.undo']()}</button>
		</div>
	{/if}
</div>
{#if selected && dialogEntry}
	<AnnotationDialog
		entry={dialogEntry}
		readonly={selected.readonly}
		editComments={selected.editing}
		{controller}
		{registerGuard}
		ondeleteNote={removeNote}
		onclose={closeDialog}
		onjump={dialogJump}
		ondelete={remove}
	/>
{/if}
