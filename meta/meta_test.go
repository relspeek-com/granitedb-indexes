package meta

import "testing"

type testSerializer struct {
	v any
}

func (s testSerializer) Serialize() any {
	return s.v
}

func TestMetaConstantsAndInterface(t *testing.T) {
	if CONF_SUFFIX != "Conf" {
		t.Fatalf("unexpected CONF_SUFFIX: %q", CONF_SUFFIX)
	}

	var _ Serializer = testSerializer{}

	var s Serializer = testSerializer{v: 42}
	if got := s.Serialize(); got != 42 {
		t.Fatalf("unexpected Serialize value: %v", got)
	}
}
