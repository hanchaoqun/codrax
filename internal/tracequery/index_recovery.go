package tracequery

import "context"

// BuildIndexFullFirst keeps complete context when it fits. Only a sole event
// limit on an explicit window permits a second read, from the same source set
// and with at most the refused budget. A nil retry uses the standard builder;
// callers with relation-aware fallbacks can supply their existing policy.
func BuildIndexFullFirst(ctx context.Context, path string, fullMaxEvents int, window BuildOptions, retry func(BuildOptions) (*Index, error)) (*Index, error) {
	full := BuildOptions{MaxEvents: fullMaxEvents}
	if !window.windowed() {
		return BuildIndexWithOptions(ctx, path, full)
	}
	version, versionErr := CaptureTraceSourceVersionContext(ctx, path)
	idx, err := BuildIndexWithOptions(ctx, path, full)
	limit := SoleIndexLimit(err)
	if limit == nil || limit.MaxEvents <= 0 {
		return idx, err
	}
	if versionErr != nil {
		return nil, versionErr
	}
	if err := version.ValidateContext(ctx, path); err != nil {
		return nil, err
	}
	if window.MaxEvents <= 0 || window.MaxEvents > limit.MaxEvents {
		window.MaxEvents = limit.MaxEvents
	}
	if retry == nil {
		idx, err = BuildIndexWithOptions(ctx, path, window)
	} else {
		idx, err = retry(window)
	}
	if check := version.ValidateContext(ctx, path); check != nil {
		return nil, check
	}
	return idx, err
}

// SoleIndexLimit recognizes a typed event-budget refusal. A joined physical/close/cancellation failure must not become a recoverable
// density error. Accept only a single, bounded unwrap chain; no error-text
// matching, and no traversal of cyclic or multi-cause error graphs.
func SoleIndexLimit(err error) *IndexEventLimitError {
	for depth := 0; err != nil && depth < 32; depth++ {
		if limit, ok := err.(*IndexEventLimitError); ok {
			return limit
		}
		switch wrapped := err.(type) {
		case interface{ Unwrap() []error }:
			causes := wrapped.Unwrap()
			if len(causes) != 1 {
				return nil
			}
			err = causes[0]
		case interface{ Unwrap() error }:
			err = wrapped.Unwrap()
		default:
			return nil
		}
	}
	return nil
}
