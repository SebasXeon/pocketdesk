<script lang="ts">
	import type { IndexStatus } from '#lib/types.js';
	import { Badge } from '#lib/components/ui/badge/index.js';

	let { status, error = '' }: { status: IndexStatus; error?: string } = $props();
	const labels: Record<string, string> = {
		pending: 'Waiting',
		indexing: 'Indexing',
		ready: 'Ready',
		failed: 'Failed',
		disabled: 'Disabled'
	};
</script>

{#if status === 'failed'}
	<Badge variant="destructive" title={error}>{labels.failed}</Badge>
{:else if status === 'ready'}
	<Badge variant="secondary" title={error}>{labels.ready}{error ? ' *' : ''}</Badge>
{:else}
	<Badge variant="outline">{labels[status] ?? 'Waiting'}</Badge>
{/if}
