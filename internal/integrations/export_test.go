package integrations

import "context"

// FlushOnce runs a single poll of the due queue and sends what it read, so a test need not wait on Run.
func (r *Relay) FlushOnce(ctx context.Context) error {
	defer r.sending.Wait()
	return r.flush(ctx)
}
