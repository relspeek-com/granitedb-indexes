package errors

import (
	"errors"
	"strings"
	"testing"
)

type testConf struct {
	Name string
}

type testSerializer struct {
	conf any
}

func (s testSerializer) Serialize() any {
	return s.conf
}

func TestNewAndSerializeRoundTrip(t *testing.T) {
	wrapped := ErrorConf{
		Type:  TypeValue,
		Level: LevelWarning,
		Msg:   "wrapped",
	}
	root := ErrorConf{
		Type:    TypeState,
		Level:   LevelError,
		Msg:     "root",
		Wrapped: []ErrorConf{wrapped},
	}

	err := New(root)
	if err == nil {
		t.Fatal("expected non-nil error")
	}
	if !IsGonatusError(err) {
		t.Fatal("expected gonatus error")
	}
	if !OfType(err, TypeState) {
		t.Fatal("expected TypeState")
	}
	if !strings.Contains(err.Error(), "root") {
		t.Fatalf("unexpected message: %q", err.Error())
	}

	conf, ok := Serialize(err).(ErrorConf)
	if !ok {
		t.Fatal("expected ErrorConf from Serialize")
	}
	if conf.Type != TypeState || conf.Msg != "root" {
		t.Fatalf("unexpected serialized root: %+v", conf)
	}
	if len(conf.Wrapped) != 1 || conf.Wrapped[0].Type != TypeValue {
		t.Fatalf("unexpected wrapped conf: %+v", conf.Wrapped)
	}
	if conf.Traceback == "" {
		t.Fatal("expected traceback for LevelError and above")
	}
}

func TestWrapUnwrapJoinIsAs(t *testing.T) {
	base := errors.New("base")
	wrapped := Wrap("ctx", "CtxWrapper", base)

	if Unwrap(wrapped) != base {
		t.Fatal("expected wrapped base error")
	}
	if Unwrap(base) != nil {
		t.Fatal("expected nil unwrap for std error without wrapper")
	}

	joined := Join(base, wrapped)
	if !Is(joined, base) {
		t.Fatal("expected Is(joined, base)=true")
	}

	var target interface{ Error() string }
	if !As(joined, &target) {
		t.Fatal("expected As to find an error")
	}
}

func TestTracebackAndNoTracebackPaths(t *testing.T) {
	plain := errors.New("plain")
	if got := Traceback(plain); got != "No traceback." {
		t.Fatalf("expected no traceback, got %q", got)
	}

	// Wrapper with empty message ensures wrapped error formatting branch is covered.
	wrapper := Wrap("", "Wrapper", plain)
	if got := Traceback(wrapper); got != "No traceback." {
		t.Fatalf("expected no traceback through wrapper, got %q", got)
	}
	if wrapper.Error() != plain.Error() {
		t.Fatalf("unexpected wrapper message: %q", wrapper.Error())
	}

	highLevel := New(ErrorConf{
		Type:  TypeUnknown,
		Level: LevelFatal,
		Msg:   "boom",
	})
	tb := Traceback(highLevel)
	if tb == "" || tb == "No traceback." {
		t.Fatalf("expected traceback for fatal error, got %q", tb)
	}
}

func TestSerializeNilAndOfTypeNonGonatus(t *testing.T) {
	if Serialize(errors.New("x")) != nil {
		t.Fatal("expected nil serialize for non-gonatus error")
	}
	if OfType(errors.New("x"), TypeValue) {
		t.Fatal("expected OfType false for non-gonatus error")
	}
}

func TestConvenienceConstructorsAndSourceWrapper(t *testing.T) {
	srcWithConf := testSerializer{conf: testConf{Name: "abc"}}
	srcNilConf := testSerializer{conf: nil}

	cases := []error{
		NewUnknownError(srcWithConf),
		NewNilError(srcWithConf, LevelWarning, "nil"),
		NewValueError(srcWithConf, LevelError, "bad value"),
		NewStateError(srcWithConf, LevelError, "bad state"),
		NewNotFoundError(srcWithConf, LevelWarning, "missing"),
		NewMisappError(srcWithConf, "misuse"),
		NewNotImplError(srcWithConf),
		NewSrcWrapper(srcNilConf, errors.New("plain")),
	}

	for i, err := range cases {
		if err == nil {
			t.Fatalf("case %d: expected error", i)
		}
		if !IsGonatusError(err) {
			t.Fatalf("case %d: expected gonatus error", i)
		}
		if strings.Contains(err.Error(), "Conf") {
			t.Fatalf("case %d: wrapper should serialize source without raw type suffix, got %q", i, err.Error())
		}
	}
}

func TestNew_WithProvidedTracebackAndWrappedPriority(t *testing.T) {
	conf := ErrorConf{
		Type:      TypeState,
		Level:     LevelInfo,
		Msg:       "outer",
		Traceback: "precomputed-trace",
		Wrapped: []ErrorConf{
			{Type: TypeValue, Level: LevelWarning, Msg: "first"},
			{Type: TypeUnknown, Level: LevelFatal, Msg: "second-ignored"},
		},
	}

	err := New(conf)
	if err == nil {
		t.Fatal("expected error")
	}

	// Branch: provided traceback should be preserved and mark traced=true.
	if got := Traceback(err); got != "precomputed-trace" {
		t.Fatalf("expected provided traceback, got %q", got)
	}

	// Branch: only first wrapped item is used.
	msg := err.Error()
	if !strings.Contains(msg, "first") || strings.Contains(msg, "second-ignored") {
		t.Fatalf("unexpected wrapped resolution in message: %q", msg)
	}
}
