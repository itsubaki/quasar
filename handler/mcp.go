package handler

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"

	"connectrpc.com/connect"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type mcpContextKey struct{}

func newMCPHandler(service *QuasarService) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "quasar",
		Version: service.Revision,
	}, nil)

	addMCPTool(server,
		"simulate",
		"Simulate an OpenQASM quantum circuit and return its quantum states.",
		"code",
		service.Simulate,
	)

	addMCPTool(server,
		"validate",
		"Validate OpenQASM source without executing it.",
		"code",
		service.Validate,
	)

	addMCPTool(server,
		"format",
		"Format OpenQASM source without executing it.",
		"code",
		service.Format,
	)

	addMCPTool(server,
		"share",
		"Save OpenQASM source and return its share ID.",
		"code",
		service.Share,
	)

	addMCPTool(server,
		"edit",
		"Retrieve the shared OpenQASM source by ID.",
		"id",
		service.Edit,
	)

	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})

	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.Clone(r.Context())
		r.Header.Set(
			"X-Quasar-Client-IP",
			clientIP(r.Header.Get("X-Quasar-Client-IP"), r.RemoteAddr),
		)

		h.ServeHTTP(w, r)
	}))
}

func addMCPTool[In, Out any, P interface {
	*Out
	proto.Message
}](
	server *mcp.Server,
	name string,
	description string,
	argument string,
	call func(context.Context, *connect.Request[In]) (*connect.Response[Out], error),
) {
	tool := &mcp.Tool{
		Name:        name,
		Description: description,
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{argument},
			"properties": map[string]any{
				argument: map[string]string{
					"type": "string",
				},
			},
		},
	}

	invoke := Recover()(func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		return call(ctx, req.(*connect.Request[In]))
	})

	mcp.AddTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, input *In) (*mcp.CallToolResult, any, error) {
		request := connect.NewRequest(input)
		if req.Extra != nil {
			maps.Copy(request.Header(), req.Extra.Header)
		}

		response, err := invoke(context.WithValue(ctx, mcpContextKey{}, true), request)
		if err != nil {
			return nil, nil, err
		}

		data, err := (protojson.MarshalOptions{
			EmitDefaultValues: true,
		}).Marshal(P(response.(*connect.Response[Out]).Msg))
		if err != nil {
			return nil, nil, err
		}

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{
					Text: string(data),
				},
			},
			StructuredContent: json.RawMessage(data),
		}, nil, nil
	})
}
