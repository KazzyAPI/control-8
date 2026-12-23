// Package runtime is the driver interface the deploy flow talks to (D-30). Only drivers write to a target.
package runtime

import (
	"context"
	"fmt"
	"time"
)

// Object is one Kubernetes object as decoded JSON, the form client-go calls unstructured. Control 8 hands over every allowed kind as it
// was written, so there is no Go type per kind; the helpers in runtime/kubernetes read its fields.
type Object = map[string]any

// Stack identifies a stack and where it lives, which on Kubernetes is a namespace.
type Stack struct{ ID, Namespace string }

// Plan is what one revision applies: its rendered objects (K8S-026).
type Plan struct {
	Stack   Stack
	Objects []Object
}

// Driver is one runtime backend.
type Driver interface {
	// Precheck refuses a plan that cannot be applied, and writes nothing.
	Precheck(ctx context.Context, p Plan) error
	// NamespaceExists says whether the cluster already has this namespace.
	NamespaceExists(ctx context.Context, name string) (bool, error)
	// Apply writes every object of the plan.
	Apply(ctx context.Context, p Plan) (output string, err error)
	// Adopt labels objects that run already, without changing them; adopted is false when none of them exists (D-171).
	Adopt(ctx context.Context, p Plan) (output string, adopted bool, err error)
	// Prune deletes the stack's objects that are not in the plan. It never deletes PVCs (D-37).
	Prune(ctx context.Context, p Plan) (output string, err error)
	// Teardown deletes everything the stack owns except PVCs, and never the namespace (D-35, D-37).
	Teardown(ctx context.Context, s Stack) (output string, err error)
	// Watch observes the target until ctx ends (K8S-060, K8S-061).
	Watch(ctx context.Context, o WatchOptions) (Cache, error)
}

// WatchOptions configures Watch.
type WatchOptions struct {
	// Resync is the informer resync interval.
	Resync time.Duration
	// Poll is the list interval of the fallback for kinds that may not be watched (K8S-064).
	Poll time.Duration
	// Enqueue is called with the stack id on every change.
	Enqueue func(stackID string)
}

// Cache is the observed state held by the informers. Reading it never calls the API server (K8S-061).
type Cache interface {
	// Objects returns the cached workloads and pods labelled with the stack id. They are shared: do not change them.
	Objects(stackID string) []Object
	// Sync is "watching", or "polling" when a kind falls back to list polling.
	Sync() string
}

// Error carries the stable machine code stored in deployment.error, such as ownership_conflict or argo_managed.
type Error struct{ Code, Detail string }

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Detail) }
