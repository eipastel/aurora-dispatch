package lines

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func TestEach(t *testing.T) {
	long := strings.Repeat("x", 200*1024)
	tests := []struct {
		name, in string
		max      int
		want     []string
		skipped  []int
	}{
		{"lines", "a\n\nb\r\nc", 10, []string{"a", "b", "c"}, nil},
		{"exactly max", "abc\r\nd\n", 3, []string{"abc", "d"}, nil},
		{"over max", "abcd\ne\n", 3, []string{"e"}, []int{5}},
		{"longer than the buffer", long + "\nok\n", 100 * 1024, []string{"ok"}, []int{len(long) + 1}},
		{"long and last", "ok\n" + long, 10, []string{"ok"}, []int{len(long)}},
		{"long but allowed", long + "\n", len(long), []string{long}, nil},
	}
	for _, tt := range tests {
		var got []string
		var skipped []int
		err := Each(strings.NewReader(tt.in), tt.max,
			func(line []byte) { got = append(got, string(line)) },
			func(size int) { skipped = append(skipped, size) })
		if err != nil || !slices.Equal(got, tt.want) || !slices.Equal(skipped, tt.skipped) {
			t.Errorf("%s: %d lines, skipped %v, err %v", tt.name, len(got), skipped, err)
		}
	}
}

func TestEachReturnsReadErrors(t *testing.T) {
	broken := errors.New("broken pipe")
	err := Each(io.MultiReader(strings.NewReader("a\n"), iotest.ErrReader(broken)), 10,
		func([]byte) {}, func(int) {})
	if !errors.Is(err, broken) {
		t.Errorf("err = %v", err)
	}
}
