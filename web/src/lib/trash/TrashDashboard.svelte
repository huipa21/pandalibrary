<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import HeaderMenu from '#lib/shell/HeaderMenu.svelte';
	import { iconControlClass, controlIconClass } from '#lib/catalog/filter-styles.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { ApiError } from '#lib/api/client.js';
	import { notifyBooksChanged } from '#lib/catalog/events.js';
	import { notifyWordbooksChanged } from '#lib/wordbooks/api.js';
	import { listAllAdminLibraries } from '#lib/admin/api.js';
	import { getSessionViewer } from '#lib/shelves/api.js';
	import { isAdministrator } from '#lib/shelves/form.js';
	import { inputClass, linkClass, primaryButton, secondaryButton, warningBox } from '#lib/admin/ui.js';
	import type { Library } from '#lib/catalog/types.js';
	import DialogShell from '#lib/ui/DialogShell.svelte';
	import { TrashState } from './TrashState.svelte.js';
	import { formatDisplayDate, formatDisplayTime } from '#lib/display/preferences.svelte.js';
	import BookCover from '#lib/bookview/BookCover.svelte';
	import { renderNoteMarkdown } from '#lib/reader/markdown.js';
	import AnnotationImage from '#lib/reader/AnnotationImage.svelte';
	import { trashKey, libraryChoiceRequired, type TrashAction, type TrashItem, type TrashLibraryDecision, type TrashReference, type TrashType } from './api.js';

	const trash = new TrashState();
	let draft = $state('');
	let lastAction = $state<{ action: TrashAction; items: TrashReference[]; library?: TrashLibraryDecision } | null>(null);
	let decisionOpen = $state(false);
	let decisionItems = $state<TrashReference[]>([]);
	let decisionAction = $state<'restore' | 'keep'>('restore');
	let choiceRequired = $state(false);
	let destinations = $state<Library[]>([]);
	let destination = $state('');
	let loadingDestinations = $state(false);
	let destinationError = $state(false);
	/** The libraries branch of Trash is admin-only, so readers never see its group, summary row or filter. */
	let isAdmin = $state(false);
	let decisionLoads = 0;
	const disabled = $derived(trash.loading || trash.busy);
	const hasSelection = $derived(trash.selectedItems.length > 0);
	const reviewRestoreConflict = $derived(lastAction?.action === 'restore' && trash.actionError instanceof ApiError
		&& trash.actionError.status === 409 && trash.actionError.problem?.detail === 'a review already exists for this book and user');
	const actionErrorMessage = $derived(reviewRestoreConflict ? m['trash.review_restore_conflict']() : m['trash.action_error']());
	const labels: Record<TrashType, () => string> = {
		library: m['trash.library'],
		book: m['trash.book'],
		format: m['trash.format'],
		wordbook: m['trash.wordbook'],
		word: m['trash.word'],
		phrase: m['trash.phrase'],
		sentence: m['trash.sentence'],
		passage: m['trash.passage'],
		highlight: m['trash.highlight'],
		underline: m['trash.underline'],
		strikeout: m['trash.strikeout'],
		note: m['trash.note'],
		review: m['trash.review']
	};
	const filterGroups = $derived.by(() => {
		const groups: { id: string; label: () => string; types: TrashType[] }[] = [
			{ id: 'libraries', label: m['trash.group.libraries'], types: ['library'] },
			{ id: 'books', label: m['trash.group.books'], types: ['book', 'format'] },
			{ id: 'wordbooks', label: m['trash.group.wordbooks'], types: ['wordbook', 'word', 'phrase', 'sentence', 'passage'] },
			{ id: 'highlights', label: m['trash.group.highlights'], types: ['highlight', 'underline', 'strikeout'] },
			{ id: 'notes', label: m['trash.group.notes'], types: ['note', 'review'] }
		];
		return isAdmin ? groups : groups.filter((group) => group.id !== 'libraries');
	});
	const entryTypes: readonly TrashType[] = ['word', 'phrase', 'sentence', 'passage'];
	const filterLabel = $derived(trash.filters.length
		? m['trash.filter_count']({ count: trash.filters.length })
		: m['trash.filter']());
	const groups = $derived.by(() => {
		const grouped = new Map<string, typeof trash.items>();
		for (const item of trash.items) {
			const month = formatDisplayDate(item.deletedAt, { date: { kind: 'custom', pattern: 'yyyy-MM' } });
			grouped.set(month, [...(grouped.get(month) ?? []), item]);
		}
		return [...grouped].sort(([a], [b]) => b.localeCompare(a));
	});

	onMount(() => {
		void trash.load();
		// Fails closed: only a confirmed administrator sees the group the server keeps it behind.
		void getSessionViewer().then((viewer) => { isAdmin = isAdministrator(viewer); }, () => { isAdmin = false; });
	});
	onDestroy(() => trash.dispose());

	function search(event?: SubmitEvent) {
		event?.preventDefault();
		void trash.load(draft);
	}

	function changeFilters(change: () => void) {
		change();
	}

	function groupCount(group: { types: TrashType[] }): number {
		return trash.items.filter((item) => group.types.includes(item.type)).length;
	}

	function restoreConfirmation(items: readonly TrashReference[]): string {
		if (items.length !== 1) return m['trash.confirm_restore_many']({ count: items.length });
		const item: TrashItem | undefined = trash.items.find((candidate) => trashKey(candidate) === trashKey(items[0]));
		if (!item) return m['trash.confirm_restore_item']({ title: items[0].id });
		const target = item.restoreTo || m['trash.original_location']();
		if (item.type === 'book') return m['trash.confirm_restore_book']({ title: item.title, target });
		if (item.type === 'format') return m['trash.confirm_restore_file']({ name: item.title, target });
		// The backend sends no restore target for entries, so the owning wordbook's cover title names it.
		const entryTarget = item.restoreTo || (item.cover?.kind === 'wordbook' ? item.cover.title : undefined);
		if (entryTypes.includes(item.type) && entryTarget) {
			return m['trash.confirm_restore_entry']({ title: item.title, target: entryTarget });
		}
		return m['trash.confirm_restore_item']({ title: item.title });
	}

	async function act(action: TrashAction, items: readonly TrashReference[], library?: TrashLibraryDecision) {
		if (!items.length || disabled) return;
		const targets = items.map(({ id, type }) => ({ id, type }));
		if (action === 'restore' && !library && trash.needsLibraryDecision(targets)) {
			await openLibraryDecision(targets);
			return;
		}
		if (action === 'delete' && !await confirmAction(m['trash.confirm_delete']({ count: targets.length }))) return;
		if (action === 'restore' && !await confirmAction(restoreConfirmation(targets))) return;
		await perform(action, targets, library);
	}

	async function perform(action: TrashAction, targets: TrashReference[], library?: TrashLibraryDecision) {
		lastAction = { action, items: targets, library };
		choiceRequired = false;
		if (await trash.act(action, targets, library)) {
			if (targets.some((item) => item.type === 'library')) {
				window.dispatchEvent(new CustomEvent('pandalibrary-libraries-changed'));
			}
			if (targets.some((item) => item.type === 'book' || item.type === 'format' || item.type === 'library')) notifyBooksChanged();
			if (targets.some((item) => item.type === 'wordbook' || item.type === 'word' || item.type === 'phrase'
				|| item.type === 'sentence' || item.type === 'passage')) notifyWordbooksChanged();
			pushToast({
				kind: 'success',
				message: action === 'restore' ? m['trash.restored']({ count: targets.length }) : m['trash.deleted']({ count: targets.length })
			});
			return;
		}
		if (action === 'restore' && libraryChoiceRequired(trash.actionError)) {
			// The listing went stale: the server needs the decision, so ask again from local state.
			trash.actionError = null;
			// The reload keeps the reader's selection, so cancelling the dialog leaves the rows picked.
			await trash.reload();
			await openLibraryDecision(targets);
			choiceRequired = true;
		}
	}

	/** Loads the live libraries a book can move to before the decision dialog opens. */
	async function openLibraryDecision(items: readonly TrashReference[]) {
		const load = ++decisionLoads;
		decisionItems = items.map(({ id, type }) => ({ id, type }));
		decisionAction = 'restore';
		destination = '';
		destinations = [];
		destinationError = false;
		choiceRequired = false;
		decisionOpen = true;
		loadingDestinations = true;
		try {
			const libraries = await listAllAdminLibraries();
			if (load === decisionLoads) destinations = libraries;
		} catch {
			if (load === decisionLoads) destinationError = true;
		} finally {
			if (load === decisionLoads) loadingDestinations = false;
		}
	}

	function closeLibraryDecision() {
		if (disabled) return;
		decisionLoads++;
		decisionOpen = false;
		loadingDestinations = false;
	}

	async function confirmLibraryDecision(event: SubmitEvent) {
		event.preventDefault();
		if (disabled || loadingDestinations) return;
		if (decisionAction === 'keep' && !destinations.some((library) => String(library.id) === destination)) return;
		const library: TrashLibraryDecision = decisionAction === 'restore'
			? { action: 'restore' }
			: { action: 'keep', id: Number(destination) };
		const items = decisionItems;
		closeLibraryDecision();
		await perform('restore', items, library);
	}

	function retryLastAction() {
		if (lastAction) void act(lastAction.action, lastAction.items, lastAction.library);
	}

	function monthLabel(value: string): string {
		if (!/^\d{4}-\d{2}$/.test(value)) return value;
		return formatDisplayDate(`${value}-01`, { date: { kind: 'custom', pattern: 'mmmm yyyy' } });
	}
</script>

<svelte:head>
	<title>{m['trash.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="trash-layout" aria-labelledby="trash-heading">
	<section class="trash-container card">
		<header class="trash-toolbar">
			<h1 id="trash-heading" class="sr-only">{m['trash.title']()}</h1>
			<form class="trash-tools" role="search" aria-label={m['trash.search']()} onsubmit={search}>
				<input class="trash-select-all" type="checkbox" aria-label={m['trash.select_all']()} title={m['trash.select_all']()}
					checked={trash.allSelected} indeterminate={hasSelection && !trash.allSelected}
					{disabled} onchange={() => trash.toggleAll()} />
				<SearchField
					id="trash-search" name="search" label={m['trash.search']()} placeholder={m['trash.search']()}
					class="min-w-40 flex-1" bind:value={draft} {disabled}
				onclear={() => { draft = ''; search(); }}
				/>
				<HeaderMenu menuId="trash-filter-menu" popup="dialog" label={m['trash.filter']()}>
					{#snippet trigger({ expanded, controls, popup, toggle, onkeydown })}
						<button type="button" class="{iconControlClass} trash-filter-trigger" aria-label={filterLabel} title={filterLabel}
							aria-haspopup={popup} aria-expanded={expanded} aria-controls={controls} {disabled}
							onclick={toggle} onkeydown={onkeydown}>
							<Icon name="sliders" class={controlIconClass} />
							{#if trash.filters.length}<span class="filter-count" aria-hidden="true">{trash.filters.length}</span>{/if}
						</button>
					{/snippet}
					{#snippet children()}
						<div class="trash-filters">
							<div class="trash-filter-heading">
								<p>{m['trash.filter']()}</p>
								<button type="button" class="trash-filter-reset" disabled={trash.busy} onclick={() => changeFilters(() => trash.clearFilters())}>
									{m['trash.all']()}
								</button>
							</div>
							{#each filterGroups as group (group.id)}
								<section class="trash-filter-group" aria-label={group.label()}>
									<div class="trash-filter-option parent">
										<input type="checkbox" id={`trash-filter-group-${group.id}`}
											checked={trash.allFiltersSelected(group.types)}
											indeterminate={trash.someFiltersSelected(group.types) && !trash.allFiltersSelected(group.types)}
											disabled={trash.busy} onchange={() => changeFilters(() => trash.toggleFilterGroup(group.types))} />
										<label for={`trash-filter-group-${group.id}`}>{group.label()}</label>
									</div>
									<ul>
										{#each group.types as type (type)}
											<li class="trash-filter-option">
												<input type="checkbox" id={`trash-filter-${type}`} checked={trash.hasFilter(type)}
													disabled={trash.busy} onchange={() => changeFilters(() => trash.toggleFilter(type))} />
												<label for={`trash-filter-${type}`}>{labels[type]()}</label>
											</li>
										{/each}
									</ul>
								</section>
							{/each}
						</div>
					{/snippet}
				</HeaderMenu>
			</form>
			<div class="trash-actions">
				<span class="selection-count">{#if hasSelection}{m['trash.selected']({ count: trash.selectedItems.length })}{/if}</span>
				<button type="button" class={iconControlClass} aria-label={m['trash.clear_selection']()} title={m['trash.clear_selection']()}
					disabled={disabled || !hasSelection} onclick={() => trash.selected = []}><Icon name="x" class={controlIconClass} /></button>
				<button type="button" class={iconControlClass} aria-label={m['trash.restore_selected']()} title={m['trash.restore_selected']()}
					disabled={disabled || !hasSelection} onclick={() => act('restore', trash.selectedItems)}><Icon name="undo" class={controlIconClass} /></button>
				<button type="button" class="{iconControlClass} danger" aria-label={m['trash.delete_selected']()} title={m['trash.delete_selected']()}
					disabled={disabled || !hasSelection} onclick={() => act('delete', trash.selectedItems)}><Icon name="trash" class={controlIconClass} /></button>
			</div>
		</header>

		<div class="trash-content" aria-busy={disabled}>
			{#if trash.actionError}
				{#if requestErrorKind(trash.actionError) === 'unauthorized'}
					<AppMessage kind="error" class="my-4">
						<p class="min-w-0 flex-1">{actionErrorMessage}</p>
						<a class={linkClass} href="/login">{m['stats.sign_in']()}</a>
					</AppMessage>
				{:else}
					<AppMessage kind="error" class="my-4" message={actionErrorMessage}
						action={lastAction ? { label: m['trash.retry'](), onclick: retryLastAction } : undefined} />
				{/if}
			{/if}
			{#if trash.busy}<p class="status" role="status">{m['trash.working']()}</p>{/if}
			{#if trash.error}
				{#if requestErrorKind(trash.error) === 'unauthorized'}
					<AppMessage kind="error" class="my-4">
						<p class="min-w-0 flex-1">{m['trash.load_error']()}</p>
						<a class={linkClass} href="/login">{m['stats.sign_in']()}</a>
					</AppMessage>
				{:else}
					<AppMessage kind="error" inline class="my-4" message={m['trash.load_error']()}
						action={{ label: m['trash.retry'](), onclick: () => trash.load() }} />
				{/if}
			{:else if trash.loading}
				<p use:showLoadingAfterDelay class="status" role="status">{m['trash.loading']()}</p>
			{:else if trash.items.length === 0}
				<p class="status" role="status">{trash.filtered ? m['trash.no_results']() : m['trash.empty']()}</p>
			{:else}
				{#each groups as [month, items] (month)}
					<section class="trash-month" aria-labelledby={`trash-month-${month}`}>
						<h2 id={`trash-month-${month}`}>{monthLabel(month)}</h2>
						<ul>
							{#each items as item (trashKey(item))}
								<li class="trash-row" class:has-selection={hasSelection} class:selected={trash.has(item)} data-testid="trash-row">
									<input class="trash-select" type="checkbox" aria-label={m['trash.select']({ title: item.title })} checked={trash.has(item)}
										{disabled} onchange={() => trash.toggle(item)} />
									<div class="item-meta">
										<time class="item-date" datetime={item.deletedAt}>{formatDisplayDate(item.deletedAt)}</time>
										<time class="item-time" datetime={item.deletedAt}>{formatDisplayTime(item.deletedAt)}</time>
									</div>
									{#if item.cover}
										<div class="cover-link" aria-hidden="true">
											<BookCover id={item.cover.id} title={item.cover.title} coverUrl={item.cover.url ?? null}
												coverColor={item.cover.color} centeredTitle={item.cover.kind === 'wordbook'} size="xs" />
										</div>
									{/if}
									<div class="item-title">
										<p class="item-name">{item.title}</p>
										{#if item.type === 'note' && item.assetSha256}
											<div class="note-image">
												<AnnotationImage sha256={item.assetSha256} alt={m['reader.note.image']()} class="max-h-32 w-auto max-w-full rounded border border-slate-200" />
											</div>
										{/if}
										{#if item.type === 'note' && item.body}<div class="note-body reader-markdown">{@html renderNoteMarkdown(item.body)}</div>{/if}
										{#if item.subtitle}<p class="subtitle">{item.subtitle}</p>{/if}
										{#if item.restoreTo && item.restoreTo !== item.subtitle}
											<p class="restore-to">{m['trash.restore_to']({ target: item.restoreTo })}</p>
										{/if}
									</div>
									<span class="type-badge">{labels[item.type]()}</span>
								</li>
							{/each}
						</ul>
					</section>
				{/each}
			{/if}
		</div>
	</section>
	<aside class="trash-summary card" aria-labelledby="trash-summary-heading">
		<h2 id="trash-summary-heading">{m['trash.summary']()}</h2>
		<p class="muted">{m['trash.help']()}</p>
		{#if !trash.loading && !trash.error}
			<p>{m['trash.results']({ count: trash.items.length })}</p>
			<dl>
				{#each filterGroups as group (group.id)}
					<div><dt>{group.label()}</dt><dd>{groupCount(group)}</dd></div>
				{/each}
			</dl>
		{/if}
	</aside>
</section>

<DialogShell open={decisionOpen} id="trash-library-decision" title={m['trash.library_decision_title']()} onclose={closeLibraryDecision}
	initialFocus="#trash-library-decision-restore">
	<p class="mt-4 text-sm">{m['trash.library_decision_help']()}</p>
	{#if choiceRequired}<p class={`mt-4 ${warningBox}`} role="alert">{m['trash.library_choice_required']()}</p>{/if}
	<form class="mt-4 space-y-4" onsubmit={confirmLibraryDecision}>
		<fieldset class="grid gap-3" disabled={disabled}>
			<legend class="sr-only">{m['trash.library_decision_title']()}</legend>
			<label class="flex items-start gap-2 text-sm font-medium" for="trash-library-decision-restore">
				<input id="trash-library-decision-restore" type="radio" name="trash-library-decision" value="restore" bind:group={decisionAction} />
				<span>{m['trash.library_decision_restore']()}</span>
			</label>
			<label class="flex items-start gap-2 text-sm font-medium" for="trash-library-decision-keep">
				<input id="trash-library-decision-keep" type="radio" name="trash-library-decision" value="keep" bind:group={decisionAction} />
				<span>{m['trash.library_decision_keep']()}</span>
			</label>
		</fieldset>
		{#if decisionAction === 'keep'}
			{#if loadingDestinations}
				<p use:showLoadingAfterDelay role="status">{m['catalog.loading']()}</p>
			{:else if destinationError}
				<AppMessage kind="error" inline message={m['trash.library_destination_error']()} />
			{:else if destinations.length === 0}
				<p class={warningBox} role="alert">{m['trash.library_destination_empty']()}</p>
			{:else}
				<label class="grid gap-1 text-sm font-medium" for="trash-library-destination">
					<span>{m['trash.library_destination']()}</span>
					<select id="trash-library-destination" class={inputClass} bind:value={destination} required disabled={disabled}>
						<option value="">{m['trash.library_destination_placeholder']()}</option>
						{#each destinations as target (target.id)}<option value={String(target.id)}>{target.name}</option>{/each}
					</select>
				</label>
			{/if}
		{/if}
		<div class="flex justify-end gap-3">
			<button type="button" class={secondaryButton} disabled={disabled} onclick={closeLibraryDecision}>{m['admin.cancel']()}</button>
			<button type="submit" class={primaryButton}
				disabled={disabled || (decisionAction === 'keep' && (loadingDestinations || destinationError || !destination))}>
				{m['trash.library_confirm']()}
			</button>
		</div>
	</form>
</DialogShell>

<style>
	.trash-layout { display: grid; grid-template-columns: minmax(0, 1fr) 20rem; gap: 1.25rem; align-items: start; color: var(--shell-text); }
	.trash-container { min-width: 0; overflow: hidden; }
	.trash-toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: .75rem; padding: .75rem 1rem; border-bottom: 1px solid var(--shell-border); }
	.trash-summary h2 { font-size: .85rem; font-weight: 700; }
	.trash-tools { display: flex; flex: 1; flex-wrap: wrap; min-width: 0; align-items: center; gap: .75rem; }
	.trash-actions { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
	.selection-count { flex: none; width: 6.5rem; font-size: .75rem; font-variant-numeric: tabular-nums; text-align: right; white-space: nowrap; overflow: hidden; }
	.trash-select-all { flex-shrink: 0; margin-inline-start: -.35rem; }
	.trash-filter-trigger { position: relative; }
	.filter-count { position: absolute; top: -.3rem; right: -.3rem; min-width: 1rem; padding: 0 .2rem; border-radius: 999px; background: var(--shell-active); color: var(--shell-surface); font-size: .6rem; line-height: 1rem; text-align: center; }
	.trash-filters { display: grid; gap: .5rem; font-size: .8rem; }
	.trash-filter-heading { display: flex; align-items: center; justify-content: space-between; gap: .5rem; padding: 0 .35rem .4rem; border-bottom: 1px solid var(--shell-border); font-weight: 700; }
	.trash-filter-reset { font-size: .7rem; color: var(--shell-muted); }
	.trash-filter-reset:hover, .trash-filter-reset:focus-visible { color: var(--shell-text); }
	.trash-filter-group ul { margin: .15rem 0 .35rem; padding: 0; list-style: none; }
	.trash-filter-option { display: flex; align-items: center; gap: .5rem; padding: .25rem .35rem; border-radius: .35rem; }
	.trash-filter-option:hover { background: var(--shell-hover); }
	.trash-filter-option.parent { font-weight: 600; }
	.trash-filter-group ul .trash-filter-option { padding-left: 1.35rem; font-weight: 400; }
	.trash-filter-option label { flex: 1; cursor: pointer; }
	input[type="checkbox"] { width: 1rem; height: 1rem; accent-color: var(--shell-active); flex-shrink: 0; }
	input:focus-visible, button:focus-visible, label:focus-visible { outline: 2px solid var(--shell-active); outline-offset: 3px; }
	.trash-content { padding: 0 1rem; }
	/* Two-column layout: pin the toolbar and summary, scroll only the entry list. */
	@media (min-width: 60rem) {
		.trash-layout { height: calc(100dvh - var(--shell-content-top) - var(--shell-gap) - 3.75rem); min-height: 20rem; align-items: stretch; }
		.trash-container { display: flex; flex-direction: column; max-height: 100%; }
		.trash-toolbar { flex: none; }
		.trash-content { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; scrollbar-gutter: stable; }
		.trash-summary { align-self: start; max-height: 100%; overflow-y: auto; overscroll-behavior: contain; scrollbar-gutter: stable; }
	}
	.trash-month { margin-bottom: 1.5rem; }
	.trash-month h2 { padding: .75rem 0; font-size: .75rem; font-weight: 700; text-transform: uppercase; letter-spacing: .08em; border-bottom: 1px solid var(--shell-border); }
	.trash-row { display: grid; grid-template-columns: 1rem max-content max-content minmax(0, 1fr) auto; grid-template-areas: "select meta cover title tag"; gap: .8rem; align-items: center; padding: .85rem .65rem; border-bottom: 1px solid var(--shell-border); }
	.trash-row:hover, .trash-row.selected { background: var(--shell-hover); }
	.trash-select { grid-area: select; opacity: 0; transition: opacity 150ms ease-out; }
	.trash-row:hover .trash-select, .trash-row:focus-within .trash-select, .trash-row.has-selection .trash-select { opacity: 1; }
	@media (hover: none) { .trash-select { opacity: 1; } }
	.item-meta { grid-area: meta; display: flex; flex-direction: column; font-size: .7rem; color: var(--shell-muted); font-variant-numeric: tabular-nums; }
	.item-title { grid-area: title; min-width: 0; display: flex; flex-direction: column; gap: .15rem; }
	.cover-link { grid-area: cover; display: block; width: 2.25rem; }
	.item-name { display: flex; align-items: center; gap: .4rem; min-width: 0; font-size: .85rem; font-weight: 600; overflow-wrap: anywhere; }
	.subtitle, .restore-to { font-size: .7rem; font-weight: 400; color: var(--shell-muted); overflow-wrap: anywhere; }
	/* Comment body of a note, clamped to three lines. `max-height` keeps the row compact where the
	   line clamp is unsupported, and `min-width: 0` keeps the `title` grid area from widening. */
	.note-image { margin-bottom: .25rem; }
	.note-body { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; line-clamp: 3; min-width: 0; max-height: 4.5em; overflow: hidden; font-size: .7rem; font-weight: 400; line-height: 1.5; color: var(--shell-muted); overflow-wrap: anywhere; }
	.type-badge { grid-area: tag; align-self: start; justify-self: end; font-size: .65rem; border: 1px solid var(--shell-border); border-radius: 999px; padding: 0 .4rem; white-space: nowrap; }
	.danger { color: var(--shell-danger, #b91c1c); }
	.muted { color: var(--shell-muted); }
	.status { padding: 1.25rem; text-align: center; font-size: .85rem; }
	.trash-summary { padding: 1rem; font-size: .85rem; }
	.trash-summary p { margin-top: .75rem; }
	dl { margin-top: .75rem; border-top: 1px solid var(--shell-border); }
	dl div { display: flex; justify-content: space-between; gap: 1rem; padding: .45rem 0; border-bottom: 1px solid var(--shell-border); }
	dt { color: var(--shell-muted); }
	dd { font-variant-numeric: tabular-nums; }
	@media (max-width: 75rem) { .trash-layout { grid-template-columns: minmax(0, 1fr) 19rem; } }
	@media (max-width: 60rem) { .trash-layout { height: auto; grid-template-columns: minmax(0, 1fr); } .trash-summary { width: 100%; max-width: 36rem; } }
	@media (max-width: 30rem) {
		.trash-toolbar { padding: .75rem; }
		.trash-select-all { margin-inline-start: -.5rem; }
		.trash-content { padding: 0 .75rem; }
		.trash-row { grid-template-columns: 1rem max-content max-content minmax(0, 1fr); grid-template-areas: "select meta cover tag" "select title title title"; gap: .35rem .6rem; padding: .75rem .25rem; }
	}
</style>
