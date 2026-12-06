<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { page } from '$app/state';
	import { pb, errorMessage } from '#lib/pb.js';
	import { dateTime } from '#lib/format.js';
	import { RUN_STATUS_LABEL, type AIRun, type AIRunStep } from '#lib/types.js';
	import RunSteps from '#lib/components/ai/RunSteps.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Card from '#lib/components/ui/card/index.js';

	const id = $derived(page.params.id ?? '');
	let run = $state<AIRun | null>(null);
	let steps = $state<AIRunStep[]>([]);

	async function load(rid: string) {
		try {
			run = await pb.collection('ai_runs').getOne<AIRun>(rid, { expand: 'agent,conversation.contact' });
			steps = await pb.collection('ai_run_steps').getFullList<AIRunStep>({ filter: pb.filter('run = {:r}', { r: rid }), sort: 'seq' });
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	$effect(() => {
		const rid = id;
		load(rid);
		let stale = false;
		const unsubs: (() => Promise<void>)[] = [];
		const add = (u: () => Promise<void>) => {
			if (stale) u();
			else unsubs.push(u);
		};
		pb.collection('ai_runs').subscribe(rid, () => load(rid)).then(add).catch(() => {});
		pb.collection('ai_run_steps').subscribe('*', () => load(rid), { filter: pb.filter('run = {:r}', { r: rid }) }).then(add).catch(() => {});
		return () => {
			stale = true;
			unsubs.forEach((u) => u());
		};
	});
</script>

<svelte:head><title>AI run · PocketDesk</title></svelte:head>

{#if run}
	<div class="grid max-w-3xl gap-4 p-6">
		<div class="flex flex-wrap items-center gap-2">
			<h1 class="text-xl font-semibold">{run.expand?.agent?.name ?? 'AI'} run</h1>
			<Badge>{RUN_STATUS_LABEL[run.status]}</Badge>
			<a class="text-link ml-auto text-sm underline" href="/inbox/all/{run.conversation}">Open conversation</a>
		</div>
		<Card.Root>
			<Card.Content class="grid grid-cols-2 gap-2 pt-6 text-sm sm:grid-cols-4">
				<div><div class="text-muted-foreground text-xs">Started</div>{dateTime(run.started_at || run.created)}</div>
				<div><div class="text-muted-foreground text-xs">Trigger</div>{run.trigger}</div>
				<div><div class="text-muted-foreground text-xs">Model</div><code class="text-xs">{run.model}</code></div>
				<div><div class="text-muted-foreground text-xs">Replies</div>{run.replies}</div>
				<div><div class="text-muted-foreground text-xs">Input tokens</div>{run.input_tokens}</div>
				<div><div class="text-muted-foreground text-xs">Output tokens</div>{run.output_tokens}</div>
				<div><div class="text-muted-foreground text-xs">Cache read / write</div>{run.cache_read_tokens} / {run.cache_write_tokens}</div>
				<div><div class="text-muted-foreground text-xs">Model calls</div>{run.steps}</div>
			</Card.Content>
		</Card.Root>
		{#if run.error}<p class="text-destructive text-sm">{run.error}</p>{/if}
		<RunSteps {steps} runId={run.id} />
	</div>
{:else}
	<p class="text-muted-foreground p-6 text-sm">Loading…</p>
{/if}
