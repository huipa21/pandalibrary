<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import type { AnnotationEntry } from './annotations-list.js';
	import { ANNOTATION_ROW_HEIGHT, annotationWindow } from './virtual-window.js';
	import AnnotationRow from './AnnotationEntry.svelte';

	let { entries, scrollRoot, virtual, busy, target, selectedId, followToken, onjump, ondelete }: {
		entries: AnnotationEntry[];
		scrollRoot: HTMLElement | undefined;
		virtual: boolean;
		busy: boolean;
		target: { id: string; seq: number } | null;
		selectedId: string | null;
		followToken: number;
		onjump: (entry: AnnotationEntry) => Promise<boolean>;
		ondelete: (entry: AnnotationEntry) => Promise<boolean>;
	} = $props();
	let list = $state<HTMLUListElement>();
	let metrics = $state({ top: 0, height: 0, offset: 0 });
	let paused = $state(false);
	let handled = 0;
	let followSeen = -1;
	// Follow and requested reveals get separate counters, so a follow can never cancel a focus request.
	let followVersion = 0;
	let requestVersion = 0;

	function measure(): { top: number; height: number; offset: number } {
		if (!list || !scrollRoot) return metrics;
		const offset = list.getBoundingClientRect().top - scrollRoot.getBoundingClientRect().top + scrollRoot.scrollTop;
		const next = { top: scrollRoot.scrollTop - offset, height: scrollRoot.clientHeight, offset };
		metrics = next;
		return next;
	}
	$effect(() => {
		const root = scrollRoot;
		const element = list;
		if (!root || !element) return;
		measure();
		root.addEventListener('scroll', measure, { passive: true });
		const observer = new ResizeObserver(measure);
		observer.observe(root);
		observer.observe(element);
		return () => { root.removeEventListener('scroll', measure); observer.disconnect(); };
	});

	const range = $derived.by(() => {
		if (!virtual) return { start: 0, end: entries.length };
		if (metrics.top + metrics.height < 0 || metrics.top > entries.length * ANNOTATION_ROW_HEIGHT) {
			return { start: 0, end: 0 };
		}
		return annotationWindow(entries.length, Math.max(0, metrics.top), metrics.height, true);
	});
	const visible = $derived(entries.slice(range.start, range.end));

	function rowFor(id: string): HTMLElement | undefined {
		return [...(list?.querySelectorAll<HTMLElement>('[data-panel-entry]') ?? [])]
			.find((element) => element.dataset.panelEntry === id);
	}
	function rowVisible(m: { offset: number }, index: number): boolean {
		if (!scrollRoot) return false;
		const top = m.offset + index * ANNOTATION_ROW_HEIGHT;
		return top >= scrollRoot.scrollTop && top + ANNOTATION_ROW_HEIGHT <= scrollRoot.scrollTop + scrollRoot.clientHeight;
	}
	/** Scrolls one row into view; only a requested reveal moves focus, a follow never does. */
	async function reveal(index: number, focus: 'body' | 'delete' | null) {
		const root = scrollRoot;
		const id = entries[index]?.id;
		if (!root || !id) return;
		const version = focus ? ++requestVersion : ++followVersion;
		// Read the measurement through a local value: reading the reactive metrics after writing them
		// would make this effect depend on its own output and loop.
		const m = measure();
		if (!rowVisible(m, index)) {
			root.scrollTop = Math.max(0, m.offset + index * ANNOTATION_ROW_HEIGHT -
				Math.max(0, (root.clientHeight - ANNOTATION_ROW_HEIGHT) / 2));
			measure();
		}
		await tick();
		if (version !== (focus ? requestVersion : followVersion)) return;
		const item = rowFor(id);
		item?.scrollIntoView({ block: 'nearest', behavior: 'instant' });
		if (focus) {
			item?.querySelector<HTMLButtonElement>(focus === 'body' ? '[data-panel-jump]' : '[data-rp7-delete]')
				?.focus({ preventScroll: true });
		}
	}

	$effect(() => {
		const token = followToken;
		if (token === followSeen) return;
		followSeen = token;
		paused = false;
	});

	// Reading the row list keeps a follow target correct when the list itself changes.
	$effect(() => {
		const id = selectedId;
		if (paused || !id || !scrollRoot || !list) return;
		const index = entries.findIndex((entry) => entry.id === id);
		if (index < 0) return;
		void reveal(index, null);
	});

	$effect(() => {
		const requested = target;
		if (!requested || requested.seq === handled || !scrollRoot || !list) return;
		const index = entries.findIndex((entry) => entry.id === requested.id);
		if (index < 0) return;
		handled = requested.seq;
		void reveal(index, 'body');
	});

	$effect(() => {
		const element = list;
		if (!element) return;
		const pause = () => { paused = true; };
		const events = ['wheel', 'pointerdown', 'touchstart', 'keydown'] as const;
		for (const name of events) element.addEventListener(name, pause, { passive: true });
		return () => { for (const name of events) element.removeEventListener(name, pause); };
	});

	function onkey(event: KeyboardEvent, index: number, part: 'body' | 'delete') {
		if (!virtual || event.key !== 'Tab') return;
		if (!event.shiftKey && part === 'delete' && index >= range.end - 1 && index + 1 < entries.length) {
			event.preventDefault();
			void reveal(index + 1, 'body');
		} else if (event.shiftKey && part === 'body' && index <= range.start && index > 0) {
			event.preventDefault();
			void reveal(index - 1, 'delete');
		}
	}
	onDestroy(() => { requestVersion += 1; followVersion += 1; });
</script>

<ul class="rp7-list" bind:this={list}>
	{#if range.start}
		<li aria-hidden="true" role="presentation" style:height={`${range.start * ANNOTATION_ROW_HEIGHT}px`}></li>
	{/if}
	{#each visible as entry, offset (entry.id)}
		<AnnotationRow
			{entry}
			index={range.start + offset}
			size={entries.length}
			{busy}
			selected={selectedId === entry.id}
			{onjump}
			{ondelete}
			{onkey}
		/>
	{/each}
	{#if range.end < entries.length}
		<li aria-hidden="true" role="presentation" style:height={`${(entries.length - range.end) * ANNOTATION_ROW_HEIGHT}px`}></li>
	{/if}
</ul>
