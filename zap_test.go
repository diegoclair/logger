package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var ansiRegexZap = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func newTestLogger(buf *bytes.Buffer, params Params) *loggerImpl {
	return newTestLoggerSplit(buf, buf, params)
}

func newTestLoggerSplit(stdout, stderr io.Writer, params Params) *loggerImpl {
	if params.ContextExtractor == nil {
		params.ContextExtractor = func(ctx context.Context) []Field {
			return nil
		}
	}

	formatter := newCustomJSONFormatter(params)
	logger := zap.New(newCore(formatter, zap.DebugLevel, stdout, stderr), zap.AddCaller(), zap.AddCallerSkip(2))

	return &loggerImpl{
		params:    params,
		logger:    logger,
		formatter: formatter,
	}
}

func parseLogEntry(t *testing.T, output string) map[string]any {
	t.Helper()

	cleaned := ansiRegexZap.ReplaceAllString(strings.TrimSpace(output), "")
	var entry map[string]any
	if err := json.Unmarshal([]byte(cleaned), &entry); err != nil {
		t.Fatalf("output is not valid JSON: %v, output: %q", err, output)
	}
	return entry
}

func TestLoggerInfoProducesOutput(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Info(ctx, "hello world")

	output := buf.String()
	if output == "" {
		t.Fatal("expected output from Info, got empty string")
	}
	if !strings.Contains(output, "hello world") {
		t.Errorf("expected output to contain 'hello world', got %q", output)
	}
	if !strings.Contains(output, "INFO") {
		t.Errorf("expected output to contain 'INFO', got %q", output)
	}
}

func TestLoggerDebugProducesOutput(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app", DebugLevel: true})

	ctx := context.Background()
	l.Debug(ctx, "debug message")

	output := buf.String()
	if !strings.Contains(output, "debug message") {
		t.Errorf("expected output to contain 'debug message', got %q", output)
	}
	if !strings.Contains(output, "DEBUG") {
		t.Errorf("expected output to contain 'DEBUG', got %q", output)
	}
}

func TestLoggerWarnProducesOutput(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Warn(ctx, "warning message")

	output := buf.String()
	if !strings.Contains(output, "warning message") {
		t.Errorf("expected output to contain 'warning message', got %q", output)
	}
	if !strings.Contains(output, "WARN") {
		t.Errorf("expected output to contain 'WARN', got %q", output)
	}
}

func TestLoggerErrorProducesOutput(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Error(ctx, "error message")

	output := buf.String()
	if !strings.Contains(output, "error message") {
		t.Errorf("expected output to contain 'error message', got %q", output)
	}
	if !strings.Contains(output, "ERROR") {
		t.Errorf("expected output to contain 'ERROR', got %q", output)
	}
}

func TestLoggerCriticalProducesOutput(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Critical(ctx, "critical message")

	entry := parseLogEntry(t, buf.String())
	if !strings.Contains(entry["msg"].(string), "critical message") {
		t.Errorf("expected msg to contain 'critical message', got %v", entry["msg"])
	}
	if entry["level"] != "ERROR" {
		t.Errorf("expected level 'ERROR', got %v", entry["level"])
	}
	if entry[fieldCritical] != true {
		t.Errorf("expected %s=true, got %v", fieldCritical, entry[fieldCritical])
	}
}

func TestLogMapsFatalLevelToErrorWithMarker(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	l.log(context.Background(), zapcore.FatalLevel, "fatal message")

	entry := parseLogEntry(t, buf.String())
	if !strings.Contains(entry["msg"].(string), "fatal message") {
		t.Errorf("expected msg to contain 'fatal message', got %v", entry["msg"])
	}
	if entry["level"] != "ERROR" {
		t.Errorf("expected level 'ERROR', got %v", entry["level"])
	}
	if entry[fieldFatal] != true {
		t.Errorf("expected %s=true, got %v", fieldFatal, entry[fieldFatal])
	}
}

func TestStandardLevelsCarryNoCrashMarker(t *testing.T) {
	tests := []struct {
		name  string
		level zapcore.Level
	}{
		{"debug", zapcore.DebugLevel},
		{"info", zapcore.InfoLevel},
		{"warn", zapcore.WarnLevel},
		{"error", zapcore.ErrorLevel},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			l := newTestLogger(&buf, Params{AppName: "test-app"})

			l.log(context.Background(), tt.level, "message")

			entry := parseLogEntry(t, buf.String())
			if entry["level"] != tt.level.CapitalString() {
				t.Errorf("expected level %q, got %v", tt.level.CapitalString(), entry["level"])
			}
			if _, exists := entry[fieldFatal]; exists {
				t.Errorf("expected no %s field, got %v", fieldFatal, entry[fieldFatal])
			}
			if _, exists := entry[fieldCritical]; exists {
				t.Errorf("expected no %s field, got %v", fieldCritical, entry[fieldCritical])
			}
		})
	}
}

func TestCoreRoutesLevelsBetweenStreams(t *testing.T) {
	tests := []struct {
		name     string
		logFunc  func(l *loggerImpl, ctx context.Context)
		toStderr bool
	}{
		{"debug", func(l *loggerImpl, ctx context.Context) { l.Debug(ctx, "routed") }, false},
		{"info", func(l *loggerImpl, ctx context.Context) { l.Info(ctx, "routed") }, false},
		{"warn", func(l *loggerImpl, ctx context.Context) { l.Warn(ctx, "routed") }, true},
		{"error", func(l *loggerImpl, ctx context.Context) { l.Error(ctx, "routed") }, true},
		{"critical", func(l *loggerImpl, ctx context.Context) { l.Critical(ctx, "routed") }, true},
		{"fatal", func(l *loggerImpl, ctx context.Context) {
			l.log(ctx, zapcore.FatalLevel, "routed")
		}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			l := newTestLoggerSplit(&stdout, &stderr, Params{AppName: "test-app", DebugLevel: true})

			tt.logFunc(l, context.Background())

			wrote, silent := &stdout, &stderr
			if tt.toStderr {
				wrote, silent = &stderr, &stdout
			}
			if !strings.Contains(wrote.String(), "routed") {
				t.Errorf("expected the log line on the expected stream, got %q", wrote.String())
			}
			if silent.Len() != 0 {
				t.Errorf("expected the other stream to stay empty, got %q", silent.String())
			}
		})
	}
}

const fatalSubprocessEnv = "LOGGER_TEST_FATAL_SUBPROCESS"

func TestFatalExitsWithStatusOne(t *testing.T) {
	if os.Getenv(fatalSubprocessEnv) == "1" {
		ctx := context.Background()
		log := New(Params{AppName: "subprocess-app"})
		log.Info(ctx, "info line")
		log.Fatal(ctx, "fatal line")
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=TestFatalExitsWithStatusOne")
	cmd.Env = append(os.Environ(), fatalSubprocessEnv+"=1")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected the subprocess to fail, got %v (stderr: %q)", err, stderr.String())
	}
	if exitErr.ExitCode() != 1 {
		t.Errorf("expected exit code 1, got %d", exitErr.ExitCode())
	}

	outLines := ansiRegexZap.ReplaceAllString(stdout.String(), "")
	errLines := ansiRegexZap.ReplaceAllString(stderr.String(), "")

	if !strings.Contains(outLines, "info line") {
		t.Errorf("expected the info line on stdout, got %q", outLines)
	}
	if strings.Contains(outLines, "fatal line") {
		t.Errorf("expected no fatal line on stdout, got %q", outLines)
	}
	if !strings.Contains(errLines, "fatal line") {
		t.Fatalf("expected the fatal line on stderr, got %q", errLines)
	}

	entry := parseLogEntry(t, errLines)
	if entry["level"] != "ERROR" {
		t.Errorf("expected level 'ERROR', got %v", entry["level"])
	}
	if entry[fieldFatal] != true {
		t.Errorf("expected %s=true, got %v", fieldFatal, entry[fieldFatal])
	}
}

func TestLoggerWithDirectFields(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Info(ctx, "with fields", Attr("user", "john"), Attr("age", 30))

	output := buf.String()
	if !strings.Contains(output, "user") {
		t.Errorf("expected output to contain 'user', got %q", output)
	}
	if !strings.Contains(output, "john") {
		t.Errorf("expected output to contain 'john', got %q", output)
	}
	if !strings.Contains(output, "age") {
		t.Errorf("expected output to contain 'age', got %q", output)
	}
}

func TestLoggerWithContextAttrs(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	ctx = WithAttrs(ctx, Attr("request_id", "req-123"))
	l.Info(ctx, "with context")

	output := buf.String()
	if !strings.Contains(output, "request_id") {
		t.Errorf("expected output to contain 'request_id', got %q", output)
	}
	if !strings.Contains(output, "req-123") {
		t.Errorf("expected output to contain 'req-123', got %q", output)
	}
}

func TestLoggerWithAccumulatedContextAttrs(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	ctx = WithAttrs(ctx, Attr("field1", "val1"))
	ctx = WithAttrs(ctx, Attr("field2", "val2"))
	l.Info(ctx, "accumulated")

	output := buf.String()
	if !strings.Contains(output, "field1") {
		t.Errorf("expected output to contain 'field1', got %q", output)
	}
	if !strings.Contains(output, "field2") {
		t.Errorf("expected output to contain 'field2', got %q", output)
	}
}

func TestLoggerWithContextExtractor(t *testing.T) {
	var buf bytes.Buffer

	type traceIDKey struct{}
	extractor := func(ctx context.Context) []Field {
		if traceID, ok := ctx.Value(traceIDKey{}).(string); ok {
			return []Field{Attr("trace_id", traceID)}
		}
		return nil
	}

	l := newTestLogger(&buf, Params{
		AppName:          "test-app",
		ContextExtractor: extractor,
	})

	ctx := context.WithValue(context.Background(), traceIDKey{}, "trace-abc-123")
	l.Info(ctx, "traced request")

	output := buf.String()
	if !strings.Contains(output, "trace_id") {
		t.Errorf("expected output to contain 'trace_id', got %q", output)
	}
	if !strings.Contains(output, "trace-abc-123") {
		t.Errorf("expected output to contain 'trace-abc-123', got %q", output)
	}
}

func TestLoggerContextExtractorReturnsNil(t *testing.T) {
	var buf bytes.Buffer

	extractor := func(ctx context.Context) []Field {
		return nil
	}

	l := newTestLogger(&buf, Params{
		AppName:          "test-app",
		ContextExtractor: extractor,
	})

	ctx := context.Background()
	l.Info(ctx, "no extracted fields")

	output := buf.String()
	if !strings.Contains(output, "no extracted fields") {
		t.Errorf("expected output to contain 'no extracted fields', got %q", output)
	}
}

func TestLoggerCombinesAllFieldSources(t *testing.T) {
	var buf bytes.Buffer

	extractor := func(ctx context.Context) []Field {
		return []Field{Attr("extracted", "from-ctx")}
	}

	l := newTestLogger(&buf, Params{
		AppName:          "test-app",
		ContextExtractor: extractor,
	})

	ctx := context.Background()
	ctx = WithAttrs(ctx, Attr("ctx_field", "ctx-val"))
	l.Info(ctx, "combined", Attr("direct_field", "direct-val"))

	output := buf.String()
	// Direct field
	if !strings.Contains(output, "direct_field") {
		t.Errorf("expected output to contain 'direct_field', got %q", output)
	}
	// Context attr field
	if !strings.Contains(output, "ctx_field") {
		t.Errorf("expected output to contain 'ctx_field', got %q", output)
	}
	// Extracted field
	if !strings.Contains(output, "extracted") {
		t.Errorf("expected output to contain 'extracted', got %q", output)
	}
	// App name as default field
	if !strings.Contains(output, "test-app") {
		t.Errorf("expected output to contain 'test-app', got %q", output)
	}
}

func TestLoggerPrint(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	l.Print("simple", " ", "message")

	output := buf.String()
	if !strings.Contains(output, "simple message") {
		t.Errorf("expected output to contain 'simple message', got %q", output)
	}
}

func TestLoggerPrintf(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	l.Printf("hello %s, age %d", "world", 42)

	output := buf.String()
	if !strings.Contains(output, "hello world, age 42") {
		t.Errorf("expected output to contain 'hello world, age 42', got %q", output)
	}
}

func TestLoggerPrintUsesInfoLevel(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	l.Print("test")

	output := buf.String()
	if !strings.Contains(output, "INFO") {
		t.Errorf("expected Print to use INFO level, got %q", output)
	}
}

func TestLoggerPrintfUsesInfoLevel(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	l.Printf("test %d", 1)

	output := buf.String()
	if !strings.Contains(output, "INFO") {
		t.Errorf("expected Printf to use INFO level, got %q", output)
	}
}

func TestLoggerAppNameAppearsInOutput(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "my-service"})

	ctx := context.Background()
	l.Info(ctx, "testing app name")

	output := buf.String()
	if !strings.Contains(output, "my-service") {
		t.Errorf("expected output to contain 'my-service', got %q", output)
	}
}

func TestLoggerNoAppName(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{})

	ctx := context.Background()
	l.Info(ctx, "no app name")

	output := buf.String()
	if !strings.Contains(output, "no app name") {
		t.Errorf("expected output to contain 'no app name', got %q", output)
	}
	// Should not have an "app" field
	if strings.Contains(output, `"app"`) {
		t.Errorf("expected output to not contain 'app' field when AppName is empty, got %q", output)
	}
}

func TestLoggerOutputContainsTimestamp(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Info(ctx, "timestamp check")

	output := buf.String()
	if !strings.Contains(output, "time") {
		t.Errorf("expected output to contain 'time' field, got %q", output)
	}
}

func TestLoggerOutputContainsCaller(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Info(ctx, "caller check")

	output := buf.String()
	if !strings.Contains(output, "file") {
		t.Errorf("expected output to contain 'file' field, got %q", output)
	}
}

func TestLoggerWithNoFields(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Info(ctx, "bare message")

	output := buf.String()
	if !strings.Contains(output, "bare message") {
		t.Errorf("expected output to contain 'bare message', got %q", output)
	}
}

func TestLoggerEmptyMessage(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Info(ctx, "")

	output := buf.String()
	if output == "" {
		t.Error("expected some output even with empty message")
	}
}

func TestLevelCriticalConstant(t *testing.T) {
	if LevelCritical != zapcore.Level(60) {
		t.Errorf("expected LevelCritical to be 60, got %d", LevelCritical)
	}
}

func TestNewLoggerDefaultContextExtractor(t *testing.T) {
	// When ContextExtractor is nil, newLogger should set a default that returns nil
	l := newLogger(Params{AppName: "test"})
	if l.params.ContextExtractor == nil {
		t.Error("expected non-nil default ContextExtractor")
	}

	result := l.params.ContextExtractor(context.Background())
	if result != nil {
		t.Errorf("expected default extractor to return nil, got %v", result)
	}
}

func TestColorWriterWrite(t *testing.T) {
	var buf bytes.Buffer
	formatter := newCustomJSONFormatter(Params{AppName: "test"})

	cw := &colorWriter{
		w:         &buf,
		formatter: formatter,
	}

	// Write valid JSON that the formatter can process
	input := `{"level":"INFO","msg":"test message"}` + "\n"
	n, err := cw.Write([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n == 0 {
		t.Error("expected non-zero bytes written")
	}

	output := buf.String()
	if !strings.Contains(output, "test message") {
		t.Errorf("expected output to contain 'test message', got %q", output)
	}
}

func TestColorWriterInvalidJSON(t *testing.T) {
	var buf bytes.Buffer
	formatter := newCustomJSONFormatter(Params{AppName: "test"})

	cw := &colorWriter{
		w:         &buf,
		formatter: formatter,
	}

	input := "not valid json"
	n, err := cw.Write([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n == 0 {
		t.Error("expected non-zero bytes written")
	}
	// Should pass through the original string when JSON parse fails
	if buf.String() != "not valid json" {
		t.Errorf("expected passthrough of invalid JSON, got %q", buf.String())
	}
}

func TestLoggerMultipleLogCalls(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app"})

	ctx := context.Background()
	l.Info(ctx, "first")
	l.Info(ctx, "second")
	l.Info(ctx, "third")

	output := buf.String()
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) != 3 {
		t.Errorf("expected 3 lines of output, got %d: %q", len(lines), output)
	}
}

func TestLoggerOutputIsValidJSON(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{})

	ctx := context.Background()
	l.Info(ctx, "json check", Attr("key", "value"))

	output := strings.TrimSpace(buf.String())
	// Strip ANSI color codes before JSON parsing since the formatter colorizes the level
	cleaned := ansiRegexZap.ReplaceAllString(output, "")
	var parsed map[string]any
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		t.Errorf("output is not valid JSON: %v, output: %q", err, output)
	}
	if parsed["key"] != "value" {
		t.Errorf("expected key='value', got %v", parsed["key"])
	}
}

var errExpected = errors.New("expected failure")

func TestDowngradeErrorMovesTheLineToInfoAndOutOfStderr(t *testing.T) {
	var stdout, stderr bytes.Buffer
	l := newTestLoggerSplit(&stdout, &stderr, Params{AppName: "test-app",
		DowngradeError: func(context.Context, error) bool { return true }})

	l.Error(context.Background(), "the line", Err(errExpected))

	if stderr.Len() != 0 {
		t.Errorf("a downgraded line reached stderr: %q", stderr.String())
	}
	entry := parseLogEntry(t, stdout.String())
	if entry["level"] != "INFO" {
		t.Errorf("expected INFO, got %v", entry["level"])
	}
	if entry["error"] != errExpected.Error() {
		t.Errorf("the downgraded line lost its error: %v", entry["error"])
	}
}

func TestDowngradeErrorAnsweringFalseKeepsTheLineAtError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	l := newTestLoggerSplit(&stdout, &stderr, Params{AppName: "test-app",
		DowngradeError: func(context.Context, error) bool { return false }})

	l.Error(context.Background(), "the line", Err(errExpected))

	if stdout.Len() != 0 {
		t.Errorf("an error line reached stdout: %q", stdout.String())
	}
	if entry := parseLogEntry(t, stderr.String()); entry["level"] != "ERROR" {
		t.Errorf("expected ERROR, got %v", entry["level"])
	}
}

func TestDowngradeErrorIsAskedWithTheLinesContextAndItsFirstError(t *testing.T) {
	type key struct{}
	var askedCtx context.Context
	var askedErrs []error
	l := newTestLogger(&bytes.Buffer{}, Params{AppName: "test-app",
		DowngradeError: func(ctx context.Context, err error) bool {
			askedCtx, askedErrs = ctx, append(askedErrs, err)
			return false
		}})

	ctx := context.WithValue(context.Background(), key{}, "the line's")
	l.Error(ctx, "the line", Attr("order", 1), Err(errExpected), Err(errors.New("a second one")))

	if len(askedErrs) != 1 || !errors.Is(askedErrs[0], errExpected) {
		t.Fatalf("expected one question about the first error, got %v", askedErrs)
	}
	if askedCtx != ctx {
		t.Error("the question did not carry the line's context")
	}
}

func TestDowngradeErrorIsNotAskedAboutALineWithNoError(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app", DowngradeError: func(context.Context, error) bool {
		t.Error("asked about a line that carries no error")
		return true
	}})

	l.Error(context.Background(), "the line", Attr("order", 1), Err(nil))

	if entry := parseLogEntry(t, buf.String()); entry["level"] != "ERROR" {
		t.Errorf("expected ERROR, got %v", entry["level"])
	}
}

func TestDowngradeErrorIsAskedByErrorAlone(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app", DowngradeError: func(context.Context, error) bool {
		t.Error("asked by a level other than Error")
		return true
	}})

	ctx := context.Background()
	l.Debug(ctx, "line", Err(errExpected))
	l.Info(ctx, "line", Err(errExpected))
	l.Warn(ctx, "line", Err(errExpected))
	l.Critical(ctx, "line", Err(errExpected))
}

func TestADowngradedLineKeepsTheCallerAndTheContextFields(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app",
		ContextExtractor: func(context.Context) []Field { return []Field{Attr("extracted", "yes")} },
		DowngradeError:   func(context.Context, error) bool { return true }})

	l.Error(context.Background(), "the line", Err(errExpected))

	entry := parseLogEntry(t, buf.String())
	if file, _ := entry["file"].(string); !strings.Contains(file, "zap_test.go") {
		t.Errorf("the line lost its caller: %v", entry["file"])
	}
	if entry["extracted"] != "yes" {
		t.Errorf("the line lost its context fields: %v", entry)
	}
}

func TestErrorLevelCostsNoAllocationWithOrWithoutTheFunction(t *testing.T) {
	fields := []Field{Attr("order", 1), Err(errExpected)}
	for name, params := range map[string]Params{
		"without": {AppName: "test-app"},
		"with":    {AppName: "test-app", DowngradeError: func(context.Context, error) bool { return false }},
	} {
		l := newTestLogger(&bytes.Buffer{}, params)
		allocs := testing.AllocsPerRun(100, func() { l.resolveErrorLevel(context.Background(), fields) })
		if allocs != 0 {
			t.Errorf("%s the function: %v allocations", name, allocs)
		}
	}
}

type vendorAnswerError struct{ code string }

func (e vendorAnswerError) Error() string { return "vendor refused: " + e.code }

func vendorCode(err error) []Field {
	var answer vendorAnswerError
	if !errors.As(err, &answer) {
		return nil
	}
	return []Field{Attr("vendor_code", answer.code)}
}

func TestErrorFieldsWritesWhatAnErrorCarriesOnItsLine(t *testing.T) {
	var buf bytes.Buffer
	l := newTestLogger(&buf, Params{AppName: "test-app", ErrorFields: vendorCode})

	l.Warn(context.Background(), "the line", Err(fmt.Errorf("charging: %w", vendorAnswerError{code: "card_declined"})))

	entry := parseLogEntry(t, buf.String())
	if entry["vendor_code"] != "card_declined" {
		t.Errorf("the error's own field is missing: %v", entry)
	}
	if entry["error"] != "charging: vendor refused: card_declined" {
		t.Errorf("the error itself changed: %v", entry["error"])
	}
}

func TestErrorFieldsIsAskedAboutEveryErrorFieldAndNothingElse(t *testing.T) {
	var asked []error
	l := newTestLogger(&bytes.Buffer{}, Params{AppName: "test-app", ErrorFields: func(err error) []Field {
		asked = append(asked, err)
		return nil
	}})
	second := errors.New("a second one")

	l.Info(context.Background(), "the line", Attr("order", 1), Err(errExpected), Attr("cause", second))

	if len(asked) != 2 || asked[0] != errExpected || asked[1] != second {
		t.Fatalf("expected one question per error field, got %v", asked)
	}
}

func TestErrorFieldsAnsweringNothingLeavesTheLineAsItWas(t *testing.T) {
	var with, without bytes.Buffer
	newTestLogger(&with, Params{AppName: "test-app", ErrorFields: vendorCode}).
		Error(context.Background(), "the line", Err(errExpected))
	newTestLogger(&without, Params{AppName: "test-app"}).Error(context.Background(), "the line", Err(errExpected))

	got, want := parseLogEntry(t, with.String()), parseLogEntry(t, without.String())
	for _, varies := range []string{"time", "file"} {
		delete(got, varies)
		delete(want, varies)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("an error carrying nothing changed the line: %v != %v", got, want)
	}
}
