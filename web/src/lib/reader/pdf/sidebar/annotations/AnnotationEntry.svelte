<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import Icon, { type IconName } from '#lib/bookview/Icon.svelte';
	import type { AnnotationEntry } from './annotations-list.js';
	import { entryLabel } from './labels.js';
	import DeleteButton from './DeleteButton.svelte';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';

	let { entry, index, size, busy, readonly = false, flashed = false, onjump, onedit, ondelete, onexpand, onkey }: {
		entry: AnnotationEntry;
		index: number;
		size: number;
		busy: boolean;
		readonly?: boolean;
		flashed?: boolean;
		onjump: (entry: AnnotationEntry) => Promise<boolean>;
		onedit?: (entry: AnnotationEntry, trigger: HTMLButtonElement) => void;
		ondelete: (entry: AnnotationEntry) => Promise<boolean>;
		onexpand: (entry: AnnotationEntry, trigger: HTMLButtonElement, readonly: boolean) => void;
		onkey?: (event: KeyboardEvent, index: number, part: 'body' | 'edit' | 'delete' | 'expand') => void;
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
	class:rp7-entry-editable={!readonly && !!onedit}
	class:rp7-entry-flash={flashed}
	data-panel-entry={entry.id}
	data-panel-kind={entry.kind}
	aria-posinset={index + 1}
	aria-setsize={size}
>
	<button
		type="button"
		class="rp7-entry-body"
		data-panel-jump={entry.id}
		data-panel-kind={entry.kind}
		disabled={readonly}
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
	{#if !readonly}
		{#if onedit}
			<button
				type="button"
				class="rp7-edit"
				data-rp7-edit
				aria-label={`${m['reader.annotations.edit']()}: ${label}`}
				title={m['reader.annotations.edit']()}
				disabled={busy}
				onclick={(event) => onedit?.(entry, event.currentTarget)}
				onkeydown={(event) => onkey?.(event, index, 'edit')}
			><Icon name="pencil" class="size-4" /></button>
		{/if}
		<DeleteButton
			excerpt={deleteLabel}
			{busy}
			twoStep={!comment}
			ondelete={async () => { await ondelete(entry); }}
			onkeydown={(event) => onkey?.(event, index, 'delete')}
		/>
	{:else}
		<span class="rp7-action-spacer"></span>
	{/if}
	<button
		type="button"
		class="rp7-expand"
		data-rp7-expand
		aria-label={m['rp7.expand']({ excerpt: label })}
		title={m['rp7.expand']({ excerpt: label })}
		onclick={(event) => onexpand(entry, event.currentTarget, readonly)}
		onkeydown={(event) => onkey?.(event, index, 'expand')}
	><Icon name="external" class="size-4" /></button>
</li>
