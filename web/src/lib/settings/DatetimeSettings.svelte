<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import {
		DATE_PRESETS,
		TIME_PRESET_OPTIONS,
		datePresetExample,
		timePresetExample,
		type DatePreset,
		type TimePreset
	} from '#lib/display/datetime.js';
	import { AUTO, editableTimeZone, type DisplayOverrides } from '#lib/display/model.js';
	import { displayPreferences, previewDisplay } from '#lib/display/preferences.svelte.js';
	import {
		loadUserDisplayOverrides,
		saveUserDisplayOverrides
	} from '#lib/display/user.js';
	import { timeZoneOffset, timeZoneOptions } from '#lib/display/timezone.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import SearchableSelect from './SearchableSelect.svelte';

	interface Props {
		account: number;
	}

	let { account }: Props = $props();

	const autoDate = AUTO as DatePreset;
	const autoTime = AUTO as TimePreset;
	let timeZone = $state<string>(AUTO);
	let datePreset = $state<DatePreset>(autoDate);
	let timePreset = $state<TimePreset>(autoTime);
	let saved = $state<{ timeZone: string; date: DatePreset; time: TimePreset }>({
		timeZone: AUTO,
		date: autoDate,
		time: autoTime
	});
	let loading = $state(true);
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');
	const browserZone = editableTimeZone(null);
	let zoneChoices = $state<string[]>(
		timeZoneOptions(browserZone, browserZone).filter((zone) => zone !== AUTO)
	);
	const dirty = $derived(
		timeZone !== saved.timeZone || datePreset !== saved.date || timePreset !== saved.time
	);

	const dateOptions = $derived([
		{ id: autoDate, label: m['settings.datetime.automatic']() },
		...(DATE_PRESETS as readonly string[])
			.filter((id) => id !== AUTO)
			.map((id) => ({ id: id as DatePreset, label: datePresetExample(id as DatePreset) }))
	]);
	const timeOptions = $derived([
		{ id: autoTime, label: m['settings.datetime.automatic']() },
		...(TIME_PRESET_OPTIONS as readonly string[])
			.filter((id) => id !== AUTO)
			.map((id) => ({ id: id as TimePreset, label: timePresetExample(id as TimePreset) }))
	]);
	const zoneOptions = $derived([
		{ value: AUTO, label: m['settings.datetime.automatic'](), hint: editableTimeZone(null) },
		...zoneChoices.map((zone) => ({
			value: zone,
			label: zone,
			hint: `UTC${timeZoneOffset(zone)}`
		}))
	]);

	const preview = $derived(previewDisplay({
		locale: getLocale(),
		timeZone: editableTimeZone(timeZone),
		date: { kind: 'preset', id: datePreset },
		time: { kind: 'preset', id: timePreset }
	}));

	onMount(async () => {
		await loadUserDisplayOverrides(account);
		const overrides = displayPreferences.overrides;
		const currentBrowserZone = editableTimeZone(null);
		timeZone = overrides?.time_zone ?? AUTO;
		datePreset = presetDate(overrides) ?? autoDate;
		timePreset = presetTime(overrides) ?? autoTime;
		zoneChoices = timeZoneOptions(editableTimeZone(overrides?.time_zone), currentBrowserZone)
			.filter((zone) => zone !== AUTO);
		saved = { timeZone, date: datePreset, time: timePreset };
		loading = false;
	});

	function presetDate(overrides: DisplayOverrides): DatePreset | null {
		const date = overrides?.date_format;
		return date?.kind === 'preset' && (DATE_PRESETS as readonly string[]).includes(date.id)
			? (date.id as DatePreset)
			: null;
	}

	function presetTime(overrides: DisplayOverrides): TimePreset | null {
		const time = overrides?.time_format;
		if (time?.kind !== 'preset') return null;
		if (time.id === 'short') return '24h';
		return (TIME_PRESET_OPTIONS as readonly string[]).includes(time.id) ? (time.id as TimePreset) : null;
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!dirty) return;
		error = '';
		notice = '';
		busy = true;
		try {
			const nextOverrides: DisplayOverrides = {
				version: 1,
				time_zone: timeZone === AUTO ? null : timeZone,
				date_format: (datePreset as string) === AUTO ? null : { kind: 'preset', id: datePreset },
				time_format: (timePreset as string) === AUTO ? null : { kind: 'preset', id: timePreset }
			};
			const result = await saveUserDisplayOverrides(account, nextOverrides);
			saved = { timeZone, date: datePreset, time: timePreset };
			notice = result === 'queued' ? m['settings.display.queued']() : m['settings.display.saved']();
		} catch {
			error = m['settings.display.error']();
		} finally {
			busy = false;
		}
	}

	function restore() {
		timeZone = saved.timeZone;
		datePreset = saved.date;
		timePreset = saved.time;
		notice = '';
		error = '';
	}
</script>

<section class="space-y-6">
	<p class="text-sm text-slate-600">{m['settings.datetime.description']()}</p>
	{#if error}<AppMessage kind="error" message={error} />{/if}
	{#if notice}<AppMessage kind="success" message={notice} />{/if}
	{#if loading}
		<p class="text-sm text-slate-600">{m['settings.display.loading']()}</p>
	{:else}
		<form class="space-y-5" onsubmit={save}>
			<div class="grid gap-4 sm:grid-cols-2">
				<SearchableSelect
					id="settings-timezone"
					label={m['settings.display.timezone']()}
					value={timeZone}
					options={zoneOptions}
					onchange={(value) => (timeZone = value)}
					disabled={busy}
				/>
			</div>
			<div class="grid gap-4 sm:grid-cols-2">
				<label class="block space-y-2 text-sm font-medium" for="settings-date-format">
					<span>{m['settings.display.date_format']()}</span>
					<select id="settings-date-format" class="w-full rounded-md border border-slate-300 bg-white px-3 py-2"
						bind:value={datePreset} disabled={busy}>
						{#each dateOptions as option (option.id)}
							<option value={option.id}>{option.label}</option>
						{/each}
					</select>
				</label>
				<label class="block space-y-2 text-sm font-medium" for="settings-time-format">
					<span>{m['settings.display.time_format']()}</span>
					<select id="settings-time-format" class="w-full rounded-md border border-slate-300 bg-white px-3 py-2"
						bind:value={timePreset} disabled={busy}>
						{#each timeOptions as option (option.id)}
							<option value={option.id}>{option.label}</option>
						{/each}
					</select>
				</label>
			</div>
			<div class="rounded-md border border-slate-200 bg-slate-50 p-4">
				<p class="text-sm font-medium text-slate-700">{m['settings.display.preview']()}</p>
				<p class="mt-1 text-xl font-semibold">{preview.dateTime}</p>
				<p class="mt-1 text-sm text-slate-600">{preview.date} · {preview.time}</p>
			</div>
			<div class="flex flex-wrap gap-2">
				<button class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60" disabled={busy || !dirty}>
					{m['settings.save']()}
				</button>
				<button type="button" class="button-secondary rounded-md border border-slate-300 px-4 py-2 font-medium disabled:opacity-60"
					disabled={busy || !dirty} onclick={restore}>{m['settings.restore']()}</button>
			</div>
		</form>
	{/if}
</section>
