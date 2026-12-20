package app

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/kugie-app/notulen/apps/api/internal/datex"

	"github.com/kugie-app/notulen/apps/api/internal/httpjson"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// MCPTool is a tool the Notulen MCP server exposes to AI agents (PRO-2006).
// Domain modules register their tools in init() with RegisterMCPTool, usually
// built with MCPToolOf. The MCP server runs Call with a context carrying the
// token's business (tenancy.From(ctx), with Agent set so audit entries are
// written as actor_type 'agent'), after checking:
//
//   - the caller's role grants Action on Module (tenancy permissions), and
//   - for Write tools, that the plan allows MCP writes (Pro only).
//
// Write tools open their own transaction, call tenancy.CheckLockDate for
// dated changes and audit.Record like any HTTP handler.
type MCPTool struct {
	Name        string // snake_case, unique
	Description string
	// Module and Action are the permission needed; an empty Module means any
	// member of the business may call it.
	Module tenancy.Module
	Action tenancy.Action
	Write  bool
	// Free marks a write tool that does not touch the books (the business
	// profile), so it works on the Free plan too.
	Free bool
	// InputSchema is a JSON Schema object for the arguments.
	InputSchema any
	// Call runs the tool. args is the raw JSON arguments object. The result is
	// returned to the agent as JSON. Return *httpjson.Error for user errors:
	// the code and message are shown to the agent.
	Call func(ctx context.Context, d *Deps, args json.RawMessage) (any, error)
}

var mcpTools = map[string]MCPTool{}

// RegisterMCPTool adds a tool. Call from init(). Panics on duplicate names.
func RegisterMCPTool(t MCPTool) {
	if t.Name == "" || t.Call == nil || (t.Module != "" && t.Action == "") {
		panic("app.RegisterMCPTool: Name and Call are required, and Action when Module is set")
	}
	if _, dup := mcpTools[t.Name]; dup {
		panic("app.RegisterMCPTool: duplicate tool " + t.Name)
	}
	if t.InputSchema == nil {
		t.InputSchema = map[string]any{"type": "object"}
	}
	mcpTools[t.Name] = t
}

// MCPTools returns the registered tools sorted by name.
func MCPTools() []MCPTool {
	out := make([]MCPTool, 0, len(mcpTools))
	for _, t := range mcpTools {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// MCPToolOf fills t.InputSchema from In (struct fields with json and
// jsonschema:"description" tags) and t.Call from fn, which receives decoded
// arguments.
func MCPToolOf[In, Out any](t MCPTool, fn func(ctx context.Context, d *Deps, in In) (Out, error)) MCPTool {
	schema, err := jsonschema.For[In](schemaOptions())
	if err != nil {
		panic(fmt.Sprintf("app.MCPToolOf %s: %v", t.Name, err))
	}
	t.InputSchema = schema
	t.Call = func(ctx context.Context, d *Deps, args json.RawMessage) (any, error) {
		var in In
		if len(args) > 0 && string(args) != "null" {
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, httpjson.BadRequest("invalid_arguments", err.Error())
			}
		}
		return fn(ctx, d, in)
	}
	return t
}

// schemaOptions maps types whose JSON form differs from their Go shape: a
// uuid.UUID is a [16]byte but travels as a string, and so on. Without this
// the inferred schema declares an array of 16 integers that decoding refuses.
func schemaOptions() *jsonschema.ForOptions {
	return &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[uuid.UUID]():       {Type: "string", Format: "uuid"},
		reflect.TypeFor[decimal.Decimal](): {Types: []string{"string", "number"}},
		reflect.TypeFor[datex.Date]():      {Type: "string", Format: "date"},
	}}
}
