<script lang="ts">
	import StickyNote from '../../StickyNote.svelte';
	import type { NoteColor } from '../../annotations.js';
	import { floatAt } from './float-at.js';
	import type { RectLike } from './floating.js';

	let { anchor, bounds, initial, color = 'yellow', disabled = false, onsave, oncancel, oncolor, ondelete }: {
		anchor: RectLike;
		bounds: RectLike;
		initial: string;
		color?: string;
		disabled?: boolean;
		onsave: (body: string) => void;
		oncancel: (body: string) => void;
		oncolor?: (color: NoteColor) => void;
		ondelete?: () => void;
	} = $props();

</script>

<div
	use:floatAt={{ anchor, bounds }}
	class="pv8-floating pv8-comment"
	data-testid="pv8-comment"
>
	<StickyNote {initial} {color} {disabled} {onsave} {oncancel} {oncolor} {ondelete} />
</div>
