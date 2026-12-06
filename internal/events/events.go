// SPDX-License-Identifier: AGPL-3.0-or-later

// Package events carries conversation events (a message arrived, a status
// changed, the AI handed off …) to the automation engine through the job
// queue, so they survive restarts.
package events

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/jobs"
)

// Event names; automation rules trigger on these.
const (
	ConversationCreated       = "conversation.created"
	MessageIncoming           = "message.incoming"
	MessageOutgoing           = "message.outgoing"
	ConversationStatusChanged = "conversation.status_changed"
	ConversationAssigned      = "conversation.assigned"
	AIHandoff                 = "ai.handoff"
)

// Actors: who caused an event.
const (
	ActorContact    = "contact"
	ActorUser       = "user"
	ActorAI         = "ai"
	ActorAutomation = "automation"
	ActorSystem     = "system"
)

// JobKind is the job kind events are queued as.
const JobKind = "event"

// Event is one thing that happened to a conversation.
type Event struct {
	Name           string `json:"name"`
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id,omitempty"`
	Actor          string `json:"actor"`
	ActorID        string `json:"actor_id,omitempty"`
	// Depth counts how many automation or AI steps led to this event; the
	// engine stops at a limit so rules cannot loop.
	Depth int            `json:"depth,omitempty"`
	Data  map[string]any `json:"data,omitempty"`
}

// Emitter queues events. app may be a transaction.
type Emitter func(app core.App, e Event) error

// QueueEmitter returns an Emitter that queues events on q, one lane per
// conversation so they are handled in order.
func QueueEmitter(q *jobs.Queue) Emitter {
	return func(app core.App, e Event) error {
		_, err := q.Enqueue(app, JobKind, e, jobs.Options{Lane: "events:" + e.ConversationID})
		return err
	}
}

// Discard is an Emitter that drops events.
func Discard(core.App, Event) error { return nil }
