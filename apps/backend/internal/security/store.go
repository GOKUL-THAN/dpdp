package security

import (
	"context"
)

type Store interface {
	ListResources(context.Context, string, string, string) ([]Resource, error)
	GetResource(context.Context, string, string, string) (Resource, error)
	CreateResource(context.Context, string, string, ResourceInput) (Resource, error)
	TransitionResource(context.Context, string, string, ResourceActionInput) (Resource, error)
	ListAccessRequests(context.Context, string, string) ([]AccessRequest, error)
	ListAccessAssignments(context.Context, string, string) ([]AccessAssignment, error)
	RequestAccess(context.Context, string, string, AccessRequestInput) (AccessRequest, error)
	ReviewAccess(context.Context, string, string, AccessReviewInput) (AccessRequest, error)
	RevokeAccess(context.Context, string, string, string, string, string) error
	HasRole(context.Context, string, string, string, string) (bool, error)
	IsTenantOwner(context.Context, string, string, string) (bool, error)
	CreateEvent(context.Context, string, string, SecurityEventInput) (SecurityEvent, error)
	ListEvents(context.Context, string, EventFilter) ([]SecurityEvent, error)
	AcknowledgeEvent(context.Context, string, string, EventAckInput) (SecurityEvent, error)
	ListAudit(context.Context, string, string, int) ([]SecurityAuditEvent, error)
}

type Tokenizer interface {
	Tokenize(context.Context, string, string) (TokenizeOutput, error)
	KeyStatus(context.Context) (map[string]interface{}, error)
}
