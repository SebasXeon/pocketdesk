<script lang="ts">
	import { toast } from 'svelte-sonner';
	import Bot from '@lucide/svelte/icons/bot';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import { relativeTime } from '#lib/format.js';
	import { RUN_STATUS_LABEL, type AIAgent, type AIRun, type AIRunStep, type Conversation } from '#lib/types.js';
	import RunSteps from '#lib/components/ai/RunSteps.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';

	let { conversation }: { conversation: Conversation } = $props();
	const convId = $derived(conversation.id);

	let agents = $state<AIAgent[]>([]);
	let agentId = $state('');
	let runs = $state<AIRun[]>([]);
	let steps = $state<AIRunStep[]>([]);
	let busy = $state(false);

	const latest = $derived(runs[0]);

	async function load(id: string) {
		try {
			runs = (
				await pb.collection('ai_runs').getList<AIRun>(1, 10, {
					filter: pb.filter('conversation = {:c}', { c: id }),
					sort: '-created',
					expand: 'agent'
				})
			).items;
			steps = runs[0]
				? await pb.collection('ai_run_steps').getFullList<AIRunStep>({ filter: pb.filter('run = {:r}', { r: runs[0].id }), sort: 'seq' })
				: [];
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	$effect(() => {
		pb.collection('ai_agents')
			.getFullList<AIAgent>({ filter: 'enabled = true', sort: 'name' })
			.then((a) => {
				agents = a;
				if (!agentId) agentId = conversation.ai_agent || a[0]?.id || '';
			})
			.catch(() => {});
	});

	// Runs and steps change while the agent works: follow them live.
	let timer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => {
		const id = convId;
		load(id);
		const reload = () => {
			clearTimeout(timer);
			timer = setTimeout(() => load(id), 150);
		};
		let stale = false;
		const unsubs: (() => Promise<void>)[] = [];
		const add = (u: () => Promise<void>) => {
			if (stale) u();
			else unsubs.push(u);
		};
		pb.collection('ai_runs').subscribe('*', reload, { filter: pb.filter('conversation = {:c}', { c: id }) }).then(add).catch(() => {});
		pb.collection('ai_run_steps').subscribe('*', reload, { filter: pb.filter('run.conversation = {:c}', { c: id }) }).then(add).catch(() => {});
		return () => {
			stale = true;
			clearTimeout(timer);
			unsubs.forEach((u) => u());
		};
	});

	async function run() {
		if (!agentId) return;
		busy = true;
		try {
			await pd(`/conversations/${conversation.id}/run-agent`, { body: { agent_id: agentId } });
			toast.success('The agent is on it');
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			busy = false;
		}
	}
</script>

<div class="flex h-full flex-col gap-4 overflow-y-auto p-4 text-sm">
	<section class="grid gap-2">
		<h3 class="flex items-center gap-1 font-semibold"><Bot class="size-4" /> AI agent</h3>
		{#if conversation.ai_agent}
			<p class="text-muted-foreground text-xs">
				{conversation.ai_paused ? 'Paused: a human is handling this conversation.' : 'Active on this conversation.'}
			</p>
		{/if}
		{#if agents.length}
			<div class="flex gap-2">
				<select class="border-input bg-background h-8 min-w-0 flex-1 rounded-lg border px-2 text-sm" bind:value={agentId} aria-label="Agent">
					{#each agents as a (a.id)}<option value={a.id}>{a.name}</option>{/each}
				</select>
				<Button size="sm" variant="outline" disabled={busy || !agentId} onclick={run}>Run now</Button>
			</div>
			<p class="text-muted-foreground text-xs">Running by hand works even while the AI is paused, and does not resume it.</p>
		{:else}
			<p class="text-muted-foreground text-xs">No enabled agents.</p>
		{/if}
	</section>

	{#if latest}
		<section class="grid gap-2">
			<div class="flex items-center gap-2">
				<h3 class="font-semibold">Latest run</h3>
				<Badge variant={latest.status === 'awaiting_approval' ? 'default' : 'outline'}>{RUN_STATUS_LABEL[latest.status]}</Badge>
				<a class="text-link ml-auto text-xs underline" href="/ai/runs/{latest.id}">Details</a>
			</div>
			{#if latest.error}<p class="text-destructive text-xs">{latest.error}</p>{/if}
			<RunSteps steps={steps} runId={latest.id} compact />
		</section>
	{/if}

	{#if runs.length > 1}
		<section class="grid gap-1">
			<h3 class="font-semibold">Earlier runs</h3>
			{#each runs.slice(1) as r (r.id)}
				<a href="/ai/runs/{r.id}" class="hover:bg-accent flex items-center gap-2 rounded px-1 py-0.5 text-xs">
					<span>{r.expand?.agent?.name}</span>
					<span class="text-muted-foreground">{RUN_STATUS_LABEL[r.status]}</span>
					<span class="text-muted-foreground ml-auto">{relativeTime(r.created)}</span>
				</a>
			{/each}
		</section>
	{/if}
</div>
