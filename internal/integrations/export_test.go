package integrations

import "context"

// FlushOnce runs a single poll of the due queue, so a test need not wait on Run.
func (r *Relay) FlushOnce(ctx context.Context) error {
	return r.flush(ctx)
}
