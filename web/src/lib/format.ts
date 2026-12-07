// Display helpers shared by the inbox and contact pages.

/** isBSUID reports whether a WhatsApp identifier is a business-scoped user id (e.g. "CO.123…"). */
export function isBSUID(id: string): boolean {
	return /^[A-Z]{2}\./.test(id);
}

export function initials(name: string): string {
	const parts = name.trim().split(/\s+/).filter(Boolean);
	if (parts.length === 0) return '?';
	return (parts[0][0] + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase();
}

/** relativeTime gives a short "5m", "3h", "2d" or a date for older times. */
export function relativeTime(iso: string, now = Date.now()): string {
	if (!iso) return '';
	const t = new Date(iso.replace(' ', 'T')).getTime();
	if (Number.isNaN(t)) return '';
	const s = Math.max(0, Math.round((now - t) / 1000));
	if (s < 60) return 'now';
	if (s < 3600) return `${Math.floor(s / 60)}m`;
	if (s < 86400) return `${Math.floor(s / 3600)}h`;
	if (s < 7 * 86400) return `${Math.floor(s / 86400)}d`;
	return new Date(t).toLocaleDateString();
}

export function dateTime(iso: string): string {
	if (!iso) return '';
	const d = new Date(iso.replace(' ', 'T'));
	return Number.isNaN(d.getTime()) ? '' : d.toLocaleString();
}

/** untilText says how long until iso, such as "5h 12m". */
export function untilText(iso: string, now = Date.now()): string {
	const ms = new Date(iso).getTime() - now;
	if (ms <= 0) return 'expired';
	const m = Math.floor(ms / 60000);
	return m >= 60 ? `${Math.floor(m / 60)}h ${m % 60}m` : `${m}m`;
}

/** templateVariables lists the {{n}} or {{name}} placeholders of a template body, in order. */
export function templateVariables(text: string): string[] {
	const out: string[] = [];
	for (const m of text.matchAll(/\{\{\s*([\w]+)\s*\}\}/g)) {
		if (!out.includes(m[1])) out.push(m[1]);
	}
	return out;
}

export const VIEWS = [
	{ id: 'mine', label: 'Mine' },
	{ id: 'unassigned', label: 'Unassigned' },
	{ id: 'needs-human', label: 'Needs human' },
	{ id: 'ai', label: 'Handled by AI' },
	{ id: 'all', label: 'All open' },
	{ id: 'resolved', label: 'Resolved' }
] as const;

export type ViewID = (typeof VIEWS)[number]['id'];

/** viewFilter is the PocketBase filter for an inbox view. */
export function viewFilter(view: string, userID: string): string {
	const open = 'status != "resolved"';
	switch (view) {
		case 'mine':
			return `assignee = "${userID}" && ${open}`;
		case 'unassigned':
			return `assignee = "" && ${open}`;
		case 'needs-human':
			return `needs_human = true && ${open}`;
		case 'ai':
			return `ai_agent != "" && ai_paused = false && ${open}`;
		case 'resolved':
			return 'status = "resolved"';
		default:
			return open;
	}
}

/** REPLY_VARIABLES are the placeholders a saved reply may use. */
export const REPLY_VARIABLES = ['{{contact.name}}', '{{contact.first_name}}', '{{contact.phone}}', '{{agent.name}}', '{{agent.first_name}}'];

/** renderReply fills a saved reply's placeholders; unknown values become empty. */
export function renderReply(body: string, v: { contact?: { name?: string; phone?: string } | null; agent?: { name?: string } | null }): string {
	const contactName = v.contact?.name && v.contact.name !== 'Contact' ? v.contact.name : '';
	const agentName = v.agent?.name ?? '';
	const first = (s: string) => s.trim().split(/\s+/)[0] ?? '';
	const values: Record<string, string> = {
		'contact.name': contactName,
		'contact.first_name': first(contactName),
		'contact.phone': v.contact?.phone ? '+' + v.contact.phone : '',
		'agent.name': agentName,
		'agent.first_name': first(agentName)
	};
	return body
		.replace(/\{\{\s*([a-z_.]+)\s*\}\}/g, (m, k: string) => (k in values ? values[k] : m))
		.replace(/ +([,.!?])/g, '$1');
}
