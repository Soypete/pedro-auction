package eventlog

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type event struct {
	Seq  int    `json:"seq"`
	Type string `json:"type"`
}

func reopen(t *testing.T, path string) (*Log[event], []event) {
	t.Helper()
	l, evs, err := Open[event](path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, evs
}

func TestAppendThenReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "a.jsonl")
	l, evs := reopen(t, path)
	if len(evs) != 0 {
		t.Fatalf("new log has %d events", len(evs))
	}
	want := []event{{1, "init"}, {2, "start"}, {3, "bid"}}
	if err := l.Append(want[0]); err != nil {
		t.Fatal(err)
	}
	if err := l.Append(want[1:]...); err != nil {
		t.Fatal(err)
	}
	l.Close()
	if _, got := reopen(t, path); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestTornLastLineIsTruncated(t *testing.T) {
	const good = "{\"seq\":1,\"type\":\"init\"}\n"
	for _, torn := range []string{"{", "{\"seq\":2,\"ty", "{\"seq\":2,\"type\":\"bid\"}"} {
		path := filepath.Join(t.TempDir(), "a.jsonl")
		if err := os.WriteFile(path, []byte(good+torn), 0o600); err != nil {
			t.Fatal(err)
		}
		l, evs := reopen(t, path)
		if len(evs) != 1 {
			t.Fatalf("torn %q: got %v", torn, evs)
		}
		if err := l.Append(event{2, "start"}); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(path)
		if want := good + "{\"seq\":2,\"type\":\"start\"}\n"; string(got) != want {
			t.Fatalf("torn %q: file is %q", torn, got)
		}
	}
}

func TestOtherBadLineIsAnErrorAndFileIsKept(t *testing.T) {
	for _, bad := range []string{
		"{\"seq\":1}\nnope\n{\"seq\":3}\n",
		"{\"seq\":1}\n\n{\"seq\":3}\n",
		"{\"seq\":1}\n{\"seq\":\n",
		"nope\n{\"seq\":2",
	} {
		path := filepath.Join(t.TempDir(), "a.jsonl")
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Open[event](path); err == nil || !strings.Contains(err.Error(), "line ") {
			t.Fatalf("%q: err = %v", bad, err)
		}
		if got, _ := os.ReadFile(path); string(got) != bad {
			t.Fatalf("file changed from %q to %q", bad, got)
		}
	}
}

func TestSecondOpenIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jsonl")
	l, _ := reopen(t, path)
	if _, _, err := Open[event](path); !errors.Is(err, ErrLocked) {
		t.Fatalf("err = %v, want ErrLocked", err)
	}
	l.Close()
	reopen(t, path)
}

func TestFailedAppendStaysFailed(t *testing.T) {
	l, _ := reopen(t, filepath.Join(t.TempDir(), "a.jsonl"))
	l.f.Close()
	for range 2 {
		if err := l.Append(event{1, "init"}); err == nil {
			t.Fatal("append to a closed file succeeded")
		}
	}
	if l.broken == nil {
		t.Fatal("log not marked broken after a failed rollback")
	}
}

func TestArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jsonl")
	now := time.Date(2026, 12, 24, 17, 55, 0, 0, time.Local)
	if backup, err := Archive(path, now); backup != "" || err != nil {
		t.Fatalf("no log: got %q, %v", backup, err)
	}
	l, _ := reopen(t, path)
	if err := l.Append(event{1, "init"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Archive(path, now); !errors.Is(err, ErrLocked) {
		t.Fatalf("log in use: err = %v, want ErrLocked", err)
	}
	l.Close()
	backup, err := Archive(path, now)
	if err != nil || backup != path+".20261224-175500.bak" {
		t.Fatalf("got %q, %v", backup, err)
	}
	if _, evs := reopen(t, backup); len(evs) != 1 {
		t.Fatalf("backup holds %v", evs)
	}
	l, evs := reopen(t, path)
	if len(evs) != 0 {
		t.Fatalf("new log holds %v", evs)
	}
	l.Close()
	if _, err := Archive(path, now); err == nil {
		t.Fatal("an existing backup was overwritten")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the log is gone after a refused archive: %v", err)
	}
}
