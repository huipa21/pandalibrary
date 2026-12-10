<script lang="ts">
	import StickyNote from '../../StickyNote.svelte';
	import type { NoteColor } from '../../annotations.js';
	import { noteFrame } from '../../note-frame.js';
	import type { RectLike } from './floating.js';

	let { anchor, bounds, initial, editing, color = 'yellow', disabled = false, saving = false, error = null,
	asset = null, onsave, oncancel, onchange, oncolor, ondelete }: {
		anchor: RectLike;
		bounds: RectLike;
		initial: string;
		editing: boolean;
		color?: string;
		disabled?: boolean;
		saving?: boolean;
		error?: string | null;
		asset?: string | null;
		onsave: (body: string, asset: string | null) => void;
		oncancel: (body: string, asset: string | null) => void;
		onchange?: (body: string, asset: string | null) => void;
		oncolor?: (color: NoteColor) => void;
		ondelete?: () => void;
	} = $props();

</script>

<div
	use:noteFrame={{ mode: 'fixed', key: 'pdf-comment', anchor, bounds }}
	class="pv8-floating pv8-comment"
	data-testid="pv8-comment"
>
	<StickyNote {initial} {color} {editing} {disabled} {saving} {error} {asset} {onsave} {oncancel} {onchange} {oncolor} {ondelete} floating />
</div>
