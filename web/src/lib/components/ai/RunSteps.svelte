<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { pd, errorMessage } from '#lib/pb.js';
	import type { AIRunStep } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { cn } from '#lib/utils.js';

	let { steps, runId, compact = false }: { steps: AIRunStep[]; runId: string; compact?: boolean } = $props();

	let busy = $state('');

	async function decide(step: AIRunStep, ok: boolean) {
		busy = step.id;
		try {
			await pd(`/ai/runs/${runId}/steps/${step.id}/${ok ? 'approve' : 'decline'}`, { method: 'POST' });
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			busy = '';
		}
	}

	function json(v: unknown) {
		if (v === null || v === undefined || v === '') return '';
		return typeof v === 'string' ? v : JSON.stringify(v, null, 2);
	}

	function label(s: AIRunStep) {
		switch (s.kind) {
			case 'llm_call':
				return 'Model call';
			case 'tool_call':
				return 'Tool ' + s.name;
			case 'approval':
				return 'Approval for ' + s.name;
			case 'handoff':
				return 'Handed off';
			case 'error':
				return 'Error';
			case 'retrieval':
				return 'Knowledge retrieved';
			default:
				return s.kind;
		}
	}

	type HitSummary = { title: string; heading: string; similarity: number; keyword: boolean; semantic: boolean; text: string };

	function hits(o: Record<string, unknown>): HitSummary[] {
		return Array.isArray(o.hits) ? (o.hits as HitSummary[]) : [];
	}

	function out(s: AIRunStep): Record<string, unknown> {
		return (s.output && typeof s.output === 'object' ? s.output : {}) as Record<string, unknown>;
	}
</script>

<ol class="grid gap-2">
	{#each steps as s (s.id)}
		{@const o = out(s)}
		<li class={cn('rounded-md border p-2 text-xs', s.is_error && 'border-destructive/40', s.kind === 'approval' && s.approval === 'pending' && 'border-warning bg-warning/10')}>
			<div class="flex items-center gap-2">
				<span class="font-medium">{label(s)}</span>
				{#if s.kind === 'llm_call'}
					<span class="text-muted-foreground">{s.input_tokens} in · {s.output_tokens} out{o.cache_read ? ` · ${o.cache_read} cached` : ''} · {o.stop}</span>
				{/if}
				{#if s.approval}<Badge variant={s.approval === 'declined' ? 'destructive' : s.approval === 'approved' ? 'secondary' : 'outline'}>{s.approval}</Badge>{/if}
				{#if s.duration_ms}<span class="text-muted-foreground ml-auto">{(s.duration_ms / 1000).toFixed(1)}s</span>{/if}
			</div>
			{#if s.kind === 'llm_call' && o.text}
				<p class="mt-1 whitespace-pre-wrap">{o.text}</p>
			{/if}
			{#if s.kind === 'tool_call' || s.kind === 'approval'}
				{#if json(s.input) && !compact}<pre class="bg-muted mt-1 max-h-40 overflow-auto rounded p-1">{json(s.input)}</pre>{/if}
				{#if compact && json(s.input)}<p class="text-muted-foreground mt-1 truncate font-mono">{JSON.stringify(s.input)}</p>{/if}
			{/if}
			{#if s.kind === 'tool_call' && (o.result || o.error)}
				<pre class={cn('mt-1 max-h-40 overflow-auto rounded p-1 whitespace-pre-wrap', s.is_error ? 'bg-destructive/10' : 'bg-muted')}>{o.result ?? o.error}</pre>
			{/if}
			{#if s.kind === 'retrieval'}
				{@const q = (s.input as { query?: string } | null)?.query}
				{#if q}<p class="text-muted-foreground mt-1 truncate">For: “{q}”</p>{/if}
				{#if o.error}<p class="text-destructive mt-1">{o.error}</p>{/if}
				{#if o.warning}<p class="text-muted-foreground mt-1">{o.warning}</p>{/if}
				<ul class="mt-1 grid gap-1">
					{#each hits(o) as h, i (i)}
						<li class={cn(!compact && 'bg-muted rounded p-1')}>
							<span class="font-medium">{h.title}{h.heading ? ` › ${h.heading}` : ''}</span>
							<span class="text-muted-foreground">{h.semantic ? `${(h.similarity * 100).toFixed(0)}% similar` : ''}{h.semantic && h.keyword ? ' · ' : ''}{h.keyword ? 'keyword match' : ''}</span>
							{#if !compact}<p class="mt-0.5 line-clamp-3 whitespace-pre-wrap">{h.text}</p>{/if}
						</li>
					{:else}
						<li class="text-muted-foreground">Nothing matched.</li>
					{/each}
				</ul>
			{/if}
			{#if s.kind === 'handoff' || s.kind === 'error'}
				<p class="mt-1 whitespace-pre-wrap">{o.reason ?? o.error}{o.summary ? `\n${o.summary}` : ''}</p>
			{/if}
			{#if s.kind === 'approval' && s.approval === 'pending'}
				<div class="mt-2 flex gap-2">
					<Button size="xs" disabled={busy === s.id} onclick={() => decide(s, true)}>Approve</Button>
					<Button size="xs" variant="outline" disabled={busy === s.id} onclick={() => decide(s, false)}>Decline</Button>
				</div>
			{/if}
		</li>
	{/each}
</ol>
