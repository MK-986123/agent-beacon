//go:build windows

package asymptoteobserve

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/asymptote-labs/agent-beacon/pkg/asymptoteobserve/privatefs"
)

func TestJSONLSinkUsesProtectedWindowsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	sink := NewJSONLSink(path)
	event := NewEvent(NewEventOptions{Action: "tool.invoked", Harness: HarnessInfo{Name: "cursor"}})
	if err := sink.WriteBatch(context.Background(), []Event{event}); err != nil {
		t.Fatal(err)
	}
	f, err := privatefs.OpenFile(path, os.O_RDONLY, false)
	if err != nil {
		t.Fatalf("sink destination is not protected: %v", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		t.Fatalf("no persisted event: %v", err)
	}
}
