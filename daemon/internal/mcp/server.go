package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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
			Description: "Create an explicit ephemeral X25519 Gaze-Lock session and beam a local file (streamed as multipart bytes) or text/clipboard snippet to a LAN peer with SHA-256 verification and receiver consent.",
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
			Description: "Pack a secret-redacted Agent Context Capsule (.agctx.json v1 from a git workspace) or a Bundle v2 (real recent Claude Code/Codex session messages + changed files + git status + redaction report, tar.gz) and beam it to a peer's Consent Gate.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"peer_id":               map[string]any{"type": "string", "description": "Target peer_id from gazedrop_list_peers"},
					"target_url":            map[string]any{"type": "string", "description": "Explicit target peer HTTP URL (optional if peer_id is given)"},
					"cwd":                   map[string]any{"type": "string", "description": "Local workspace directory to inspect via git (v1 capsule; secrets auto-redacted)"},
					"session_ref":           map[string]any{"type": "string", "description": "Bundle v2 session selector 'runtime:session-id' (e.g. claude-code:<uuid>, codex:<rollout-uuid>); lists via `gazedrop sessions` CLI"},
					"message_limit":         map[string]any{"type": "integer", "description": "Bundle v2 recent-message window (default 30, max 50)"},
					"include_diff":          map[string]any{"type": "boolean", "description": "Bundle v2: include redacted git diff (default true)"},
					"include_file_excerpts": map[string]any{"type": "boolean", "description": "Bundle v2: include redacted key-file excerpts (default true)"},
					"summary":               map[string]any{"type": "string", "description": "Concise summary of current work"},
					"prompt_intent":         map[string]any{"type": "string", "description": "What the receiver's AI Agent should do next"},
					"target_agent":          map[string]any{"type": "string", "description": "Preferred receiver agent: claude-code, codex, antigravity, persona, buffin, or auto"},
					"key_files":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional relative key file paths (v1 capsule)"},
					"include_excerpts":      map[string]any{"type": "boolean", "description": "Include redacted short code excerpts from key files (v1 capsule)"},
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
			Description: "Run OptiScan optical world/object background analysis on a base64 FOV frame or local image path via configured VLM backends (Ollama/MLX/OpenAI/Gemini/Doubao) or honest local image/metadata inspection.",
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
		return s.sendFileTool(ctx, args)

	case "gazedrop_send_context":
		if strings.TrimSpace(asString(args["session_ref"])) != "" {
			return s.sendContextBundleTool(ctx, args)
		}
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

// sendFileTool implements gazedrop_send_file against the T04 beam contract:
// the MCP client is a local owner tool, so it first creates an explicit
// Gaze-Lock session via the owner API, then uploads file bytes as multipart
// (the daemon no longer accepts caller-named file_path over JSON and no longer
// auto-handshakes inside beam/file).
func (s *Server) sendFileTool(ctx context.Context, args map[string]any) (string, bool) {
	peerID, _ := args["peer_id"].(string)
	targetURL, _ := args["target_url"].(string)
	filePath := strings.TrimSpace(asString(args["file_path"]))
	textContent := strings.TrimSpace(asString(args["text_content"]))
	filename := strings.TrimSpace(asString(args["filename"]))
	requireConsent, _ := args["require_consent"].(bool)
	if filePath == "" && textContent == "" {
		return `{"error":"file_path or text_content is required"}`, true
	}

	lockText, lockErr := s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/gaze/lock", map[string]any{
		"peer_id":      peerID,
		"target_url":   targetURL,
		"auto_confirm": true,
	})
	if lockErr {
		return lockText, true
	}
	var locked struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(lockText), &locked); err != nil || strings.TrimSpace(locked.SessionID) == "" {
		return fmt.Sprintf(`{"error":"gaze/lock did not return a session: %s"}`, lockText), true
	}

	fields := map[string]string{
		"peer_id":    peerID,
		"target_url": targetURL,
		"session_id": locked.SessionID,
	}
	if filename != "" {
		fields["filename"] = filename
	}
	if requireConsent {
		fields["require_consent"] = "true"
	}

	if filePath != "" {
		return s.doDaemonMultipartFile(ctx, fields, filePath)
	}
	payload := map[string]any{
		"peer_id":      peerID,
		"target_url":   targetURL,
		"session_id":   locked.SessionID,
		"text_content": textContent,
	}
	if filename != "" {
		payload["filename"] = filename
	}
	if requireConsent {
		payload["require_consent"] = true
	}
	return s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/beam/file", payload)
}

// sendContextBundleTool implements the Bundle v2 lane of gazedrop_send_context:
// like send_file it first creates an explicit Gaze-Lock session through the
// owner API (the bundle beam endpoint never auto-pairs), then asks the daemon
// to pack the selected local session and stream the tar to the peer.
func (s *Server) sendContextBundleTool(ctx context.Context, args map[string]any) (string, bool) {
	peerID, _ := args["peer_id"].(string)
	targetURL, _ := args["target_url"].(string)
	sessionRef := strings.TrimSpace(asString(args["session_ref"]))
	if sessionRef == "" {
		return `{"error":"session_ref is required for Bundle v2"}`, true
	}
	if strings.TrimSpace(peerID) == "" && strings.TrimSpace(targetURL) == "" {
		return `{"error":"peer_id or target_url is required"}`, true
	}

	lockText, lockErr := s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/gaze/lock", map[string]any{
		"peer_id":      peerID,
		"target_url":   targetURL,
		"auto_confirm": true,
	})
	if lockErr {
		return lockText, true
	}
	var locked struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(lockText), &locked); err != nil || strings.TrimSpace(locked.SessionID) == "" {
		return fmt.Sprintf(`{"error":"gaze/lock did not return a session: %s"}`, lockText), true
	}

	payload := map[string]any{
		"peer_id":     peerID,
		"target_url":  targetURL,
		"session_id":  locked.SessionID,
		"session_ref": sessionRef,
	}
	if v, ok := args["message_limit"].(float64); ok && v > 0 {
		payload["message_limit"] = int(v)
	}
	if v, ok := args["include_diff"].(bool); ok {
		payload["include_diff"] = v
	}
	if v, ok := args["include_file_excerpts"].(bool); ok {
		payload["include_file_excerpts"] = v
	}
	for _, key := range []string{"summary", "prompt_intent", "target_agent"} {
		if v := strings.TrimSpace(asString(args[key])); v != "" {
			payload[key] = v
		}
	}
	return s.doDaemonJSON(ctx, http.MethodPost, "/api/v1/context-bundle/beam", payload)
}

// doDaemonMultipartFile streams a local file as multipart/form-data to the
// daemon beam endpoint without buffering the whole file in the MCP process.
func (s *Server) doDaemonMultipartFile(ctx context.Context, fields map[string]string, filePath string) (string, bool) {
	file, err := os.Open(filePath)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error()), true
	}
	defer file.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		defer pw.Close()
		for key, value := range fields {
			if strings.TrimSpace(value) == "" {
				continue
			}
			if err := mw.WriteField(key, value); err != nil {
				_ = pw.CloseWithError(err)
				return
			}
		}
		part, err := mw.CreateFormFile("file", filepath.Base(filePath))
		if err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, file); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if err := mw.Close(); err != nil {
			_ = pw.CloseWithError(err)
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.daemonURL+"/api/v1/beam/file", pr)
	if err != nil {
		return fmt.Sprintf(`{"error":%q}`, err.Error()), true
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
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

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
