<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { page } from '$app/state';
	import { pb, errorMessage } from '#lib/pb.js';
	import { dateTime } from '#lib/format.js';
	import type { AutomationRun } from '#lib/types.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	const ruleId = $derived(page.url.searchParams.get('rule') ?? '');
	let runs = $state<AutomationRun[]>([]);

	$effect(() => {
		const r = ruleId;
		pb.collection('automation_runs')
			.getList<AutomationRun>(1, 100, {
				filter: r ? pb.filter('rule = {:r}', { r }) : '',
				sort: '-created',
				expand: 'rule,conversation.contact'
			})
			.then((res) => (runs = res.items))
			.catch((err) => toast.error(errorMessage(err)));
	});
</script>

<svelte:head><title>Automation run log · PocketDesk</title></svelte:head>

<div class="max-w-5xl p-6">
	<div class="mb-4">
		<h1 class="text-xl font-semibold">Run log</h1>
		<p class="text-muted-foreground text-sm">
			The last 100 times a rule matched{#if ruleId}, for one rule (<a class="underline" href="/automations/runs">show all</a>){/if}.
		</p>
	</div>
	<Table.Root>
		<Table.Header>
			<Table.Row><Table.Head>When</Table.Head><Table.Head>Rule</Table.Head><Table.Head>Customer</Table.Head><Table.Head>Actions</Table.Head></Table.Row>
		</Table.Header>
		<Table.Body>
			{#each runs as r (r.id)}
				<Table.Row class="align-top">
					<Table.Cell class="whitespace-nowrap">{dateTime(r.created)}<div class="text-muted-foreground text-xs">{r.event}</div></Table.Cell>
					<Table.Cell><a class="hover:underline" href="/automations/{r.rule}">{r.expand?.rule?.name ?? 'Deleted rule'}</a></Table.Cell>
					<Table.Cell>
						<a class="hover:underline" href="/inbox/all/{r.conversation}">{r.expand?.conversation?.expand?.contact?.name || 'Conversation'}</a>
					</Table.Cell>
					<Table.Cell>
						<div class="flex flex-wrap gap-1">
							{#each r.actions_result ?? [] as a, i (i)}
								<Badge variant={a.ok ? 'secondary' : 'destructive'} title={a.detail}>{a.type}{a.detail?.startsWith('skipped') ? ' (skipped)' : ''}</Badge>
							{/each}
						</div>
						{#if r.error}<p class="text-destructive mt-1 text-xs">{r.error}</p>{/if}
					</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={4} class="text-muted-foreground">No runs yet.</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
