<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { getUploadLimits, updateUploadLimits, type UploadLimits } from './uploads-api.js';

	let limits = $state<UploadLimits | null>(null);
	let loading = $state(true);
	let saving = $state(false);
	let error = $state('');
	let saved = $state(false);

	onMount(() => {
		const controller = new AbortController();
		void load(controller.signal);
		return () => controller.abort();
	});

	async function load(signal?: AbortSignal) {
		loading = true;
		error = '';
		try {
			limits = (await getUploadLimits(signal)).limits;
		} catch {
			error = m['admin.error.connection']();
		} finally {
			loading = false;
		}
	}

	function valid(value: UploadLimits): boolean {
		for (const scope of [value.public, value.personal]) {
			if (scope.hour.books < 1 || scope.six_hour.books < scope.hour.books) return false;
			if (scope.hour.size_mib < 1 || scope.six_hour.size_mib < scope.hour.size_mib) return false;
		}
		return value.pending_review_max >= 1 && value.pending_review_max <= 100;
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!limits || saving) return;
		if (!valid(limits)) {
			error = m['uploads.limits.error']();
			saved = false;
			return;
		}
		saving = true;
		error = '';
		saved = false;
		try {
			limits = (await updateUploadLimits(limits)).limits;
			saved = true;
		} catch {
			error = m['admin.error.api']();
		} finally {
			saving = false;
		}
	}
</script>

{#if loading}
	<p class="text-slate-600" role="status">{m['admin.loading']()}</p>
{:else if limits}
	<form class="space-y-6" onsubmit={save}>
		{#each [{ key: 'public', value: limits.public, label: m['uploads.limits.public']() }, { key: 'personal', value: limits.personal, label: m['uploads.limits.personal']() }] as scope (scope.key)}
			<fieldset class="space-y-3">
				<legend class="text-base font-semibold">{scope.label}</legend>
				<div class="grid gap-3 sm:grid-cols-2">
					{#each [{ key: 'hour', window: scope.value.hour, label: m['uploads.limits.hour']() }, { key: 'six_hour', window: scope.value.six_hour, label: m['uploads.limits.six_hour']() }] as window (window.key)}
						<div class="space-y-2 rounded-md border border-slate-200 p-3">
							<p class="text-sm font-medium">{window.label}</p>
							<label class="grid gap-1 text-sm">
								<span>{m['uploads.limits.books']()}</span>
								<input
									type="number"
									min="1"
									class="control-field"
									bind:value={window.window.books}
								/>
							</label>
							<label class="grid gap-1 text-sm">
								<span>{m['uploads.limits.size']()}</span>
								<input
									type="number"
									min="1"
									class="control-field"
									bind:value={window.window.size_mib}
								/>
							</label>
						</div>
					{/each}
				</div>
			</fieldset>
		{/each}
		<label class="grid max-w-xs gap-1 text-sm font-medium">
			<span>{m['uploads.limits.pending']()}</span>
			<input type="number" min="1" max="100" class="control-field" bind:value={limits.pending_review_max} />
		</label>

		{#if error}<AppMessage kind="error" inline message={error} />{/if}
		{#if saved}<AppMessage kind="success" inline message={m['uploads.limits.saved']()} />{/if}

		<button
			type="submit"
			class="rounded-md bg-emerald-700 px-4 py-2 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60"
			disabled={saving}
		>{m['uploads.limits.save']()}</button>
	</form>
{/if}
