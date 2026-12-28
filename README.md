# logger

<p align="center">
  <b>Structured logging for Go — simple API, context-aware, backed by zap</b><br>
  One method per level. One field constructor. Context-propagated attributes.
  <br><br>
  <a href="https://github.com/diegoclair/logger/tags">
    <img src="https://img.shields.io/github/tag/diegoclair/logger.svg" alt="GitHub tag" />
  </a>
  <a href="https://pkg.go.dev/github.com/diegoclair/logger">
    <img src="https://pkg.go.dev/badge/github.com/diegoclair/logger.svg" alt="Go Reference" />
  </a>
  <a href="https://goreportcard.com/report/github.com/diegoclair/logger">
    <img src="https://goreportcard.com/badge/github.com/diegoclair/logger" alt="Go Report Card" />
  </a>
  <a href="https://opensource.org/licenses/MIT">
    <img src="https://img.shields.io/badge/License-MIT-yellow.svg" alt="License" />
  </a>
</p>

## Introduction

### Why

Go structured loggers typically hit you with one or both of these problems:

**Method proliferation** — libraries like zap (SugaredLogger) and logrus expose multiple variants per level:

```go
// zap SugaredLogger: Info, Infof, Infow, Infoln × 7 levels = 28 methods
sugar.Info("starting")
sugar.Infof("user %s logged in", email)
sugar.Infow("request", "method", "GET", "status", 200)
```

**Typed field constructors** — zap, slog, and zerolog require type-specific functions to build fields:

```go
// 15–20 constructors to learn: String, Int, Int64, Float64, Bool, Time, Duration, ...
zap.String("method", "GET"), zap.Int("status", 200), zap.Bool("cached", true)
slog.String("method", "GET"), slog.Int("status", 200), slog.Bool("cached", true)
```

### How

With `logger`, every level has a single method with variadic fields. A single `Attr` constructor handles all types via a type switch, dispatching to the same typed zap encoders under the hood:

```go
// ✅ One method per level, one field constructor
log.Info(ctx, "starting")
log.Info(ctx, fmt.Sprintf("user %s logged in", email))
log.Info(ctx, "request", logger.Attr("method", "GET"), logger.Attr("status", 200))
```

Context-propagated attributes flow down the call chain — add them once in middleware and every log in the request has them:

```go
// ✅ Middleware adds fields once
ctx = logger.WithAttrs(ctx, logger.Attr("request_id", reqID))

// ✅ All downstream logs automatically include request_id
log.Info(ctx, "processing")
```

## Install

```bash
go get github.com/diegoclair/logger
```

## Getting Started

### 1. Create a logger

```go
import "github.com/diegoclair/logger"

log := logger.New(logger.Params{
    AppName:    "my-service",
    DebugLevel: false,
})
```

### 2. Log with fields

```go
ctx := context.Background()

// Simple message
log.Info(ctx, "server started")

// With structured fields
log.Info(ctx, "user created",
    logger.Attr("user_id", "abc-123"),
    logger.Attr("email", "john@example.com"),
)

// With error
log.Error(ctx, "query failed", logger.Err(err))

// Formatted messages — use fmt.Sprintf when needed
log.Info(ctx, fmt.Sprintf("processed %d items in %s", count, elapsed))
```

### 3. Propagate attributes via context

Add fields to the context once and they appear in every subsequent log:

```go
func AuthMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        ctx := r.Context()
        ctx = logger.WithAttrs(ctx,
            logger.Attr("request_id", r.Header.Get("X-Request-ID")),
            logger.Attr("user_id", getUserID(r)),
        )
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}

func (s *service) CreateOrder(ctx context.Context, order Order) error {
    // This log automatically has request_id and user_id
    log.Info(ctx, "creating order", logger.Attr("order_id", order.ID))
    return nil
}
```

### 4. Extract fields from external context values (optional)

If other libraries store values in context (e.g. OpenTelemetry trace IDs), use `ContextExtractor`:

```go
log := logger.New(logger.Params{
    AppName: "my-service",
    ContextExtractor: func(ctx context.Context) []logger.Field {
        spanCtx := trace.SpanFromContext(ctx).SpanContext()
        if spanCtx.IsValid() {
            return []logger.Field{
                logger.Attr("trace_id", spanCtx.TraceID().String()),
            }
        }
        return nil
    },
})
```

### 5. Keep a failure you do not count as yours out of the error level (optional)

`DowngradeError` is asked by `Error` only, with the line's first error field, and true writes that line at info level:

```go
log := logger.New(logger.Params{
    AppName: "my-service",
    DowngradeError: func(ctx context.Context, err error) bool {
        return errors.Is(err, errExpectedByThisService)
    },
})
```

The logger knows nothing about what the function decides. Left nil, `Error` compares one pointer and pays nothing else.

### 6. Carry what the work resolved onto the line written after it (optional)

A middleware writes its request line after the handler returns, from a context that never sees the attributes the
handler added below it. Open a scope at the entry and mark the closing line's context:

```go
ctx := logger.WithScope(r.Context())
next.ServeHTTP(w, r.WithContext(ctx))   // a service calls logger.WithAttrs(ctx, logger.Attr("order_id", id))
log.Info(logger.ClosingScope(ctx), "request", logger.Attr("status", status)) // carries order_id
```

- `WithAttrs` records into the nearest scope only, so a scope opened per call keeps two calls of one request apart.
- Only scalar values are recorded (strings, numbers, bools); a key recorded with two different values is left out,
  since the work was about neither.
- Only a line logged with `ClosingScope` reads the scope; inner lines never borrow what another branch resolved.
- `Params.ScopeKeys` names the keys a closing line takes; nil takes every key.

### 7. Write what an error carries on every line that logs it (optional)

`ErrorFields` is asked about every error field a call hands in (`Err`, or `Attr` with an error value), and the fields
it answers join that line. The answer an error carries from a third party reaches the log whichever layer logs it,
without anyone copying it into fields by hand:

```go
log := logger.New(logger.Params{
    AppName: "my-service",
    ErrorFields: func(err error) []logger.Field {
        var refused *VendorRefusal
        if !errors.As(err, &refused) {
            return nil
        }
        return []logger.Field{logger.Attr("vendor_code", refused.Code)}
    },
})
```

Left nil, nothing is asked. The fields join right after the call's own, so the context's attributes win a repeated key.

### 8. Hear of every line written at error level (optional)

`OnError` is handed the line after it is written, with its level already settled: one `DowngradeError` moved to info is
never handed. `Attr` answers what the written line shows under a key, whichever source it came from:

```go
log := logger.New(logger.Params{
    AppName: "my-service",
    OnError: func(ctx context.Context, line logger.ErrorLine) {
        job, _ := line.Attr("job")
        select {
        case failures <- failure{Message: line.Message, Err: line.Err, Job: job}:
        default:
        }
    },
})
```

It runs on the goroutine that logged, so it hands the line over and returns.

### One value per key

A key a line receives from several sources is written once, and the later source wins: what a scope resolved, then
the call's own fields, then what `ErrorFields` answered, then the context's attributes from outer to inner, then `ContextExtractor`, then `AppName` and
the host. A scope's value never replaces anything the line already says.

## Architecture

```
logger
├── Logger      interface (Info, Debug, Warn, Error, Fatal, Critical, Print, Printf)
├── Params      configuration (AppName, DebugLevel, ContextExtractor, DowngradeError, ScopeKeys, ErrorFields, OnError)
├── ErrorLine   a line written at error level, as OnError receives it
├── Field       structured log field (created via Attr or Err)
├── Attr()      single field constructor — type switch dispatches to typed zap fields
├── Err()       error field constructor (key = "error")
├── WithAttrs() adds fields to context (immutable, accumulates) and records them into the nearest scope
├── WithScope() opens a scope at the entry of a unit of work
├── ClosingScope() marks the context of the line written after that work returns
├── New()       creates a zap-backed logger with colored JSON output (stdout + stderr)
└── NewNoop()   creates a no-op logger for tests
```

### Log Levels

| Method | Emitted `level` | Extra field | Stream | Description |
|--------|-----------------|-------------|--------|-------------|
| `Debug()` | `DEBUG` | — | stdout | Development diagnostics |
| `Info()` | `INFO` | — | stdout | Normal operations |
| `Warn()` | `WARN` | — | stderr | Unexpected but recoverable |
| `Error()` | `ERROR` | — | stderr | Failures requiring attention |
| `Critical()` | `ERROR` | `"critical": true` | stderr | Alerts |
| `Fatal()` | `ERROR` | `"fatal": true` | stderr | Unrecoverable, calls `os.Exit(1)` |

Only the four standard level strings ever reach the output. Log collectors
(Railway, Grafana/Loki, CloudWatch) recognize those and nothing else — a custom
`FATAL` or `CRITICAL` string is silently downgraded to INFO by most of them, so a
crash would be displayed as a normal message. `Fatal` and `Critical` are therefore
emitted as `ERROR` and identified by their own boolean field:

```json
{"time":"2026-01-01T00:00:00Z","level":"ERROR","msg":"cannot bind port","app":"my-service","fatal":true}
```

Filter them with `fatal:true` / `critical:true` in your log query.

### Output Streams

Warn and above are written to **stderr**, debug and info to **stdout**. Collectors
that infer severity from the stream (`stdout` = info, `stderr` = error) get the
right severity even when they do not parse the JSON payload.

```bash
./my-service 2>/dev/null   # only debug/info lines
./my-service 1>/dev/null   # only warn/error/critical/fatal lines
```

### `Attr()` Type Dispatch

`Attr` uses a type switch to select the most efficient zap encoder for each type. No reflection for primitives:

| Go Type | Zap Encoder |
|---------|-------------|
| `string` | `zap.String` |
| `int`, `int8`–`int64` | `zap.Int`, `zap.Int8`–`zap.Int64` |
| `uint`, `uint8`–`uint64` | `zap.Uint`, `zap.Uint8`–`zap.Uint64` |
| `float32`, `float64` | `zap.Float32`, `zap.Float64` |
| `bool` | `zap.Bool` |
| `time.Time` | `zap.Time` |
| `time.Duration` | `zap.Duration` |
| `[]byte` | `zap.Binary` |
| `error` | `zap.NamedError` |
| anything else | `zap.Any` (reflection fallback) |

## Design Decisions

### Why one `Attr()` instead of typed constructors?

- **Simpler API**: 2 exported functions (`Attr` + `Err`) instead of 15
- **Same encoders under the hood**: the type switch dispatches to the exact same typed zap constructors (`zap.String`, `zap.Int`, etc.)
- **Negligible overhead**: the `any` boxing + type switch costs a few nanoseconds per field; a full log write costs hundreds to thousands of ns

### Why context-based attributes instead of `logger.With()`?

- **No logger passing**: you don't need to thread a logger instance through every function — just use `context.Context`
- **Middleware-friendly**: add fields once in middleware, they flow to all handlers
- **Immutable and safe**: `WithAttrs` creates a new context, never mutates the original

### Why `ContextExtractor`?

Decouples the logger from external libraries. Instead of importing OpenTelemetry in the logger, you provide a callback that extracts what you need. The logger stays dependency-free, and you choose what context values become log fields.

## Contributing

Contributions are welcome!

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/my-feature`)
3. Commit your changes
4. Push to the branch (`git push origin feature/my-feature`)
5. Open a Pull Request

## License

[MIT](./LICENSE)
