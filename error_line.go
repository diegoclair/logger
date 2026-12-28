package logger

import (
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// ErrorLine is a line written at error level, as OnError receives it.
type ErrorLine struct {
	Message string
	// Err is the first error field of the call, nil where it had none.
	Err    error
	fields []zap.Field
}

// Attr reads the value the written line shows under key.
func (l ErrorLine) Attr(key string) (any, bool) {
	for i := len(l.fields) - 1; i >= 0; i-- {
		if l.fields[i].Key != key {
			continue
		}
		encoded := zapcore.NewMapObjectEncoder()
		l.fields[i].AddTo(encoded)
		value, written := encoded.Fields[key]
		return value, written
	}
	return nil, false
}

func findFirstError(fields []Field) error {
	for _, f := range fields {
		if err, isError := f.zf.Interface.(error); f.zf.Type == zapcore.ErrorType && isError {
			return err
		}
	}
	return nil
}
