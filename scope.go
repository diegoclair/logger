package logger

import (
	"context"
	"sync"

	"go.uber.org/zap/zapcore"
)

type scopeKey struct{}

type closingScopeKey struct{}

// A unit of work whose last line is written after its callees return, by a caller that never sees their contexts.
type scope struct {
	mu         sync.Mutex
	recorded   []Field
	position   map[string]int
	conflicted map[string]bool
}

// WithScope opens a scope at the entry of a unit of work: every WithAttrs below it also records into the
// nearest scope, for the line ClosingScope marks.
func WithScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, scopeKey{}, &scope{position: map[string]int{}, conflicted: map[string]bool{}})
}

// ClosingScope marks the context of the line written once the work below the nearest scope has returned: that
// line also carries each key the scope recorded with a single value, under whatever the line already says.
func ClosingScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, closingScopeKey{}, true)
}

func recordInScope(ctx context.Context, fields []Field) {
	s, opened := ctx.Value(scopeKey{}).(*scope)
	if !opened {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range fields {
		if !isScalar(f.zf) {
			continue
		}
		at, seen := s.position[f.zf.Key]
		if !seen {
			s.position[f.zf.Key] = len(s.recorded)
			s.recorded = append(s.recorded, f)
			continue
		}
		if !sameScalar(s.recorded[at].zf, f.zf) {
			s.conflicted[f.zf.Key] = true
		}
	}
}

func resolvedInScope(ctx context.Context, takes func(key string) bool) []Field {
	if closing, _ := ctx.Value(closingScopeKey{}).(bool); !closing {
		return nil
	}
	s, opened := ctx.Value(scopeKey{}).(*scope)
	if !opened {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	resolved := make([]Field, 0, len(s.recorded))
	for _, f := range s.recorded {
		if s.conflicted[f.zf.Key] || (takes != nil && !takes(f.zf.Key)) {
			continue
		}
		resolved = append(resolved, f)
	}
	return resolved
}

// Only a value compared by its bits can tell one id from two; a slice or a pointer never names one.
func isScalar(f zapcore.Field) bool {
	switch f.Type {
	case zapcore.StringType, zapcore.BoolType,
		zapcore.Int64Type, zapcore.Int32Type, zapcore.Int16Type, zapcore.Int8Type,
		zapcore.Uint64Type, zapcore.Uint32Type, zapcore.Uint16Type, zapcore.Uint8Type,
		zapcore.Float64Type, zapcore.Float32Type:
		return true
	}
	return false
}

func sameScalar(a, b zapcore.Field) bool {
	return a.Type == b.Type && a.Integer == b.Integer && a.String == b.String
}
