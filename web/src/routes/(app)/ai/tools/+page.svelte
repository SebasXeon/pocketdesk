<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import Plus from '@lucide/svelte/icons/plus';
	import { pb, errorMessage } from '#lib/pb.js';
	import type { AITool } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	let tools = $state<AITool[]>([]);

	$effect(() => {
		pb.collection('ai_tools')
			.getFullList<AITool>({ sort: 'name' })
			.then((t) => (tools = t))
			.catch((err) => toast.error(errorMessage(err)));
	});

	async function create() {
		try {
			const t = await pb.collection('ai_tools').create<AITool>({
				name: 'new_tool_' + Math.random().toString(36).slice(2, 6),
				description: 'Describe what this tool does and when to use it.',
				method: 'POST',
				url: 'https://example.com/api',
				params_schema: { type: 'object', properties: {}, required: [] },
				requires_approval: true,
				timeout_ms: 15000,
				enabled: false
			});
			goto(`/ai/tools/${t.id}`);
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>HTTP tools · PocketDesk</title></svelte:head>

<div class="max-w-4xl p-6">
	<div class="mb-4 flex items-center">
		<div>
			<h1 class="text-xl font-semibold">HTTP tools</h1>
			<p class="text-muted-foreground text-sm">Let agents call your own APIs, such as an order lookup. Private and local addresses are blocked.</p>
		</div>
		<Button class="ml-auto" size="sm" onclick={create}><Plus /> New tool</Button>
	</div>
	<Table.Root>
		<Table.Header>
			<Table.Row><Table.Head>Name</Table.Head><Table.Head>Endpoint</Table.Head><Table.Head>Approval</Table.Head><Table.Head>State</Table.Head></Table.Row>
		</Table.Header>
		<Table.Body>
			{#each tools as t (t.id)}
				<Table.Row>
					<Table.Cell><a class="font-mono text-sm hover:underline" href="/ai/tools/{t.id}">{t.name}</a></Table.Cell>
					<Table.Cell class="max-w-64 truncate"><code class="text-xs">{t.method} {t.url}</code></Table.Cell>
					<Table.Cell>{t.requires_approval ? 'Required' : 'No'}</Table.Cell>
					<Table.Cell>{#if t.enabled}<Badge variant="secondary">Enabled</Badge>{:else}<Badge variant="outline">Disabled</Badge>{/if}</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={4} class="text-muted-foreground">No HTTP tools yet.</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
