package handler_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/itsubaki/quasar/execlog"
	"github.com/itsubaki/quasar/handler"
	"github.com/itsubaki/quasar/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type executionLogChannel chan *execlog.Entry

func (l executionLogChannel) Log(_ context.Context, entry *execlog.Entry) error {
	l <- entry
	return nil
}

func TestMCP(t *testing.T) {
	logs := make(executionLogChannel, 1)
	h, err := handler.New("test", 5, 1, &store.MemoryStore{}, logs)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(h)
	defer server.Close()

	ctx := t.Context()
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "test",
		Version: "1",
	}, nil)

	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: server.URL + "/mcp",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	}()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(tools.Tools) != 5 {
		t.Fatalf("tools = %v, want 5 tools", tools.Tools)
	}

	call := func(name, key, value string) map[string]any {
		t.Helper()

		result, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      name,
			Arguments: map[string]string{key: value},
		})
		if err != nil {
			t.Fatal(err)
		}

		if result.IsError {
			t.Fatalf("%s: %v", name, result.Content)
		}

		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}

		var response map[string]any
		if err := json.Unmarshal(data, &response); err != nil {
			t.Fatal(err)
		}

		return response
	}

	code := "OPENQASM 3.0;\ninclude \"stdgates.inc\";\nqubit[2] q;\nh q[0];\ncx q[0], q[1];\n"
	if got := call("validate", "code", code)["valid"]; got != true {
		t.Fatalf("valid = %v", got)
	}

	if got := call("validate", "code", "OPENQASM 3.0; qubit[")["valid"]; got != false {
		t.Fatalf("invalid code valid = %v", got)
	}

	if got := call("format", "code", code)["code"]; got == "" || got == nil {
		t.Fatalf("formatted code = %v", got)
	}

	if got := call("simulate", "code", code)["states"]; got == nil || len(got.([]any)) != 2 {
		t.Fatalf("states = %v", got)
	}
	select {
	case entry := <-logs:
		if entry.Protocol != "mcp" {
			t.Fatalf("protocol=%q, want mcp", entry.Protocol)
		}
	default:
		t.Fatal("missing execution log")
	}

	id, ok := call("share", "code", code)["id"].(string)
	if !ok || id == "" {
		t.Fatalf("share ID = %q", id)
	}

	if got := call("edit", "id", id)["code"]; got != code {
		t.Fatalf("retrieved code = %v", got)
	}
}
