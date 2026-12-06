<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import Plus from '@lucide/svelte/icons/plus';
	import { pb, errorMessage } from '#lib/pb.js';
	import { BUILTIN_TOOLS, type AIAgent } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	let agents = $state<AIAgent[]>([]);

	$effect(() => {
		pb.collection('ai_agents')
			.getFullList<AIAgent>({ sort: 'name' })
			.then((a) => (agents = a))
			.catch((err) => toast.error(errorMessage(err)));
	});

	async function create() {
		try {
			const a = await pb.collection('ai_agents').create<AIAgent>({
				name: 'New agent',
				enabled: false,
				mode: 'draft',
				effort: 'medium',
				model: 'claude-opus-5-5',
				builtin_tools: BUILTIN_TOOLS.filter((t) => t.default).map((t) => t.name),
				max_steps: 8,
				max_replies_per_run: 3,
				max_ai_turns: 10
			});
			goto(`/ai/agents/${a.id}`);
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>AI agents · PocketDesk</title></svelte:head>

<div class="max-w-4xl p-6">
	<div class="mb-4 flex items-center">
		<div>
			<h1 class="text-xl font-semibold">AI agents</h1>
			<p class="text-muted-foreground text-sm">Agents answer customers with the tools you allow. Start them from an automation rule or by hand in a conversation.</p>
		</div>
		<Button class="ml-auto" size="sm" onclick={create}><Plus /> New agent</Button>
	</div>
	<Table.Root>
		<Table.Header>
			<Table.Row><Table.Head>Name</Table.Head><Table.Head>Model</Table.Head><Table.Head>Mode</Table.Head><Table.Head>State</Table.Head></Table.Row>
		</Table.Header>
		<Table.Body>
			{#each agents as a (a.id)}
				<Table.Row>
					<Table.Cell><a class="font-medium hover:underline" href="/ai/agents/{a.id}">{a.name}</a></Table.Cell>
					<Table.Cell><code class="text-xs">{a.model}</code></Table.Cell>
					<Table.Cell>{a.mode === 'draft' ? 'Drafts for review' : 'Replies on its own'}</Table.Cell>
					<Table.Cell>{#if a.enabled}<Badge variant="secondary">Enabled</Badge>{:else}<Badge variant="outline">Disabled</Badge>{/if}</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={4} class="text-muted-foreground">No agents yet. Add a model provider first.</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
