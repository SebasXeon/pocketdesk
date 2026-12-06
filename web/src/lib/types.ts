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
	kind: 'llm_call' | 'tool_call' | 'tool_result' | 'approval' | 'handoff' | 'note' | 'error';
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
}

export const SETTINGS_ID = 'pdsettings00001';
