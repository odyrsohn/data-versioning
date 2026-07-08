package saga

import "context"

type sagaIDContextKey struct{}

// WithSagaID attaches the saga id to ctx so a Step's own structured logs
// (e.g. the storage package's tier_purged event) can correlate back to the
// saga without widening the Step interface.
func WithSagaID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sagaIDContextKey{}, id)
}

// SagaIDFromContext returns the saga id attached by WithSagaID, if any.
func SagaIDFromContext(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(sagaIDContextKey{}).(string)
	return id, ok
}
