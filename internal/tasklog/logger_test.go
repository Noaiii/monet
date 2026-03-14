package tasklog

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"monet/internal/agent"
)

func TestLoggerWritesJSONLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.log")
	logger, err := Open(path)
	if err != nil {
		t.Fatalf("open logger: %v", err)
	}
	defer logger.Close()

	event := agent.Event{
		Time:    time.Unix(1700000000, 0),
		Type:    "user_turn",
		Turn:    1,
		Content: "hello",
	}
	if err := logger.WriteEvent(event); err != nil {
		t.Fatalf("write event: %v", err)
	}

	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open log file: %v", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		t.Fatal("expected one log line")
	}

	var got agent.Event
	if err := json.Unmarshal(scanner.Bytes(), &got); err != nil {
		t.Fatalf("decode log event: %v", err)
	}
	if got.Type != "user_turn" || got.Content != "hello" {
		t.Fatalf("unexpected log event: %+v", got)
	}
}
