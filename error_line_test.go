package logger

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

type handedLine struct {
	ctx  context.Context
	line ErrorLine
}

func newLoggerHanding(params Params) (*loggerImpl, *bytes.Buffer, *[]handedLine) {
	var buf bytes.Buffer
	handed := &[]handedLine{}
	params.AppName = "test-app"
	params.OnError = func(ctx context.Context, line ErrorLine) {
		*handed = append(*handed, handedLine{ctx: ctx, line: line})
	}
	return newTestLogger(&buf, params), &buf, handed
}

func TestOnErrorIsHandedTheLineWithItsContextMessageAndFirstError(t *testing.T) {
	type key struct{}
	l, _, handed := newLoggerHanding(Params{})
	ctx := context.WithValue(context.Background(), key{}, "of the caller")
	first := errors.New("first")

	l.Error(ctx, "error reading", Attr("id", 7), Err(first), Attr("cause", errors.New("second")))

	if len(*handed) != 1 {
		t.Fatalf("handed %d lines, want 1", len(*handed))
	}
	got := (*handed)[0]
	if got.line.Message != "error reading" || got.line.Err != first || got.ctx.Value(key{}) != "of the caller" {
		t.Fatalf("handed %+v", got)
	}
}

func TestOnErrorIsHandedACallWithNoError(t *testing.T) {
	l, _, handed := newLoggerHanding(Params{})

	l.Error(context.Background(), "gave up")

	if len(*handed) != 1 || (*handed)[0].line.Err != nil {
		t.Fatalf("handed %+v, want one line with no error", *handed)
	}
}

func TestOnErrorIsNotHandedALineBelowErrorNorOneDowngraded(t *testing.T) {
	l, _, handed := newLoggerHanding(Params{DowngradeError: func(context.Context, error) bool { return true }})

	l.Debug(context.Background(), "debug")
	l.Info(context.Background(), "info")
	l.Warn(context.Background(), "warn", Err(errors.New("expected")))
	l.Error(context.Background(), "the client left", Err(errors.New("cancelled")))

	if len(*handed) != 0 {
		t.Fatalf("handed %+v, want none", *handed)
	}
}

func TestOnErrorIsHandedACriticalLine(t *testing.T) {
	l, _, handed := newLoggerHanding(Params{})

	l.Critical(context.Background(), "corrupted")

	if len(*handed) != 1 {
		t.Fatalf("handed %d lines, want 1", len(*handed))
	}
}

func TestErrorLineAttrAnswersWhatTheWrittenLineShows(t *testing.T) {
	l, buf, handed := newLoggerHanding(Params{
		ContextExtractor: func(context.Context) []Field { return []Field{Attr("account_id", int64(7))} },
		ErrorFields:      func(error) []Field { return []Field{Attr("provider", "payments")} },
	})
	ctx := WithAttrs(context.Background(), Attr("job", "of the context"))

	l.Error(ctx, "job failed", Attr("job", "of the call"), Err(errors.New("refused")))

	line, written := (*handed)[0].line, parseLogEntry(t, buf.String())
	for _, key := range []string{"job", "account_id", "provider", "error"} {
		value, found := line.Attr(key)
		if !found {
			t.Fatalf("%s was written and not answered", key)
		}
		if number, isNumber := value.(int64); isNumber {
			value = float64(number)
		}
		if value != written[key] {
			t.Errorf("%s answered %v, the line shows %v", key, value, written[key])
		}
	}
	if value, found := line.Attr("nobody"); found {
		t.Fatalf("answered %v for a key the line never carried", value)
	}
}
