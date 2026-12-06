<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import Plus from '@lucide/svelte/icons/plus';
	import { pb, errorMessage } from '#lib/pb.js';
	import { TRIGGERS, type AutomationRule } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	let rules = $state<AutomationRule[]>([]);

	async function load() {
		try {
			rules = await pb.collection('automation_rules').getFullList<AutomationRule>({ sort: 'trigger,position,created' });
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
	$effect(() => {
		load();
	});

	const triggerLabel = (r: AutomationRule) => {
		const t = TRIGGERS.find((t) => t.value === r.trigger);
		return (t?.label ?? r.trigger).replace('N minutes', `${r.trigger_minutes} minutes`);
	};

	async function toggle(r: AutomationRule, enabled: boolean) {
		try {
			await pb.collection('automation_rules').update(r.id, { enabled });
			r.enabled = enabled;
		} catch (err) {
			toast.error(errorMessage(err));
			load();
		}
	}

	async function create() {
		try {
			const r = await pb.collection('automation_rules').create<AutomationRule>({
				name: 'New rule',
				enabled: false,
				trigger: 'message.incoming',
				conditions: { logic: 'all', groups: [] },
				actions: [{ type: 'add_tags', value: 'new' }],
				mode: 'all',
				position: (rules.at(-1)?.position ?? 0) + 10
			});
			goto(`/automations/${r.id}`);
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>Automations · PocketDesk</title></svelte:head>

<div class="max-w-4xl p-6">
	<div class="mb-4 flex items-center gap-4">
		<div>
			<h1 class="text-xl font-semibold">Rules</h1>
			<p class="text-muted-foreground text-sm">When something happens and the conditions match, the actions run. Rules with the same trigger run in order.</p>
		</div>
		<Button class="ml-auto shrink-0" size="sm" onclick={create}><Plus /> New rule</Button>
	</div>
	<Table.Root>
		<Table.Header>
			<Table.Row><Table.Head>Name</Table.Head><Table.Head>When</Table.Head><Table.Head class="text-right">Enabled</Table.Head></Table.Row>
		</Table.Header>
		<Table.Body>
			{#each rules as r (r.id)}
				<Table.Row>
					<Table.Cell>
						<a class="font-medium hover:underline" href="/automations/{r.id}">{r.name}</a>
						{#if r.description}<p class="text-muted-foreground max-w-md truncate text-xs">{r.description}</p>{/if}
					</Table.Cell>
					<Table.Cell class="text-muted-foreground">{triggerLabel(r)}</Table.Cell>
					<Table.Cell class="text-right">
						<Switch checked={r.enabled} onCheckedChange={(v) => toggle(r, v)} aria-label="Enabled" />
					</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={3} class="text-muted-foreground">No rules yet.</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
