package logger

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func closingLine(t *testing.T, params Params, ctx context.Context, fields ...Field) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	newTestLogger(&buf, params).Warn(ClosingScope(ctx), "request", fields...)
	return parseLogEntry(t, buf.String())
}

func TestClosingScope_TheLineAfterTheWorkReturnsCarriesTheIDsItResolved(t *testing.T) {
	entry := WithScope(context.Background())
	_ = WithAttrs(entry, Attr("order_id", int64(11065)), Attr("order_uuid", "01a2"))

	line := closingLine(t, Params{}, entry)

	if line["order_id"] != float64(11065) || line["order_uuid"] != "01a2" {
		t.Fatalf("closing line must carry the ids resolved below, got %v", line)
	}
}

func TestClosingScope_AnInnerLineNeverReadsTheScope(t *testing.T) {
	entry := WithScope(context.Background())
	_ = WithAttrs(entry, Attr("order_id", int64(1)))

	var buf bytes.Buffer
	newTestLogger(&buf, Params{}).Info(entry, "inner")

	if _, carried := parseLogEntry(t, buf.String())["order_id"]; carried {
		t.Fatal("a line not marked as closing must not borrow an id another branch resolved")
	}
}

func TestClosingScope_AKeyResolvedWithTwoValuesNamesNeitherOnTheLine(t *testing.T) {
	entry := WithScope(context.Background())
	_ = WithAttrs(entry, Attr("order_id", int64(1)), Attr("seller_id", int64(2)))
	_ = WithAttrs(entry, Attr("order_id", int64(3)), Attr("seller_id", int64(2)))

	line := closingLine(t, Params{}, entry)

	if _, carried := line["order_id"]; carried {
		t.Fatalf("a batch over two orders is about neither, got %v", line)
	}
	if line["seller_id"] != float64(2) {
		t.Fatalf("a key resolved twice to the same value still names it, got %v", line)
	}
}

func TestClosingScope_OnlyScalarsAreRecordedSoNoValueIsComparedByReference(t *testing.T) {
	entry := WithScope(context.Background())
	type ref struct{ ID int64 }
	first, second := &ref{ID: 1}, &ref{ID: 1}
	_ = WithAttrs(entry, Attr("item_ids", []int64{1}), Attr("ref_id", first), Attr("err", fmt.Errorf("x")))
	_ = WithAttrs(entry, Attr("item_ids", []int64{1}), Attr("ref_id", second))

	line := closingLine(t, Params{}, entry)

	for _, key := range []string{"item_ids", "ref_id", "err"} {
		if _, carried := line[key]; carried {
			t.Errorf("%s is not a scalar id and must not rise, got %v", key, line)
		}
	}
}

func TestClosingScope_WhatTheLineAlreadySaysWinsOverTheScope(t *testing.T) {
	entry := WithScope(context.Background())
	_ = WithAttrs(entry, Attr("status", "buffered"), Attr("seller_id", int64(9)), Attr("marketplace", "shopee"))
	closing := WithAttrs(entry, Attr("marketplace", "mercadolivre"))
	extracted := Params{ContextExtractor: func(context.Context) []Field { return []Field{Attr("seller_id", int64(2))} }}

	line := closingLine(t, extracted, closing, Attr("status", 503))

	if line["status"] != float64(503) || line["seller_id"] != float64(2) || line["marketplace"] != "mercadolivre" {
		t.Fatalf("the line's own fields, context and extractor must win over the scope, got %v", line)
	}
}

func TestClosingScope_ScopeKeysPicksWhatRises(t *testing.T) {
	entry := WithScope(context.Background())
	_ = WithAttrs(entry, Attr("order_id", int64(1)), Attr("cnpj", "123"))
	onlyIDs := Params{ScopeKeys: func(key string) bool { return strings.HasSuffix(key, "_id") }}

	line := closingLine(t, onlyIDs, entry)

	if _, carried := line["cnpj"]; carried || line["order_id"] != float64(1) {
		t.Fatalf("only the keys ScopeKeys takes rise, got %v", line)
	}
}

func TestClosingScope_AValueGoesOnlyToTheNearestScope(t *testing.T) {
	request := WithScope(context.Background())
	firstCall, secondCall := WithScope(request), WithScope(request)
	_ = WithAttrs(firstCall, Attr("order_id", int64(1)))
	_ = WithAttrs(secondCall, Attr("order_id", int64(2)))

	if got := closingLine(t, Params{}, firstCall)["order_id"]; got != float64(1) {
		t.Fatalf("first call's line must name its own order, got %v", got)
	}
	if got := closingLine(t, Params{}, secondCall)["order_id"]; got != float64(2) {
		t.Fatalf("second call's line must name its own order, got %v", got)
	}
	if _, carried := closingLine(t, Params{}, request)["order_id"]; carried {
		t.Fatal("the request's own line must not take ids its calls recorded")
	}
}

func TestClosingScope_ConcurrentBranchesRecordSafely(t *testing.T) {
	entry := WithScope(context.Background())
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() { _ = WithAttrs(entry, Attr("order_id", int64(i)), Attr("seller_id", int64(2))) })
	}
	wg.Wait()

	line := closingLine(t, Params{}, entry)

	if _, carried := line["order_id"]; carried || line["seller_id"] != float64(2) {
		t.Fatalf("parallel branches over different orders name none of them, got %v", line)
	}
}

func TestClosingScope_WithoutAScopeTheLineIsUnchanged(t *testing.T) {
	ctx := WithAttrs(context.Background(), Attr("order_id", int64(1)))

	if got := closingLine(t, Params{}, ctx)["order_id"]; got != float64(1) {
		t.Fatalf("a context with no scope keeps its own attrs, got %v", got)
	}
}
