package remote

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestIsNil verifies that only a missing value, or a nil pointer or function, counts as nil
func TestIsNil(t *testing.T) {

	check := func(name string, value any, expected bool) {
		t.Helper()
		require.Equal(t, expected, isNil(value), name)
	}

	check("nil", nil, true)
	check("nil pointer", (*bytes.Buffer)(nil), true)
	check("nil reader", io.Reader((*bytes.Buffer)(nil)), true)
	check("nil function", rtFunc(nil), true)

	check("pointer", &bytes.Buffer{}, false)
	check("pointer to a nil pointer", new(*bytes.Buffer), false)
	check("nil slice", []byte(nil), false)
	check("nil map", map[string]string(nil), false)
	check("empty string", "", false)
	check("zero", 0, false)
	check("struct", bytes.Buffer{}, false)
}
