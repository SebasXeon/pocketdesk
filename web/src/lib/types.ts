import type { RecordModel } from 'pocketbase';
import type { User } from './pb';

export type Status = 'open' | 'pending' | 'resolved';

export interface Inbox extends RecordModel {
	name: string;
	enabled: boolean;
	phone_number_id: string;
	waba_id: string;
	api_version: string;
	display_phone: string;
	auth_error: boolean;
}

export interface Contact extends RecordModel {
	name: string;
	phone: string;
	email: string;
	notes: string;
	blocked: boolean;
}

export interface Identity extends RecordModel {
	contact: string;
	channel: 'whatsapp';
	identifier: string;
}

export interface Conversation extends RecordModel {
	contact: string;
	inbox: string;
	status: Status;
	assignee: string;
	ai_agent: string;
	ai_paused: boolean;
	needs_human: boolean;
	tags: string[] | null;
	last_inbound_at: string;
	last_message_at: string;
	last_message_preview: string;
	unread_count: number;
	resolved_at: string;
	expand?: { contact?: Contact; inbox?: Inbox; assignee?: User; ai_agent?: AIAgent };
}

export type Direction = 'in' | 'out' | 'note' | 'activity';
export type MessageStatus = 'received' | 'pending' | 'sent' | 'delivered' | 'read' | 'failed';

export interface Message extends RecordModel {
	conversation: string;
	direction: Direction;
	sender_type: 'contact' | 'user' | 'ai' | 'system';
	sender_user: string;
	sender_ai: string;
	kind: string;
	body: string;
	attachments: string[];
	wa_message_id: string;
	status: MessageStatus;
	error: string;
	meta: Record<string, unknown> | null;
	/** Text of an inbound voice note, when transcription is set up. */
	transcript?: string;
	expand?: { sender_user?: User; sender_ai?: AIAgent };
}

export interface Template extends RecordModel {
	inbox: string;
	name: string;
	language: string;
	category: string;
	status: string;
	components: { type: string; format?: string; text?: string }[] | null;
}

export interface AIAgent extends RecordModel {
	name: string;
	enabled: boolean;
	provider: string;
	model: string;
	effort: '' | 'low' | 'medium' | 'high' | 'xhigh' | 'max';
	instructions: string;
	guardrails: string;
	builtin_tools: string[] | null;
	tools: string[];
	mode: 'auto_reply' | 'draft';
	max_steps: number;
	max_replies_per_run: number;
	max_ai_turns: number;
	handoff_assignee: string;
	knowledge: '' | 'off' | 'tool' | 'auto';
	see_images: boolean;
}

export interface AIProvider extends RecordModel {
	name: string;
	kind: 'anthropic' | 'openai_compat';
	base_url: string;
	refusal_fallbacks: boolean;
}

export interface AITool extends RecordModel {
	name: string;
	description: string;
	method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
	url: string;
	params_schema: unknown;
	requires_approval: boolean;
	timeout_ms: number;
	enabled: boolean;
}

export type RunStatus =
	| 'queued'
	| 'running'
	| 'awaiting_approval'
	| 'completed'
	| 'handed_off'
	| 'failed'
	| 'refused'
	| 'skipped';

export interface AIRun extends RecordModel {
	agent: string;
	conversation: string;
	trigger: string;
	status: RunStatus;
	model: string;
	stop_reason: string;
	input_tokens: number;
	output_tokens: number;
	cache_read_tokens: number;
	cache_write_tokens: number;
	steps: number;
	replies: number;
	error: string;
	started_at: string;
	finished_at: string;
	expand?: { agent?: AIAgent; conversation?: Conversation };
}

export interface AIRunStep extends RecordModel {
	run: string;
	seq: number;
	kind: 'llm_call' | 'tool_call' | 'tool_result' | 'approval' | 'handoff' | 'note' | 'error' | 'retrieval';
	name: string;
	tool_use_id: string;
	input: unknown;
	output: unknown;
	is_error: boolean;
	approval: '' | 'pending' | 'approved' | 'declined';
	duration_ms: number;
	input_tokens: number;
	output_tokens: number;
}

/** BUILTIN_TOOLS mirrors internal/agents: name and what it does. */
export const BUILTIN_TOOLS: { name: string; label: string; default: boolean }[] = [
	{ name: 'send_reply', label: 'Send WhatsApp replies', default: true },
	{ name: 'add_private_note', label: 'Add private notes', default: true },
	{ name: 'handoff_to_human', label: 'Hand off to a human (always on)', default: true },
	{ name: 'resolve_conversation', label: 'Resolve the conversation', default: true },
	{ name: 'set_status', label: 'Set status open / pending', default: false },
	{ name: 'add_tags', label: 'Add tags', default: true },
	{ name: 'remove_tags', label: 'Remove tags', default: false },
	{ name: 'get_contact', label: 'Read contact details', default: true },
	{ name: 'update_contact', label: 'Edit contact name, email, notes', default: false },
	{ name: 'get_conversation_history', label: 'Read older messages', default: true },
	{ name: 'list_previous_conversations', label: 'List earlier conversations', default: true }
];

export const CLAUDE_MODELS = ['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5'];

export const RUN_STATUS_LABEL: Record<RunStatus, string> = {
	queued: 'Queued',
	running: 'Running',
	awaiting_approval: 'Waiting for approval',
	completed: 'Completed',
	handed_off: 'Handed off',
	failed: 'Failed',
	refused: 'Refused',
	skipped: 'Skipped'
};

export interface Settings extends RecordModel {
	ai_enabled: boolean;
	default_ai_agent: string;
	workspace_instructions: string;
	embedding_provider: string;
	embedding_model: string;
	embedding_dimensions: number;
	copilot_provider: string;
	copilot_model: string;
	transcription_provider: string;
	transcription_model: string;
}

export const SETTINGS_ID = 'pdsettings00001';

/* Automations: mirror internal/automation. */

export type Trigger =
	| 'conversation.created'
	| 'message.incoming'
	| 'message.outgoing'
	| 'conversation.status_changed'
	| 'conversation.assigned'
	| 'ai.handoff'
	| 'time.no_reply'
	| 'time.idle';

export interface RuleCondition {
	field: string;
	op: string;
	value: string;
}
export interface RuleGroup {
	logic: 'all' | 'any';
	rules: RuleCondition[];
}
export interface RuleConditions {
	logic: 'all' | 'any';
	groups: RuleGroup[];
}
export interface RuleAction {
	type: string;
	value: string;
}

export interface AutomationRule extends RecordModel {
	name: string;
	description: string;
	enabled: boolean;
	trigger: Trigger;
	trigger_minutes: number;
	conditions: RuleConditions | null;
	actions: RuleAction[] | null;
	mode: 'all' | 'first_match' | '';
	position: number;
}

export interface AutomationRun extends RecordModel {
	rule: string;
	conversation: string;
	event: string;
	matched: boolean;
	actions_result: { type: string; ok: boolean; detail?: string }[] | null;
	error: string;
	anchor: string;
	expand?: { rule?: AutomationRule; conversation?: Conversation };
}

export const TRIGGERS: { value: Trigger; label: string; minutes?: boolean }[] = [
	{ value: 'message.incoming', label: 'A customer sends a message' },
	{ value: 'conversation.created', label: 'A conversation starts' },
	{ value: 'message.outgoing', label: 'A reply is sent' },
	{ value: 'conversation.status_changed', label: 'The status changes' },
	{ value: 'conversation.assigned', label: 'The assignee changes' },
	{ value: 'ai.handoff', label: 'The AI hands off to a human' },
	{ value: 'time.no_reply', label: 'The customer has waited N minutes for a reply', minutes: true },
	{ value: 'time.idle', label: 'Nobody has written for N minutes', minutes: true }
];

export type FieldKind = 'text' | 'bool' | 'number' | 'tags' | 'status' | 'user' | 'inbox' | 'kind';

export const RULE_FIELDS: { value: string; label: string; kind: FieldKind }[] = [
	{ value: 'message.text', label: 'Message text', kind: 'text' },
	{ value: 'message.kind', label: 'Message type', kind: 'kind' },
	{ value: 'contact.name', label: 'Contact name', kind: 'text' },
	{ value: 'contact.phone', label: 'Contact phone', kind: 'text' },
	{ value: 'contact.has_phone', label: 'Contact has a phone number', kind: 'bool' },
	{ value: 'conversation.inbox', label: 'Inbox', kind: 'inbox' },
	{ value: 'conversation.status', label: 'Status', kind: 'status' },
	{ value: 'conversation.assignee', label: 'Assignee', kind: 'user' },
	{ value: 'conversation.tags', label: 'Tags', kind: 'tags' },
	{ value: 'conversation.ai_paused', label: 'AI paused', kind: 'bool' },
	{ value: 'conversation.needs_human', label: 'Needs a human', kind: 'bool' },
	{ value: 'conversation.is_first_message', label: "Customer's first message", kind: 'bool' },
	{ value: 'conversation.minutes_since_last_inbound', label: 'Minutes since the customer wrote', kind: 'number' }
];

export const OPS_BY_KIND: Record<FieldKind, { value: string; label: string }[]> = {
	text: [
		{ value: 'contains', label: 'contains' },
		{ value: 'not_contains', label: 'does not contain' },
		{ value: 'equals', label: 'is' },
		{ value: 'not_equals', label: 'is not' },
		{ value: 'starts_with', label: 'starts with' },
		{ value: 'in', label: 'is one of (comma-separated)' },
		{ value: 'set', label: 'is set' },
		{ value: 'not_set', label: 'is empty' }
	],
	bool: [
		{ value: 'set', label: 'is yes' },
		{ value: 'not_set', label: 'is no' }
	],
	number: [
		{ value: 'gt', label: 'is more than' },
		{ value: 'lt', label: 'is less than' },
		{ value: 'equals', label: 'is' }
	],
	tags: [
		{ value: 'contains', label: 'has tag' },
		{ value: 'not_contains', label: 'does not have tag' },
		{ value: 'in', label: 'has any of (comma-separated)' },
		{ value: 'set', label: 'has any tag' },
		{ value: 'not_set', label: 'has no tags' }
	],
	status: [
		{ value: 'equals', label: 'is' },
		{ value: 'not_equals', label: 'is not' }
	],
	user: [
		{ value: 'equals', label: 'is' },
		{ value: 'not_equals', label: 'is not' },
		{ value: 'set', label: 'is assigned' },
		{ value: 'not_set', label: 'is unassigned' }
	],
	inbox: [
		{ value: 'equals', label: 'is' },
		{ value: 'not_equals', label: 'is not' }
	],
	kind: [
		{ value: 'equals', label: 'is' },
		{ value: 'not_equals', label: 'is not' }
	]
};

export const MESSAGE_KINDS = ['text', 'image', 'audio', 'video', 'document', 'sticker', 'location', 'contacts', 'interactive', 'button', 'template', 'unsupported'];

export type ActionValueKind = 'none' | 'agent' | 'user' | 'status' | 'tags' | 'text';

export const RULE_ACTIONS: { value: string; label: string; kind: ActionValueKind }[] = [
	{ value: 'run_ai_agent', label: 'Run an AI agent', kind: 'agent' },
	{ value: 'assign', label: 'Assign to', kind: 'user' },
	{ value: 'set_status', label: 'Set status', kind: 'status' },
	{ value: 'add_tags', label: 'Add tags', kind: 'tags' },
	{ value: 'remove_tags', label: 'Remove tags', kind: 'tags' },
	{ value: 'send_reply', label: 'Send a WhatsApp reply', kind: 'text' },
	{ value: 'add_note', label: 'Add a private note', kind: 'text' },
	{ value: 'handoff', label: 'Hand off to a human (pause AI, flag)', kind: 'none' },
	{ value: 'pause_ai', label: 'Pause the AI', kind: 'none' },
	{ value: 'resume_ai', label: 'Resume the AI', kind: 'none' }
];

/* Knowledge base: mirror internal/knowledge. */

export type IndexStatus = '' | 'pending' | 'indexing' | 'ready' | 'failed' | 'disabled';

export interface KnowledgeItem extends RecordModel {
	kind: 'snippet';
	title: string;
	content: string;
	enabled: boolean;
	agents: string[];
	index_status: IndexStatus;
	index_error: string;
	chunk_count: number;
	indexed_at: string;
}

export interface KnowledgeHit {
	chunk_id: number;
	item: string;
	title: string;
	heading: string;
	text: string;
	score: number;
	similarity: number;
	semantic: boolean;
	keyword: boolean;
}

export interface KnowledgeSearch {
	hits: KnowledgeHit[];
	semantic: boolean;
	warning?: string;
}

export interface KnowledgeStatus {
	configured: boolean;
	error?: string;
	model: string;
	dimensions: number;
	vectors: number;
	chunks: number;
	items: Partial<Record<IndexStatus, number>>;
}

export const KNOWLEDGE_MODES: { value: AIAgent['knowledge']; label: string; help: string }[] = [
	{ value: 'tool', label: 'Search tool', help: 'The agent searches the knowledge base when it needs to.' },
	{ value: 'auto', label: 'Search tool + automatic', help: "Also adds the best matches for the customer's latest message before the agent starts. Faster and more reliable answers; uses a few more tokens." },
	{ value: 'off', label: 'Off', help: 'The agent never reads the knowledge base.' }
];

/* Saved replies (canned responses). */

export interface CannedResponse extends RecordModel {
	title: string;
	shortcut: string;
	body: string;
	owner: string;
	add_tags: string[] | null;
	set_status: '' | Status;
}
