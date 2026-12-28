package logger

import "context"

// Params holds the configuration for creating a logger.
type Params struct {
	// AppName is the name of your application, used as a field in every log entry.
	AppName string
	// DebugLevel enables debug level logging when true.
	DebugLevel bool
	// ContextExtractor is an optional function called on every log to extract
	// additional fields from context. Useful for extracting values stored by
	// other libraries (e.g. trace_id from OpenTelemetry).
	ContextExtractor func(ctx context.Context) []Field
	// DowngradeError is optional and asked only by Error, with the line's first
	// error field; a line with none is not asked about. True writes the line at
	// info level instead, for failures the application does not count as its own.
	DowngradeError func(ctx context.Context, err error) bool
	// ScopeKeys is optional and names the keys a closing line takes from its scope; nil takes every key.
	ScopeKeys func(key string) bool
	// ErrorFields is optional and asked about every error field a call hands in; what it answers is written on the
	// same line, so a fact an error carries reaches the log whichever layer logs it.
	ErrorFields func(err error) []Field
	// OnError is optional and handed every line that ends at error level, after it is written, so a line
	// DowngradeError moved is never handed. It runs on the caller's goroutine, so it must not block.
	OnError func(ctx context.Context, line ErrorLine)
}

// New creates a new Logger backed by zap.
func New(params Params) Logger {
	return newLogger(params)
}

// NewNoop creates a no-op logger that discards all output. Useful for tests.
func NewNoop() Logger {
	return &noopLogger{}
}

// Logger defines the logging interface.
type Logger interface {
	Info(ctx context.Context, msg string, fields ...Field)
	Debug(ctx context.Context, msg string, fields ...Field)
	Warn(ctx context.Context, msg string, fields ...Field)
	Error(ctx context.Context, msg string, fields ...Field)
	Fatal(ctx context.Context, msg string, fields ...Field)
	Critical(ctx context.Context, msg string, fields ...Field)

	// Print and Printf exist for compatibility with libraries that require
	// a simple print-style logger (e.g. mysql, elasticsearch).
	Print(args ...any)
	Printf(msg string, v ...any)
}

type attrsKey struct{}

// WithAttrs returns a new context carrying the given fields.
// All logs using the returned context will include these fields.
// Fields accumulate: calling WithAttrs multiple times appends, never overwrites.
func WithAttrs(ctx context.Context, fields ...Field) context.Context {
	existing := attrsFromContext(ctx)
	merged := make([]Field, len(existing), len(existing)+len(fields))
	copy(merged, existing)
	merged = append(merged, fields...)
	recordInScope(ctx, fields)
	return context.WithValue(ctx, attrsKey{}, merged)
}

func attrsFromContext(ctx context.Context) []Field {
	fields, _ := ctx.Value(attrsKey{}).([]Field)
	return fields
}
