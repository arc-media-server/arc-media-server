package metadata

import "context"

type seasonProgressKey struct{}

// WithSeasonProgress reports a known set of seasons before a provider batch is requested.
func WithSeasonProgress(ctx context.Context, report func(string, []int)) context.Context {
	return context.WithValue(ctx, seasonProgressKey{}, report)
}
