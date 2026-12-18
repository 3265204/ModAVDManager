package contract

import (
	"reflect"
	"testing"
)

func TestGuestStatusRootAndOutput(t *testing.T) {
	want := "su 0 sh /data/local/tmp/watch.sh daemon; echo --modavd-status--; su 0 sh /data/local/tmp/watch.sh status"
	if got := WithGuestStatus("su 0 sh /data/local/tmp/watch.sh daemon", "/data/local/tmp/watch.sh"); got != want {
		t.Fatalf("command %q, want %q", got, want)
	}
	before, status := CutGuestStatus("started\r\n--modavd-status--\r\nwatchers: 42\r\nnote\r")
	if before != "started\r\n" || !reflect.DeepEqual(ParseGuestStatusLines(status), map[string]string{"watchers": "42", "note": ""}) {
		t.Fatalf("start=%q status=%q", before, status)
	}
	if got := Tail("abc世界", 4); got != "界" {
		t.Fatalf("tail split a rune: %q", got)
	}
}

func TestOutputLines(t *testing.T) {
	cases := map[string][]string{
		"":             nil,
		"a":            {"a"},
		"a\r\nb\n":     {"a", "b"},
		"a\rb\r\n\nc":  {"a", "b", "", "c"},
		"x\n\n":        {"x", ""},
		"  k: v  \r\n": {"  k: v  "},
	}
	for in, want := range cases {
		if got := OutputLines(in); !reflect.DeepEqual(got, want) {
			t.Errorf("OutputLines(%q) = %q, want %q", in, got, want)
		}
	}
}
