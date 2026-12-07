// Package mcp serves skillpick's progressive-disclosure tools over stdio JSON-RPC 2.0.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/th2zz/skillpick/internal/router"
	"github.com/th2zz/skillpick/internal/skill"
)

// Server handles MCP stdio requests backed by a Router.
type Server struct {
	Router  *router.Router
	Version string
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve reads newline-delimited JSON-RPC requests from in and writes responses to out.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	enc := json.NewEncoder(out)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "parse error"},
			})
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		resp := s.handle(ctx, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) handle(ctx context.Context, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		ver := s.Version
		if ver == "" {
			ver = "0.1.0"
		}
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "skillpick", "version": ver},
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolDefinitions()},
		}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}}
		}
		res, isErr := s.callTool(ctx, params.Name, params.Arguments)
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": res}},
				"isError": isErr,
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "method not found: " + req.Method},
		}
	}
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]any) (string, bool) {
	switch name {
	case "search_skills":
		query, _ := args["query"].(string)
		if strings.TrimSpace(query) == "" {
			return "missing required argument: query", true
		}
		cwd, _ := args["cwd"].(string)
		limit := 3
		if rawLim, ok := args["limit"].(float64); ok && int(rawLim) > 0 {
			limit = int(rawLim)
		}
		res, err := s.Router.Route(ctx, router.Request{Query: query, CWD: cwd, Limit: limit})
		if err != nil {
			return err.Error(), true
		}
		if res.Abstained || len(res.Matches) == 0 {
			return "No relevant skills matched this query (abstained).", false
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Found %d matching skill(s) (baseline %d tokens -> %d tokens):\n", len(res.Matches), res.BaselineTokens, res.RoutedTokens)
		for i, m := range res.Matches {
			sk := m.Skill
			idPart := ""
			if sk.ID != "" && sk.ID != sk.Name {
				idPart = "id=" + sk.ID + ", "
			}
			prov := make([]string, 0, 3)
			if sk.Scope != "" {
				prov = append(prov, "scope="+sk.Scope)
			}
			if sk.Source != "" {
				prov = append(prov, "source="+sk.Source)
			}
			if sk.Path != "" {
				prov = append(prov, "path="+sk.Path)
			}
			provSuffix := ""
			if len(prov) > 0 {
				provSuffix = ", " + strings.Join(prov, ", ")
			}
			fmt.Fprintf(&b, "%d. %s (%sscore=%.3f%s): %s\n", i+1, sk.Name, idPart, m.Score, provSuffix, sk.Description)
			if len(sk.Resources) > 0 {
				fmt.Fprintf(&b, "   resources: %s\n", strings.Join(sk.Resources, ", "))
			}
		}
		return b.String(), false

	case "load_skill":
		ref := firstNonEmptyArg(args, "id", "path", "name")
		if ref == "" {
			return "missing required argument: name, id, or path", true
		}
		sk, matches, err := s.Router.Resolve(ref)
		if err != nil {
			if errors.Is(err, router.ErrAmbiguousSkill) {
				return router.DisambiguationHint(ref, matches), true
			}
			return "unknown skill: " + ref, true
		}
		resPath, _ := args["resource"].(string)
		if strings.TrimSpace(resPath) == "" {
			body, err := skill.LoadBody(sk)
			if err != nil {
				return err.Error(), true
			}
			title := sk.Name
			if sk.ID != "" && sk.ID != sk.Name {
				title = fmt.Sprintf("%s (%s)", sk.Name, sk.ID)
			}
			var b strings.Builder
			fmt.Fprintf(&b, "# %s\n\n%s\n", title, body)
			if len(sk.Resources) > 0 {
				fmt.Fprintf(&b, "\nAvailable resources:\n- %s\n", strings.Join(sk.Resources, "\n- "))
			}
			return b.String(), false
		}
		content, err := skill.LoadResource(sk, resPath)
		if err != nil {
			return err.Error(), true
		}
		return content, false

	default:
		return "unknown tool: " + name, true
	}
}

func firstNonEmptyArg(args map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "search_skills",
			"description": "Search local Agent Skills by task description and repository context.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"query"},
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Task or domain query"},
					"cwd":   map[string]any{"type": "string", "description": "Optional repository working directory"},
					"limit": map[string]any{"type": "integer", "description": "Maximum number of results (default 3)"},
				},
			},
		},
		{
			"name":        "load_skill",
			"description": "Load the Level-2 SKILL.md body or a Level-3 resource file using unique id, path, or unambiguous name.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":       map[string]any{"type": "string", "description": "Unique skill ID returned by search_skills (preferred when names collide)"},
					"name":     map[string]any{"type": "string", "description": "Skill name (when unambiguous)"},
					"path":     map[string]any{"type": "string", "description": "Exact SKILL.md path or skill directory path"},
					"resource": map[string]any{"type": "string", "description": "Optional relative resource path (e.g. references/guide.md)"},
				},
			},
		},
	}
}
