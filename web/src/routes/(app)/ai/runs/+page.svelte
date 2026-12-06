<script lang="ts">
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { pb, errorMessage } from '#lib/pb.js';
	import { dateTime } from '#lib/format.js';
	import { RUN_STATUS_LABEL, type AIRun, type RunStatus } from '#lib/types.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	let runs = $state<AIRun[]>([]);
	let status = $state('');

	async function load() {
		try {
			const res = await pb.collection('ai_runs').getList<AIRun>(1, 100, {
				filter: status ? pb.filter('status = {:s}', { s: status }) : '',
				sort: '-created',
				expand: 'agent,conversation.contact'
			});
			runs = res.items;
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
	$effect(() => {
		status;
		load();
	});

	let unsub: (() => Promise<void>) | undefined;
	pb.collection('ai_runs')
		.subscribe('*', () => load())
		.then((u) => (unsub = u))
		.catch(() => {});
	onDestroy(() => unsub?.());

	function variant(s: RunStatus): 'default' | 'secondary' | 'destructive' | 'outline' {
		if (s === 'failed' || s === 'refused') return 'destructive';
		if (s === 'completed') return 'secondary';
		if (s === 'awaiting_approval' || s === 'handed_off') return 'default';
		return 'outline';
	}
</script>

<svelte:head><title>AI run log · PocketDesk</title></svelte:head>

<div class="max-w-5xl p-6">
	<div class="mb-4 flex items-center">
		<h1 class="text-xl font-semibold">Run log</h1>
		<select class="border-input bg-background ml-auto h-8 rounded-lg border px-2 text-sm" bind:value={status} aria-label="Filter by status">
			<option value="">All statuses</option>
			{#each Object.entries(RUN_STATUS_LABEL) as [v, l] (v)}<option value={v}>{l}</option>{/each}
		</select>
	</div>
	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Started</Table.Head><Table.Head>Agent</Table.Head><Table.Head>Customer</Table.Head><Table.Head>Trigger</Table.Head><Table.Head>Status</Table.Head><Table.Head class="text-right">Tokens</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each runs as r (r.id)}
				<Table.Row>
					<Table.Cell><a class="hover:underline" href="/ai/runs/{r.id}">{dateTime(r.started_at || r.created)}</a></Table.Cell>
					<Table.Cell>{r.expand?.agent?.name ?? '—'}</Table.Cell>
					<Table.Cell>
						{#if r.expand?.conversation}
							<a class="hover:underline" href="/inbox/all/{r.conversation}">{(r.expand.conversation.expand?.contact?.name) || 'Conversation'}</a>
						{/if}
					</Table.Cell>
					<Table.Cell class="text-muted-foreground">{r.trigger}</Table.Cell>
					<Table.Cell><Badge variant={variant(r.status)}>{RUN_STATUS_LABEL[r.status]}</Badge></Table.Cell>
					<Table.Cell class="text-muted-foreground text-right">{r.input_tokens + r.output_tokens}</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={6} class="text-muted-foreground">No runs.</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
