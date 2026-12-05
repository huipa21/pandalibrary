<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import Icon, { type IconName } from '#lib/bookview/Icon.svelte';
	import type { AnnotationEntry } from './annotations-list.js';
	import { entryLabel } from './labels.js';
	import DeleteButton from './DeleteButton.svelte';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';

	let { entry, index, size, busy, selected, onjump, ondelete, onkey }: {
		entry: AnnotationEntry;
		index: number;
		size: number;
		busy: boolean;
		selected: boolean;
		onjump: (entry: AnnotationEntry) => Promise<boolean>;
		ondelete: (entry: AnnotationEntry) => Promise<boolean>;
		onkey?: (event: KeyboardEvent, index: number, part: 'body' | 'delete') => void;
	} = $props();
	const label = $derived(entry.excerpt || entryLabel(entry));
	/** A comment is deleted as one unit, so its button names the comment and leaves the confirm to the controller. */
	const comment = $derived(entry.kind === 'comment');
	const deleteLabel = $derived(comment ? entry.commentExcerpt || entryLabel(entry) : label);
	const stamp = $derived(formatDisplayDateTime(entry.createdAt));
	const icon = $derived<IconName>(entry.kind === 'mark'
		? entry.swatch.style === 'underline' ? 'underline' : entry.swatch.style === 'strikeout' ? 'strikethrough' : 'highlighter'
		: entry.kind === 'comment' ? 'message'
			: entry.kind === 'text' ? 'type' : entry.kind === 'ink' ? 'pen' : 'image');
</script>

<li
	class="rp7-entry"
	class:rp7-entry-selected={selected}
	data-panel-entry={entry.id}
	data-panel-kind={entry.kind}
	data-panel-selected={selected ? '' : undefined}
	aria-current={selected ? 'location' : undefined}
	aria-posinset={index + 1}
	aria-setsize={size}
>
	<button
		type="button"
		class="rp7-entry-body"
		data-panel-jump={entry.id}
		data-panel-kind={entry.kind}
		onclick={() => onjump(entry)}
		onkeydown={(event) => onkey?.(event, index, 'body')}
	>
		<span
			class="rp7-swatch"
			class:rp7-fill={entry.kind === 'mark' && entry.swatch.style === 'highlight'}
			class:rp7-line={entry.kind === 'mark' && entry.swatch.style !== 'highlight'}
			class:rp7-note-swatch={entry.kind === 'comment'}
			style:background-color={entry.kind === 'mark' && entry.swatch.style === 'highlight' ? entry.swatch.hex : undefined}
			style:color={entry.kind === 'mark' && entry.swatch.style !== 'highlight' ? entry.swatch.hex : undefined}
			style:--rp7-note-bg={entry.kind === 'comment' ? entry.swatch.hex : undefined}
			aria-hidden="true"
		>
			{#if entry.kind !== 'mark' || entry.swatch.style !== 'highlight'}<Icon name={icon} class="size-4" />{/if}
		</span>
		<time class="rp7-stamp" datetime={entry.createdAt} title={entry.createdAt}>{stamp}</time>
		<span class="rp7-excerpt" title={entry.excerpt}>{label}</span>
		<span class="rp7-comment" title={entry.commentExcerpt}>{entry.commentExcerpt}</span>
		<span class="rp7-page">{entry.page === null ? '' : m['rp7.page']({ page: entry.page })}</span>
	</button>
	<DeleteButton
		excerpt={deleteLabel}
		{busy}
		twoStep={!comment}
		ondelete={async () => { await ondelete(entry); }}
		onkeydown={(event) => onkey?.(event, index, 'delete')}
	/>
</li>
