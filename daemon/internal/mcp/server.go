package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	ServerName      = "gazedrop-xr"
	ServerVersion   = "0.1.0"
	ProtocolVersion = "2024-11-05"
)

// Server implements a newline-delimited JSON-RPC 2.0 MCP server over stdio.
type Server struct {
	daemonURL    string
	controlToken string
	httpClient   *http.Client
}

// NewServer creates an MCP server backed by a local gazedropd HTTP API.
func NewServer(daemonURL, controlToken string, httpClient *http.Client) *Server {
	base := strings.TrimRight(strings.TrimSpace(daemonURL), "/")
	if base == "" {
		base = "http://127.0.0.1:9499"
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Server{
		daemonURL:    base,
		controlToken: strings.TrimSpace(controlToken),
		httpClient:   httpClient,
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ToolDefinitions returns the 6 GazeDrop XR MCP tools.
func ToolDefinitions() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "gazedrop_list_peers",
			Description: "List this node's live Identity Card, discovered LAN GazeDrop peers (PICO Space Pro / Mac / Linux), active Gaze-Lock Cyber-Sigil sessions, and pending inbox count.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "gazedrop_send_file",
			Description: "Establish an ephemeral X25519 Gaze-Lock session (if needed) and beam a local file or text/clipboard snippet to a LAN peer with SHA-256 verification.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"peer_id":         map[string]any{"type": "string", "description": "Target peer_id from gazedrop_list_peers"},
					"target_url":      map[string]any{"type": "string", "description": "Explicit target peer HTTP URL (optional if peer_id is given)"},
					"file_path":       map[string]any{"type": "string", "description": "Absolute or local path of file to beam"},
					"text_content":    map[string]any{"type": "string", "description": "Plain text/clipboard payload to beam when file_path is omitted"},
					"filename":        map[string]any{"type": "string", "description": "Override filename shown to receiver"},
					"require_consent": map[string]any{"type": "boolean", "description": "Ask receiver's Holographic Consent Gate before saving"},
				},
			},
		},
		{
			Name:        "gazedrop_send_context",
			Description: "Pack a secret-redacted Trisolaran Agent Context Capsule (.agctx.json) from a git workspace (or explicit summary/intent) and beam it to a peer's Consent Gate.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"peer_id":          map[string]any{"type": "string", "description": "Target peer_id from gazedrop_list_peers"},
					"target_url":       map[string]any{"type": "string", "description": "Explicit target peer HTTP URL (optional if peer_id is given)"},
					"cwd":              map[string]any{"type": "string", "description": "Local workspace directory to inspect via git (secrets auto-redacted)"},
					"summary":          map[string]any{"type": "string", "description": "Concise summary of current work"},
					"prompt_intent":    map[string]any{"type": "string", "description": "What the receiver's AI Agent should do next"},
					"target_agent":     map[string]any{"type": "string", "description": "Preferred receiver agent: claude-code, codex, antigravity, persona, buffin, or auto"},
					"key_files":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional relative key file paths"},
					"include_excerpts": map[string]any{"type": "boolean", "description": "Include redacted short code excerpts from key files"},
				},
			},
		},
		{
			Name:        "gazedrop_inbox_list",
			Description: "List received Agent Context Capsules and consent-gated files in the local GazeDrop inbox (including items awaiting receiver consent).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status": map[string]any{
						"type":        "string",
						"description": "Optional status filter: pending_approval, saved, dispatched, or rejected",
					},
				},
			},
		},
		{
			Name:        "gazedrop_approve_dispatch",
			Description: "Explicitly approve (save to ~/.gazedrop/inbox/ or dispatch to a local AI Agent) or reject a pending GazeDrop inbox item after receiver review.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"item_id", "action"},
				"properties": map[string]any{
					"item_id":      map[string]any{"type": "string", "description": "Inbox item ID (inb-...) from gazedrop_inbox_list"},
					"action":       map[string]any{"type": "string", "enum": []string{"save", "dispatch", "reject"}, "description": "Explicit consent decision"},
					"target_agent": map[string]any{"type": "string", "description": "Target local agent for dispatch (claude-code, codex, antigravity, persona, buffin, auto)"},
					"reason":       map[string]any{"type": "string", "description": "Optional reason when rejecting"},
				},
			},
		},
		{
			Name:        "gazedrop_scan_analyze",
			Description: "Run Kiroshi optical world/object background analysis on a base64 FOV frame or local image path via configured VLM backends (Ollama/MLX/OpenAI/Gemini/Doubao) or honest local image/metadata inspection.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"image_base64": map[string]any{"type": "string", "description": "Base64-encoded image (or data:image/... URI)"},
					"image_path":   map[string]any{"type": "string", "description": "Local image file path (optional alternative to image_base64)"},
					"hint":         map[string]any{"type": "string", "description": "Optional focus hint or label for the scanned object"},
					"locale":       map[string]any{"type": "string", "description": "Output locale, e.g. zh-CN or en (default zh-CN)"},
				},
			},
		},
	}
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 messages from r and writes responses to w.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}

		// JSON-RPC notifications have no id and expect no response.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}

		resp := s.handleRequest(ctx, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (s *Server) handleRequest(ctx context.Context, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ProtocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    ServerName,
					"version": ServerVersion,
				},
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": ToolDefinitions()},
		}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid tools/call params: " + err.Error()},
			}
		}
		resultText, isErr := s.callTool(ctx, params.Name, params.Arguments)
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": resultText},
				},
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
	if args == nil {
		args = map[string]any{}
	}
	switch name {
	case "gazedrop_list_peers":
		return s.doDaemonJSON(ctx, http.MethodGet, "/api/v1/peers", nil)

	case "gazedrop_send_file":
		return s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/beam/file", args)

	case "gazedrop_send_context":
		return s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/beam/capsule", args)

	case "gazedrop_inbox_list":
		path := "/api/v1/inbox"
		if st, _ := args["status"].(string); strings.TrimSpace(st) != "" {
			path += "?status=" + url.QueryEscape(strings.TrimSpace(st))
		}
		return s.doDaemonJSON(ctx, http.MethodGet, path, nil)

	case "gazedrop_approve_dispatch":
		itemID, _ := args["item_id"].(string)
		action, _ := args["action"].(string)
		itemID = strings.TrimSpace(itemID)
		action = strings.ToLower(strings.TrimSpace(action))
		if itemID == "" {
			return `{"error":"item_id is required"}`, true
		}
		if action == "reject" {
			return s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/inbox/"+url.PathEscape(itemID)+"/reject", map[string]any{
				"reason": args["reason"],
			})
		}
		if action != "save" && action != "dispatch" {
			return `{"error":"action must be save, dispatch, or reject"}`, true
		}
		return s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/inbox/"+url.PathEscape(itemID)+"/approve", map[string]any{
			"action":       action,
			"target_agent": args["target_agent"],
		})

	case "gazedrop_scan_analyze":
		return s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/scan/analyze", args)

	default:
		return fmt.Sprintf(`{"error":"unknown tool %q"}`, name), true
	}
}

func (s *Server) doDaemonJSON(ctx context.Context, method, path string, payload any) (string, bool) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), true
		}
		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, s.daemonURL+path, body)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error()), true
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.controlToken != "" {
		req.Header.Set("X-GazeDrop-Control-Token", s.controlToken)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Sprintf(`{"error":"failed to reach gazedropd at %s: %v"}`, s.daemonURL, err), true
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	text := strings.TrimSpace(string(respBytes))
	if text == "" {
		text = "{}"
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return text, true
	}
	return text, false
}
