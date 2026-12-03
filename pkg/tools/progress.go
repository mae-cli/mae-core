package tools

import "context"

type StepEvent struct {
	Kind string
	Key  string
	Name string
	Done bool
	Err  string
}

type reporterKey struct{}

func WithStepReporter(ctx context.Context, fn func(StepEvent)) context.Context {
	return context.WithValue(ctx, reporterKey{}, fn)
}

func report(ctx context.Context, ev StepEvent) {
	if fn, ok := ctx.Value(reporterKey{}).(func(StepEvent)); ok && fn != nil {
		fn(ev)
	}
}
