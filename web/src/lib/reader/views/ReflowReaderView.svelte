<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction, checkDraftGuards } from '#lib/shell/confirmation.js';
	import { onMount, tick, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { annotationForReader, canonicalColor, highlightColor, HIGHLIGHT_COLORS, noteBackground, noteColor, type HighlightColor, type NoteColor } from '#lib/reader/annotations.js';
	import { bookmarkForPosition } from '#lib/reader/bookmarks.js';
	import { renderNoteMarkdown } from '#lib/reader/markdown.js';
	import { bookmarkExcerpt } from '#lib/reader/foliate-bookmarks.js';
	import StickyNote from '#lib/reader/StickyNote.svelte';
	import { noteFrame } from '#lib/reader/note-frame.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import VirtualList from '#lib/reader/pdf/sidebar/annotations/VirtualList.svelte';
	import { buildAnnotationList, filterEntries, isMarkEntry, type AnnotationEntry } from '#lib/reader/pdf/sidebar/annotations/annotations-list.js';
	import { VIRTUAL_THRESHOLD } from '#lib/reader/pdf/sidebar/annotations/virtual-window.js';
	import '#lib/reader/pdf/sidebar/annotations/annotations.css';
	import SearchPanel from '#lib/reader/SearchPanel.svelte';
	import ReflowSelectionToolbar from './ReflowSelectionToolbar.svelte';
	import FormatMenu from '#lib/reader/toolbar/FormatMenu.svelte';
	import ZoomMenu from '#lib/reader/toolbar/ZoomMenu.svelte';
	import LayoutMenu from '#lib/reader/toolbar/LayoutMenu.svelte';
	import { reflowLayout, reflowZoom, stepReflowZoom } from '#lib/reader/reflow-display.js';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';
	import RotateMenu from '#lib/reader/toolbar/RotateMenu.svelte';
	import InsertMenu, { type InsertType } from '#lib/reader/toolbar/InsertMenu.svelte';
	import ReflowInsertLayer from './ReflowInsertLayer.svelte';
	import ReaderFrame from '#lib/reader/frame/ReaderFrame.svelte';
	import ReaderNotifications from '#lib/reader/frame/ReaderNotifications.svelte';
	import ReaderCloseButton from '#lib/reader/frame/ReaderCloseButton.svelte';
	import ReaderStatusDot from '#lib/reader/frame/ReaderStatusDot.svelte';
	import ReaderModeButton from '#lib/reader/frame/ReaderModeButton.svelte';
	import { readReaderMode, storeReaderMode } from '#lib/reader/frame/reader-mode.js';
	import ReaderSidebar from '#lib/reader/frame/ReaderSidebar.svelte';
	import ReaderToolbar from '#lib/reader/toolbar/ReaderToolbar.svelte';
	import ProgressLabel from '#lib/reader/toolbar/ProgressLabel.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import { readerChrome } from '#lib/shell/reader-chrome.js';
	import { FoliateReader } from '#lib/reader/foliate.js';
	import type { FoliateTocItem } from 'foliate-js/view.js';
	import { createSidebarState, PANEL_WIDTH, RAIL_WIDTH, type SidebarTab } from '#lib/reader/pdf/sidebar/sidebar-state.svelte.js';
	import { backgroundFor, withBackground } from '#lib/reader/appearance.js';
	import type { Bookmark, HighlightStyle } from '#lib/reader/types.js';
	import type { ReaderController, NoteDraft, BookmarkDraft } from '#lib/reader/session/reader-controller.svelte.js';
	let { controller }: { controller: ReaderController } = $props();
	let surface = $state<HTMLDivElement>();
	let draft = $state<NoteDraft | null>(null);
	/** Owned by this component's note save/delete/colour writes only, so unrelated controller writes cannot lock the editor. */
	let noteSaving = $state(false);
	let stickyHost = $state<HTMLDivElement>();
	let createdCommentMark = $state<string | null>(null);
	/** Ink a just-opened comment overwrote on a pre-existing mark, put back when that comment is cancelled empty. */
	let createdCommentPrevious = $state<{ id: string; color: string; style?: HighlightStyle } | null>(null);
	let noteTrigger: HTMLElement | null = null;
	let detail = $state<{ id: string; readonly: boolean; trigger: HTMLButtonElement } | null>(null);
	let detailHost = $state<HTMLDivElement>();
	let query = $state('');
	let scrollRoot = $state<HTMLElement>();
	let bookmarkDraft = $state<BookmarkDraft | null>(null);
	let engine = $state<FoliateReader | null>(null);
	let announcement = $state('');
	let insertMode = $state<InsertType | null>(null);
	let insertMenuOpen = $state(false);
	// The wide and compact copies are both mounted, so they must not share one menu flag.
	let compactInsertOpen = $state(false);
	let offline = $state(false);
	let readingMode = $state(false);
	const tabs: readonly SidebarTab[] = untrack(() => controller.format === 'cbz'
		? ['toc', 'annotations', 'bookmarks']
		: ['toc', 'annotations', 'bookmarks', 'search']);
	const sidebar = createSidebarState({ tabs });
	const sidebarInset = $derived(readingMode ? 0 : RAIL_WIDTH + (sidebar.open && sidebar.docked ? PANEL_WIDTH : 0));
	const background = $derived(backgroundFor(controller.settings));
	const progressPercent = $derived(Math.round((controller.location?.fraction ?? 0) * 100));
	const currentBookmarks = $derived.by(() => {
		// Relocation includes sidebar/typography reflows even when the fraction stays unchanged.
		if (!controller.location || !engine) return [];
		return controller.availableBookmarks.filter((bookmark) => engine!.isOnCurrentPage(bookmark.locator));
	});
	const annotationList = $derived(buildAnnotationList({
		highlights: controller.highlights,
		pageAnnotations: [...controller.pageAnnotations, ...controller.otherPageAnnotations],
		fileId: controller.file?.id ?? -1, locatorType: 'cfi'
	}));
	const entries = $derived(filterEntries(annotationList.entries, query));
	const otherEntries = $derived(filterEntries(annotationList.otherFile, query));
	const detailEntry = $derived([...annotationList.entries, ...annotationList.otherFile].find((entry) => entry.id === detail?.id));
	$effect(() => {
		if (detailHost && detail && !draft) detailHost.querySelector('button')?.focus({ preventScroll: true });
	});
	$effect(() => {
		// Cleanup only: a vanished highlight closes the card without saving or reviving it.
		const orphaned = !!draft && !!draft.highlightId &&
			!controller.highlights.some((highlight) => highlight.id === draft?.highlightId);
		if (orphaned) {
			draft = null;
			forgetCreatedCommentMark();
		}
		if (bookmarkDraft?.editing && !controller.bookmarks.some((bookmark) => bookmark.id === bookmarkDraft?.id)) bookmarkDraft = null;
	});
	$effect(() => {
		if (!engine) return;
		return engine.subscribeAnnotation((id) => {
			const highlight = controller.highlights.find((item) => item.id === id && !item.deleted_at);
			if (!highlight?.body_md.trim() || controller.busy) return;
			clearSelection();
			openNote(id);
		});
	});
	onMount(() => {
		readingMode = readReaderMode();
		const connectionChanged = () => { offline = !navigator.onLine; };
		connectionChanged();
		window.addEventListener('online', connectionChanged);
		window.addEventListener('offline', connectionChanged);
		if (!surface) throw new Error('The reader surface is unavailable.');
		readerChrome.set('full');
		controller.setDraftGuard(() => checkDraftGuards([
			canOpenNote,
			() => !bookmarkDraft || bookmarkDraft.label === bookmarkDraft.original || confirmAction(m['ux6.discard_confirm']())
		]));
		let destroyed = false;
		void controller.attach(surface).then((reader) => {
			if (destroyed) return;
			if (!(reader instanceof FoliateReader)) throw new Error('The attached reader does not support reflowable view controls.');
			engine = reader;
		}).catch((error) => {
			console.error('Could not open the reader view', error);
			if (!destroyed) readerChrome.set('default');
		});
		return () => {
			window.removeEventListener('online', connectionChanged);
			window.removeEventListener('offline', connectionChanged);
			destroyed = true;
			controller.setDraftGuard(() => true);
			sidebar.dispose();
			readerChrome.set('default');
		};
	});
	async function goToContents(href: string) {
		try {
			if (!engine) throw new Error('The reader is not ready.');
			clearSelection();
			announcement = '';
			await engine.goToContents(href);
			if (!sidebar.docked) sidebar.collapse();
		} catch (error) {
			console.error('Could not navigate to the book contents destination', error);
			announcement = m['reader.error.render']();
		}
	}
	async function openNote(highlightId: string) {
		const replacedBody = openNoteGuardBody();
		canOpenNote();
		settleCommentCard(replacedBody, highlightId);
		noteTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		// The annotation's own row owns the comment body and its only colour.
		const row = controller.highlights.find((highlight) => highlight.id === highlightId && !highlight.deleted_at);
		const body = row?.body_md ?? '';
		draft = { id: highlightId, highlightId, body, original: body, editing: body.trim() !== '', color: noteColor(row?.color) };
	}
	/** The live textarea value wins, so a guard always saves the text the reader can still see. */
	function openNoteGuardBody(): string {
		return stickyHost?.querySelector('textarea')?.value ?? draft?.body ?? '';
	}

	const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
	async function idle() {
		while (controller.busy) await sleep(25);
	}

	/** Drops both comment-rollback targets; a closed card must never repaint a later row. */
	function forgetCreatedCommentMark(): void {
		createdCommentMark = null;
		createdCommentPrevious = null;
	}

	/**
	 * Leaves the open comment card. An empty card takes back the mark it created and puts back the
	 * ink it overwrote, so no exit path leaves a note-coloured mark without a note. `keep` names the
	 * mark that stays because the card reopens on it.
	 */
	function settleCommentCard(body: string, keep?: string): void {
		const created = createdCommentMark === keep ? null : createdCommentMark;
		const previous = createdCommentPrevious?.id === keep ? null : createdCommentPrevious;
		// Cleared first, so every exit path forgets the rollback targets before the writes below land.
		forgetCreatedCommentMark();
		discardCreatedCommentMark(created, body);
		restoreCommentAppearance(previous, body);
	}

	/** A brand-new comment that saved nothing takes back the highlight the Comment action created. */
	function discardCreatedCommentMark(mark: string | null, body: string): void {
		if (!mark || body.trim()) return;
		const highlight = controller.highlights.find((row) => row.id === mark);
		if (!highlight) return;
		// `removeHighlight` refuses while another write owns the controller, so wait it out like the mark actions.
		void (async () => {
			await idle();
			await controller.removeHighlight(highlight, { confirm: false });
		})();
	}

	/** Closing or navigating auto-saves the comment: typed text is never discarded behind a dialog. */
	function canOpenNote(): boolean {
		const body = openNoteGuardBody();
		if (draft && body.trim() !== draft.original.trim()) {
			controller.flushNoteDraft({ ...draft, body });
			// The queued write took this body, so a repeated flush of unchanged text is a no-op.
			draft.body = body;
			draft.original = body;
		}
		return true;
	}
	function commentOnSelection(highlightId: string, created = true, previous?: { color: string; style?: HighlightStyle }) {
		// Replacing the open card saves typed text first, exactly like every other entry point.
		const replacedBody = openNoteGuardBody();
		canOpenNote();
		settleCommentCard(replacedBody, highlightId);
		noteTrigger = surface ?? null;
		// Only a mark this comment created leaves the page when the card closes empty. A range that
		// already held a mark is recoloured in place, so cancelling restores its earlier ink instead.
		createdCommentMark = created ? highlightId : null;
		createdCommentPrevious = !created && previous ? { id: highlightId, color: previous.color, style: previous.style } : null;
		// Same colour key the toolbar used for the created mark, so both agree from the first paint.
		draft = { id: highlightId, highlightId, body: '', original: '', editing: false, color: noteColor() };
	}
	function toggleReadingMode() {
		readingMode = !readingMode;
		storeReaderMode(readingMode);
		if (!readingMode) return;
		sidebar.collapse();
		insertMode = null;
		clearSelection();
	}
	function clearSelection() {
		engine?.clearSelection();
	}
	function navigate(action: () => unknown) {
		clearSelection();
		return action();
	}
	function rotate(delta: -90 | 90) {
		try {
			if (!engine) throw new Error('The reader is not ready.');
			clearSelection();
			engine.rotate(delta);
		} catch (error) {
			console.error('Could not rotate the reader view', error);
			announcement = m['reader.error.render']();
		}
	}
	async function toggleBookmark() {
		if (!engine || !controller.ready || controller.busy) return;
		const existing = currentBookmarks[0];
		if (existing) {
			await controller.removeBookmark(existing, { confirm: false });
			return;
		}
		const selected = engine.getSelectionBounds() ? controller.selection?.text : null;
		await controller.addBookmark({ label: bookmarkExcerpt(selected || engine.getBookmarkText()) });
	}
	async function jumpBookmark(bookmark: Bookmark) {
		if (await navigate(() => controller.jumpToBookmark(bookmark)) && !sidebar.docked) sidebar.collapse();
	}
	function cancelNote(body: string) {
		if (draft && body.trim() !== draft.original.trim()) controller.flushNoteDraft({ ...draft, body });
		draft = null;
		settleCommentCard(body);
		restoreNoteFocus();
	}
	/** An empty comment that recoloured a pre-existing mark puts that mark's own ink back. */
	function restoreCommentAppearance(previous: { id: string; color: string; style?: HighlightStyle } | null, body: string): void {
		if (!previous || body.trim()) return;
		// `updateMarkAppearance` refuses while another write owns the controller, so wait it out like the mark actions.
		void (async () => {
			await idle();
			await controller.updateMarkAppearance(previous.id, previous.color, previous.style ?? 'highlight');
		})();
	}
	function restoreNoteFocus() {
		void tick().then(() => {
			const target = noteTrigger?.isConnected ? noteTrigger : detailHost?.querySelector('button') ?? surface;
			target?.focus({ preventScroll: true });
		});
	}
	async function changeDraftColor(color: NoteColor) {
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
	async function deleteDraftNote() {
		if (!draft) return;
		const row = controller.highlights.find((item) => item.id === draft?.highlightId);
		if (!row) return;
		noteSaving = true;
		try {
			if (!await controller.removeHighlight(row)) return;
			draft = null;
			forgetCreatedCommentMark();
			restoreNoteFocus();
		} finally {
			noteSaving = false;
		}
	}
	async function saveNote(body: string) {
		if (!draft) return;
		noteSaving = true;
		try {
			if (!await controller.saveNote({ ...draft, body })) return;
			// Keep the editor open and mounted: the committed body becomes the new baseline, so a
			// second save updates this note instead of prompting to discard an already-saved draft.
			draft = { ...draft, body, original: body, editing: true };
			forgetCreatedCommentMark();
		} finally {
			noteSaving = false;
		}
	}
	async function editAnnotation(entry: AnnotationEntry, trigger: HTMLButtonElement, readonly = false) {
		const replacedBody = openNoteGuardBody();
		canOpenNote();
		// The comment card is gone either way, so no rollback target may outlive it.
		settleCommentCard(replacedBody, isMarkEntry(entry) ? entry.row.id : undefined);
		draft = null;
		detail = { id: entry.id, readonly, trigger };
	}
	function closeDetail() {
		const trigger = detail?.trigger;
		detail = null;
		void tick().then(() => { if (trigger?.isConnected) trigger.focus({ preventScroll: true }); });
	}
	async function jumpAnnotation(entry: AnnotationEntry): Promise<boolean> {
		if (!isMarkEntry(entry)) {
			if (entry.row.book_file_id !== controller.file?.id || entry.row.locator.type !== 'cfi' || !engine) return false;
			try {
				await engine.goTo(entry.row.locator);
				if (!sidebar.docked) sidebar.collapse();
				return true;
			} catch {
				announcement = m['ux6.jump_failed']();
				return false;
			}
		}
		if (!controller.file || !controller.format || !annotationForReader(entry.row, controller.file.id, controller.format)) return false;
		await navigate(() => controller.goToHighlight(entry.row));
		if (!sidebar.docked) sidebar.collapse();
		return true;
	}
	async function removeAnnotation(entry: AnnotationEntry): Promise<boolean> {
		if (!isMarkEntry(entry)) return !!await controller.removePageAnnotation(entry.row);
		// Deleting the mark being edited drops its draft instead of auto-saving text into a removed comment.
		if (draft && draft.highlightId === entry.row.id) {
			draft = null;
			forgetCreatedCommentMark();
		} else canOpenNote();
		const removed = !!await controller.removeHighlight(entry.row, { confirm: false });
		if (removed && detail?.id === entry.id) closeDetail();
		return removed;
	}
	/** One annotation, one delete: removing the comment removes its mark group after one confirm. */
	async function removeDetailNote(): Promise<void> {
		const entry = detailEntry;
		if (!entry || !isMarkEntry(entry)) return;
		if (!await controller.removeHighlight(entry.row)) return;
		if (!controller.highlights.some((row) => row.id === entry.row.id && !row.deleted_at)) closeDetail();
	}
	function editBookmark(bookmark: Bookmark) {
		bookmarkDraft = { id: bookmark.id, label: bookmark.label, original: bookmark.label, editing: true };
	}
	async function saveBookmark() {
		if (!bookmarkDraft) return;
		const existing = controller.bookmarks.find((bookmark) => bookmark.id === bookmarkDraft?.id);
		const saved = existing && await controller.updateBookmark(existing, bookmarkDraft);
		if (saved) bookmarkDraft = null;
	}
	function colorLabel(color: HighlightColor): string {
		switch (color) {
			case 'yellow': return m['reader.annotations.yellow']();
			case 'green': return m['reader.annotations.green']();
			case 'blue': return m['reader.annotations.blue']();
			case 'pink': return m['reader.annotations.pink']();
			case 'orange': return m['reader.annotations.orange']();
			case 'purple': return m['reader.annotations.purple']();
			case 'red': return m['rp3.red']();
			case 'teal': return m['rp3.teal']();
			case 'lime': return m['rp3.lime']();
			case 'gray': return m['rp3.gray']();
			case 'cyan': return m['rp3.cyan']();
			case 'indigo': return m['rp3.indigo']();
			case 'rose': return m['rp3.rose']();
			case 'brown': return m['rp3.brown']();
			case 'slate': return m['rp3.slate']();
			case 'black': return m['rp3.black']();
		}
	}
</script>

{#if controller.book && controller.file && controller.format}
	<ReaderFrame title={controller.book.title}>
		{#snippet toolbar()}
			<ReaderToolbar>
				{#snippet left()}
					<button class="pv4-button" aria-label={m['reader.previous']()} title={m['reader.previous']()} disabled={!controller.ready} onclick={() => navigate(() => controller.turnPage('previous'))}><Icon name="chevron-left" /></button>
					<ProgressLabel fraction={controller.location?.fraction ?? 0}
						page={controller.location?.page} pageCount={controller.location?.pageCount} />
					<button class="pv4-button" aria-label={m['reader.next']()} title={m['reader.next']()} disabled={!controller.ready} onclick={() => navigate(() => controller.turnPage('next'))}><Icon name="chevron-right" /></button>
				{/snippet}
				{#snippet status()}<ReaderStatusDot warning={controller.settingsWarning} onretry={() => controller.retryWrites()} />{/snippet}
				{#snippet centre()}<h1 class="reader-title">{controller.book?.title}</h1>{/snippet}
				{#snippet overflow()}
					<ZoomMenu zoom={reflowZoom(controller.settings, controller.format === 'cbz')}
						scale={controller.location && engine ? engine.zoomScale : 1}
						includeValueInLabel
						presets={false}
						showHint={false}
						disabled={!controller.ready}
						onzoom={(reflowZoom) => controller.applySettings({ reflowZoom })}
						onstep={(step) => controller.applySettings({ reflowZoom: stepReflowZoom(engine?.zoomScale ?? 1, step) })} />
					<LayoutMenu layout={reflowLayout(controller.settings)} disabled={!controller.ready}
						onlayout={(reflowLayout) => controller.applySettings({
							reflowLayout, flow: reflowLayout.endsWith('continuous') ? 'scrolled' : 'paginated'
						})} />
					<FormatMenu typography={controller.format !== 'cbz'}
						label={m['rp2.format']()}
						icon={controller.format === 'cbz' ? 'layout-single' : undefined}
						font={controller.settings.font} size={controller.settings.size} spacing={controller.settings.spacing}
						background={background.id}
						onfont={(font) => controller.applySettings({ font })}
						onsize={(size) => controller.applySettings({ size })}
						onspacing={(spacing) => controller.applySettings({ spacing })}
						onbackground={(id) => controller.applySettings(withBackground(controller.settings, id))} />
					<RotateMenu onrotate={rotate} disabled={!engine} />
				{/snippet}
				{#snippet compact()}
					{#if !readingMode}
						<InsertMenu bind:open={compactInsertOpen} disabled={!controller.ready || controller.busy} {offline}
							onselect={(type) => { insertMode = type; clearSelection(); }} />
						{#if controller.format === 'cbz'}
							<button type="button" role="menuitem" class="pv4-item" aria-label={m['reader.annotations.add_page']()}
								disabled={!controller.ready || controller.busy} onclick={() => void controller.addHighlight(null)}>
								<Icon name="highlighter" />
								<span class="pv4-item-label">{m['reader.annotations.add_page']()}</span>
							</button>
						{/if}
					{/if}
					<ReaderModeButton mode={readingMode} ontoggle={toggleReadingMode} compact />
				{/snippet}
				{#snippet right()}
					{#if !readingMode}
						<span class="pv4-wide">
							<InsertMenu bind:open={insertMenuOpen} disabled={!controller.ready || controller.busy} {offline}
								onselect={(type) => { insertMode = type; clearSelection(); }} />
						</span>
						{#if controller.format === 'cbz'}
							<span class="pv4-wide">
								<button class="pv4-button" aria-label={m['reader.annotations.add_page']()} title={m['reader.annotations.add_page']()}
									disabled={!controller.ready || controller.busy} onclick={() => void controller.addHighlight(null)}>
									<Icon name="highlighter" />
								</button>
							</span>
						{/if}
					{/if}
					<button class="pv4-button" data-testid="reflow-bookmark-toggle"
						aria-label={m['rp8.add_page']()} aria-pressed={currentBookmarks.length > 0}
						title={currentBookmarks.length ? m['rp8.remove_page']() : m['rp8.add_page']()}
						disabled={!controller.ready || controller.busy}
						onpointerdown={(event) => event.preventDefault()} onclick={() => void toggleBookmark()}>
						<Icon name="bookmark" />
					</button>
					<span class="pv4-wide"><ReaderModeButton mode={readingMode} ontoggle={toggleReadingMode} /></span>
					<span class="reader-divider" aria-hidden="true"></span>
					<ReaderCloseButton closing={controller.closing} onclose={() => controller.close()} />
				{/snippet}
			</ReaderToolbar>
		{/snippet}
		<div class="absolute inset-y-0 right-0 flex min-w-0 flex-col" style:left="{sidebarInset}px">
			<!-- svelte-ignore a11y_no_noninteractive_tabindex: the book surface must be keyboard-scrollable -->
			<div bind:this={surface} id="reader-surface" role="region" aria-label={m['reader.surface']()} tabindex="0"
				data-background={background.id} data-tone={background.tone}
				class="min-h-0 flex-1 overflow-hidden focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-emerald-500"></div>
			{#if !readingMode}
				<div class="reader-position flex items-center gap-3 px-4 py-2">
					<label for="reader-position" class="sr-only">{m['reader.position']()}</label>
					<input id="reader-position" class="min-w-0 flex-1 accent-emerald-700" type="range" min="0" max="1000" value={Math.round((controller.location?.fraction ?? 0) * 1000)} aria-valuetext={`${progressPercent}%`} disabled={!controller.ready} onchange={(event) => navigate(() => controller.goToFraction(Number(event.currentTarget.value) / 1000))} />
					<p class="sr-only">{m['reader.keyboard_hint']()}</p>
				</div>
			{/if}
		</div>
		{#if engine && surface && controller.format !== 'cbz'}
			<ReflowSelectionToolbar {engine} {controller} {surface} cancomment={canOpenNote}
				oncomment={commentOnSelection} onerror={(message) => announcement = message} />
		{/if}
		{#if engine && surface}
			<ReflowInsertLayer {engine} {controller} {surface} bind:mode={insertMode} announce={(message) => announcement = message} />
		{/if}
		<ReaderSidebar {sidebar} {tabs} count={annotationList.count} hidden={readingMode}>
			{#snippet children(tab)}
				{#if controller.file && controller.format}
				<div class="reader-panel text-sm" class:reader-annotations-panel={tab === 'annotations'} class:p-4={tab !== 'annotations'}>
				{#if tab === 'search' && controller.format !== 'cbz'}
					{#if engine}
						<SearchPanel {engine} />
					{:else}
						<p use:showLoadingAfterDelay role="status">{m['reader.loading']()}</p>
					{/if}
				{:else if tab === 'toc'}
					{#if !engine}
						<p use:showLoadingAfterDelay role="status">{m['reader.loading']()}</p>
					{:else if engine.contents.length}
						{@render contents(engine.contents)}
					{:else}
						<p class="opacity-75">{m['reader.contents.empty']()}</p>
					{/if}
				{:else if tab === 'annotations'}
		<section aria-labelledby="annotations-heading" class="rp7-tab">
			<h2 id="annotations-heading" class="sr-only">{m['reader.annotations.title']()}</h2>
			<header class="rp7-header">
				<form class="min-w-0 flex-1" role="search" onsubmit={(event) => event.preventDefault()}>
					<SearchField label={m['pv10.search']()} placeholder={m['pv10.search']()} bind:value={query} clear={query.trim() !== ''} onclear={() => query = ''} />
				</form>
				<span class="rp7-count">{m['rp7.count']({ count: annotationList.count })}</span>
			</header>
			<div class="rp7-content" bind:this={scrollRoot}>
			{#if !entries.length && (!query.trim() || !otherEntries.length)}
				<p class="rp7-empty">{query.trim() ? m['rp7.no_match']() : m['rp7.empty']()}</p>
			{/if}
			<VirtualList {entries} {scrollRoot} virtual={entries.length + otherEntries.length > VIRTUAL_THRESHOLD}
				busy={controller.busy} target={null} onjump={jumpAnnotation} onedit={editAnnotation}
				ondelete={removeAnnotation} onexpand={editAnnotation} />
			{#if otherEntries.length}
				<details class="rp7-other">
					<summary>{m['rp7.other_files']()} ({otherEntries.length})</summary>
					<VirtualList entries={otherEntries} {scrollRoot} virtual={entries.length + otherEntries.length > VIRTUAL_THRESHOLD}
						readonly busy={controller.busy} target={null} onjump={jumpAnnotation}
						ondelete={removeAnnotation} onexpand={editAnnotation} />
				</details>
			{/if}
			</div>
		</section>

				{:else if tab === 'bookmarks'}
		<section aria-labelledby="bookmarks-heading" class="space-y-4">
			<div class="flex items-center justify-between">
				<h2 id="bookmarks-heading" class="text-xl font-semibold">{m['ux6.title']()}</h2>
			</div>
			{#if bookmarkDraft}
				<form class="space-y-3 rounded-md border border-slate-300 bg-slate-50 p-4" onsubmit={(event) => { event.preventDefault(); void saveBookmark(); }}>
					<h3 class="font-semibold">{m['ux6.edit_title']()}</h3>
					<label class="space-y-1 text-sm font-medium">
						<span>{m['ux6.label']()}</span>
						<input
							type="text"
							class="block w-full rounded-md border border-slate-300 p-2 focus-visible:outline-2"
							bind:value={bookmarkDraft.label}
							maxlength="512"
							disabled={controller.busy}
						/>
					</label>
					<div class="flex flex-wrap gap-3">
						<button type="submit" class="button-primary rounded-md px-3 py-2 text-sm font-medium" disabled={controller.busy}>{m['ux6.save']()}</button>
						<button type="button" class="rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus-visible:outline-2" disabled={controller.busy} onclick={() => { bookmarkDraft = null; }}>{m['ux6.cancel']()}</button>
					</div>
				</form>
			{/if}

			{#if !controller.bookmarks.length}
				<p class="text-slate-600">{m['ux6.empty']()}</p>
			{:else}
				<ul class="space-y-3">
					{#each controller.bookmarks as bookmark (bookmark.id)}
						<li class="reflow-bookmark" data-bookmark-id={bookmark.id}>
							<button class="reflow-bookmark-jump" data-bookmark-jump
								disabled={controller.busy || !controller.ready || !bookmarkForPosition(bookmark, controller.file.id, controller.format)}
								onclick={() => void jumpBookmark(bookmark)}>
								<span class="reflow-bookmark-meta">
									<time datetime={bookmark.created_at}>{formatDisplayDateTime(bookmark.created_at)}</time>
									<span class="reflow-bookmark-progress">{(Math.round(bookmark.position * 1000) / 10).toFixed(1)}%</span>
								</span>
								<span class="reflow-bookmark-label" data-bookmark-label title={bookmark.label}>{bookmark.label || m['ux6.unnamed']()}</span>
							</button>
							<div class="reflow-bookmark-actions">
								<button class="pv4-button" aria-label={m['ux6.edit']()} title={m['ux6.edit']()} disabled={controller.busy || bookmark.book_file_id === null} onclick={() => editBookmark(bookmark)}><Icon name="pencil" /></button>
								<button class="pv4-button" aria-label={m['ux6.delete']()} title={m['ux6.delete']()} disabled={controller.busy} onclick={() => void controller.removeBookmark(bookmark)}><Icon name="trash" /></button>
							</div>
							{#if !bookmarkForPosition(bookmark, controller.file.id, controller.format)}
								<p class="px-3 pb-2 text-sm text-amber-800">{m['ux6.unavailable']()}</p>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</section>
				{/if}
				</div>
				{/if}
			{/snippet}
		</ReaderSidebar>
		{#if detail && detailEntry && isMarkEntry(detailEntry) && !draft}
			<div bind:this={detailHost} class="reader-annotation-detail" role="dialog" tabindex="-1" aria-label={m['reader.annotations.edit']()}
				onkeydown={(event) => { if (event.key === 'Escape') { event.preventDefault(); closeDetail(); } }}>
				<header class="flex items-center justify-between gap-3">
					<h2>{m['reader.annotations.title']()}</h2>
					<button class="reader-action" aria-label={m['rp7.close']()} onclick={closeDetail}><Icon name="x" /></button>
				</header>
				<blockquote class="rp7-quote">{detailEntry.row.text || m['reader.annotations.page_highlight']()}</blockquote>
				{#if !detail.readonly}
					{#if detailEntry.row.style !== 'strikeout'}
						<label class="block space-y-1">
							<span>{m['reader.annotations.color']()}</span>
							<select class="reader-action" aria-label={m['reader.annotations.color']()} value={highlightColor(canonicalColor(detailEntry.row.color))} disabled={controller.busy}
								onchange={(event) => { if (detailEntry && isMarkEntry(detailEntry)) void controller.updateHighlight(detailEntry.row, { color: event.currentTarget.value }); }}>
								{#if !HIGHLIGHT_COLORS.includes(highlightColor(canonicalColor(detailEntry.row.color)) as HighlightColor)}
									<option value={highlightColor(canonicalColor(detailEntry.row.color))}>{canonicalColor(detailEntry.row.color)}</option>
								{/if}
								{#each HIGHLIGHT_COLORS as color}<option value={color}>{colorLabel(color)}</option>{/each}
							</select>
						</label>
					{/if}
					{#if !detailEntry.row.body_md.trim()}
						<button class="reader-action" disabled={controller.busy} onclick={() => openNote(detailEntry!.id)}>{m['reader.annotations.attach_note']()}</button>
					{/if}
				{/if}
				{#if detailEntry.row.body_md.trim()}
					<div class="rp7-note-card space-y-2" style:--note-bg={noteBackground(detailEntry.row.color)} data-note-id={detailEntry.row.id}>
						<div class="reader-markdown break-words">{@html renderNoteMarkdown(detailEntry.row.body_md)}</div>
						{#if !detail.readonly}
							<div class="flex gap-3">
								<button class="reader-action" disabled={controller.busy} onclick={() => openNote(detailEntry!.id)}>{m['reader.annotations.edit']()}</button>
								<button class="reader-action" disabled={controller.busy} onclick={() => void removeDetailNote()}>{m['reader.annotations.delete']()}</button>
							</div>
						{/if}
					</div>
				{/if}
			</div>
		{/if}
		{#if draft}
			<div class="reader-sticky-popup" bind:this={stickyHost} use:noteFrame={{ mode: 'absolute', key: 'reflow-note' }}>
				{#key draft.id}
					<StickyNote initial={draft.original} editing={draft.editing} color={draft.color} saving={noteSaving} floating onchange={(body) => { if (draft) draft.body = body; }} onsave={saveNote} oncancel={cancelNote} oncolor={(color) => void changeDraftColor(color)} ondelete={draft.editing ? () => void deleteDraftNote() : undefined} />
				{/key}
			</div>
		{/if}
		{#snippet notifications()}
			<ReaderNotifications pendingError={controller.pendingError} errors={[controller.actionError, announcement, controller.wordbookError]}
				message={[controller.savedMessage, controller.wordbookMessage].filter(Boolean).join(' ')} loading={controller.opening} bookHref={`/books/${controller.book!.id}`}
				onretry={() => controller.retryWrites()} />
		{/snippet}
	</ReaderFrame>
{/if}

{#snippet contents(items: FoliateTocItem[])}
	<ul class="space-y-2">
		{#each items as item}
			{@const href = item.href}
			<li>
				{#if href}
					<button class="w-full rounded-md px-2 py-1 text-left hover:bg-black/5 focus-visible:outline-2" onclick={() => goToContents(href)}>{item.label}</button>
				{:else}<span>{item.label}</span>{/if}
				{#if item.subitems?.length}<div class="mt-2 border-l border-[var(--shell-border)] pl-3">{@render contents(item.subitems)}</div>{/if}
			</li>
		{/each}
	</ul>
{/snippet}
<style>
	.reader-title { margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; font-weight: 400; }
	.reader-divider { width: 1px; height: 20px; margin: 0 2px; background: var(--shell-border, #94a3b8); flex: none; }
	.reader-position { background: var(--pv-chrome); color: var(--shell-text); }
	.reader-action { border: 1px solid var(--shell-border); border-radius: 6px; padding: 6px 10px; }
	.reader-action:disabled { opacity: .5; }
	.reflow-bookmark { position: relative; border: 1px solid var(--shell-border); border-radius: 6px; background: var(--shell-surface); }
	.reflow-bookmark-jump { display: block; width: 100%; min-width: 0; padding: 10px 12px; text-align: left; border-radius: 6px; }
	.reflow-bookmark-jump:hover:not(:disabled) { background: color-mix(in srgb, var(--shell-text) 5%, transparent); }
	.reflow-bookmark-jump:focus-visible { outline: 2px solid var(--shell-accent, #059669); outline-offset: -2px; }
	.reflow-bookmark-jump:disabled { opacity: .6; }
	.reflow-bookmark-meta { display: flex; align-items: center; gap: 6px; min-height: 32px; padding-right: 64px; color: var(--shell-muted); font-size: 11px; }
	.reflow-bookmark-meta time { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
	.reflow-bookmark-progress { margin-left: auto; flex: none; }
	.reflow-bookmark-label { display: block; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
	.reflow-bookmark-actions { position: absolute; top: 10px; right: 8px; display: flex; }
	.reflow-bookmark-actions .pv4-button { width: 30px; height: 32px; }
	:global(.pv4-button[aria-pressed='true'][data-testid='reflow-bookmark-toggle']) { background: color-mix(in srgb, var(--shell-accent, #059669) 15%, transparent); color: var(--shell-accent, #059669); }
	.reader-panel :global(.bg-white), .reader-panel :global(.bg-slate-50) { background: var(--shell-surface); color: var(--shell-text); }
	.reader-panel :global(.text-slate-600) { color: var(--shell-muted); }
	.reader-panel :global(select), .reader-panel :global(input) { background: var(--shell-surface); color: var(--shell-text); }
	.reader-annotations-panel { display: flex; flex-direction: column; height: 100%; min-height: 0; }
	.reader-sticky-popup { position: absolute; z-index: 30; box-sizing: border-box; }
	.reader-annotation-detail { position: absolute; z-index: 30; top: 16px; right: 16px; max-width: calc(100% - 32px); }
	.reader-annotation-detail { width: 360px; max-height: calc(100% - 32px); overflow: auto; padding: 16px; border: 1px solid var(--shell-border); border-radius: 8px; background: var(--shell-surface); color: var(--shell-text); box-shadow: 0 8px 24px #0003; }
	.reader-annotation-detail > :global(*) + :global(*) { margin-top: 12px; }
</style>
