<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import { getPdfReaderContext } from '../../context.js';
	import {
		buildAnnotationList, filterEntries, followEntry, isMarkEntry, type AnnotationEntry
	} from './annotations-list.js';
	import { VIRTUAL_THRESHOLD } from './virtual-window.js';
	import VirtualList from './VirtualList.svelte';
	import './annotations.css';

	const ctx = getPdfReaderContext();
	const controller = ctx.controller;
	let scrollRoot = $state<HTMLElement>();
	let query = $state('');
	let reveal = $state<{ id: string; seq: number } | null>(null);
	let followSeq = $state(0);
	let undo = $state<Parameters<typeof controller.restoreDeletedAnnotation>[0] | null>(null);
	let undoTimer: ReturnType<typeof setTimeout> | undefined;
	let jumpVersion = 0;
	let handledReveal = 0;
	let followPage = -1;

	const list = $derived(buildAnnotationList({
		highlights: controller.highlights,
		pageAnnotations: controller.pageAnnotations,
		fileId: controller.file?.id ?? -1
	}));
	const entries = $derived(filterEntries(list.entries, query));
	const virtual = $derived(entries.length > VIRTUAL_THRESHOLD);
	const selectedId = $derived(controller.activeAnnotation?.id ?? null);

	onMount(() => () => {
		jumpVersion += 1;
		clearTimeout(undoTimer);
	});

	/** Follows the reading position while this tab is open; a closed sidebar keeps the last selection. */
	$effect(() => {
		if (!ctx.sidebar.open || ctx.sidebar.tab !== 'annotations') return;
		const page = ctx.view.page;
		const next = followEntry(list.entries, page, ctx.view.offset, controller.activeAnnotation);
		if (next?.id !== controller.activeAnnotation?.id) controller.setActiveAnnotation(next);
		if (page !== followPage) {
			followPage = page;
			followSeq += 1;
		}
	});

	$effect(() => {
		const target = ctx.sidebar.target;
		if (!target || target.seq === handledReveal || !ctx.sidebar.open || ctx.sidebar.tab !== 'annotations') return;
		const matches = (entry: AnnotationEntry) => target.kind === 'insert'
			? !isMarkEntry(entry) && entry.id === target.id
			: (target.kind === 'mark' || target.kind === 'note') && isMarkEntry(entry) && entry.id === target.id;
		const found = list.entries.find(matches);
		if (!found) return;
		handledReveal = target.seq;
		if (!filterEntries([found], query).length) query = '';
		controller.setActiveAnnotation({ id: found.id, kind: isMarkEntry(found) ? 'mark' : 'insert' });
		reveal = { id: found.id, seq: target.seq };
	});

	async function jump(entry: AnnotationEntry): Promise<boolean> {
		if (entry.page === null) return false;
		const version = ++jumpVersion;
		try {
			await ctx.engine.goToPage(entry.page, entry.y);
			if (version !== jumpVersion) return false;
			controller.setActiveAnnotation({ id: entry.id, kind: isMarkEntry(entry) ? 'mark' : 'insert' });
			if (!ctx.sidebar.docked) ctx.sidebar.collapse();
			return true;
		} catch (error) {
			console.error('Could not jump to annotation', error);
			ctx.announce(m['reader.error.render']());
			return false;
		}
	}

	function offerUndo(value: NonNullable<typeof undo>) {
		undo = value;
		clearTimeout(undoTimer);
		undoTimer = setTimeout(() => { undo = null; }, 8000);
		ctx.announce(m['pv10.deleted']());
	}
	async function remove(entry: AnnotationEntry): Promise<boolean> {
		if (isMarkEntry(entry)) {
			// A comment deletes as one unit and the controller asks with the comment wording; the row's
			// own two-step button is the confirmation for a plain mark.
			const removed = entry.kind === 'comment'
				? await controller.removeHighlight(entry.row)
				: await controller.removeHighlight(entry.row, { confirm: false });
			if (removed) {
				offerUndo({ kind: 'mark', row: entry.row, rows: entry.rows ?? [entry.row] });
				return true;
			}
		} else if (await controller.removePageAnnotation(entry.row)) {
			offerUndo({ kind: 'insert', row: entry.row });
			return true;
		}
		return false;
	}
	async function restore() {
		if (!undo) return;
		if (await controller.restoreDeletedAnnotation(undo)) {
			clearTimeout(undoTimer);
			undo = null;
		}
	}
</script>

<div class="rp7-tab">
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
		{#if !entries.length}
			<p class="rp7-empty">{query.trim() ? m['rp7.no_match']() : m['rp7.empty']()}</p>
		{/if}
		<VirtualList
			{entries}
			{scrollRoot}
			{virtual}
			busy={controller.busy}
			target={reveal}
			selectedId={selectedId}
			followToken={followSeq}
			onjump={jump}
			ondelete={remove}
		/>
	</div>
	{#if undo}
		<div role="status" class="rp7-undo">
			{m['pv10.deleted']()}
			<button type="button" class="rp7-link" disabled={controller.busy} onclick={restore}>{m['pv10.undo']()}</button>
		</div>
	{/if}
</div>
