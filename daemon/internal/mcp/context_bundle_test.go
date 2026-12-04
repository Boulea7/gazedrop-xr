package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TestToolDefinitionsRemainSixWithBundleSessionRef guards the T43 MCP contract:
// the six documented tools stay the surface (send_context gains an optional
// session_ref Bundle v2 lane rather than a seventh tool).
func TestToolDefinitionsRemainSixWithBundleSessionRef(t *testing.T) {
	tools := ToolDefinitions()
	if len(tools) != 6 {
		t.Fatalf("expected exactly 6 MCP tools, got %d", len(tools))
	}
	var sendContext *toolDefinition
	for i := range tools {
		if tools[i].Name == "gazedrop_send_context" {
			sendContext = &tools[i]
		}
	}
	if sendContext == nil {
		t.Fatal("gazedrop_send_context missing")
	}
	props, _ := sendContext.InputSchema["properties"].(map[string]any)
	for _, key := range []string{"session_ref", "message_limit", "include_diff", "include_file_excerpts"} {
		if _, ok := props[key]; !ok {
			t.Errorf("gazedrop_send_context schema missing %q", key)
		}
	}
}

func TestMCPSendContextBundleUsesV2Endpoint(t *testing.T) {
	var mu sync.Mutex
	var lockBody, beamBody map[string]any
	var beamPath string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		mu.Lock()
		switch r.URL.Path {
		case "/api/v1/gaze/lock":
			lockBody = payload
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"session_id":"gs-bundle-test","status":"locked"}`)
		case "/api/v1/context-bundle/beam":
			beamPath = r.URL.Path
			beamBody = payload
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"sent":true,"bundle":{"bundle_id":"agb-test"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
		mu.Unlock()
	}))
	defer up.Close()

	srv := NewServer(up.URL, "", up.Client())
	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"gazedrop_send_context","arguments":{"target_url":"http://peer.example:9499","session_ref":"claude-code:uuid-1234","message_limit":12,"include_diff":false,"prompt_intent":"continue bundle"}}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), bytes.NewBufferString(reqs), &out); err != nil {
		t.Fatal(err)
	}
	var resp rpcResponse
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("decode response: %v (%s)", err, out.String())
	}
	if resp.Error != nil {
		t.Fatalf("rpc error: %+v", resp.Error)
	}
	result, _ := resp.Result.(map[string]any)
	content, _ := result["content"].([]any)
	text, _ := content[0].(map[string]any)["text"].(string)
	if isErr, _ := result["isError"].(bool); isErr {
		t.Fatalf("tool returned isError: %s", text)
	}
	if !strings.Contains(text, `"sent":true`) {
		t.Fatalf("unexpected tool text: %s", text)
	}

	mu.Lock()
	defer mu.Unlock()
	if beamPath != "/api/v1/context-bundle/beam" {
		t.Fatalf("beam path = %q", beamPath)
	}
	if lockBody["target_url"] != "http://peer.example:9499" {
		t.Fatalf("lock body wrong: %+v", lockBody)
	}
	if beamBody["session_id"] != "gs-bundle-test" {
		t.Fatalf("beam must carry the locked session id: %+v", beamBody)
	}
	if beamBody["session_ref"] != "claude-code:uuid-1234" {
		t.Fatalf("session_ref not forwarded: %+v", beamBody)
	}
	if beamBody["message_limit"].(float64) != 12 {
		t.Fatalf("message_limit not forwarded: %+v", beamBody["message_limit"])
	}
	if beamBody["include_diff"] != false {
		t.Fatalf("include_diff not forwarded: %+v", beamBody["include_diff"])
	}
	if beamBody["prompt_intent"] != "continue bundle" {
		t.Fatalf("prompt_intent not forwarded: %+v", beamBody)
	}
}

func TestMCPSendContextWithoutSessionRefKeepsV1Endpoint(t *testing.T) {
	var calledPath string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calledPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer up.Close()

	srv := NewServer(up.URL, "", up.Client())
	req := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"gazedrop_send_context","arguments":{"summary":"v1","target_url":"http://peer.example"}}}` + "\n"
	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), bytes.NewBufferString(req), &out); err != nil {
		t.Fatal(err)
	}
	if calledPath != "/api/v1/beam/capsule" {
		t.Fatalf("v1 send_context must keep /api/v1/beam/capsule, got %q", calledPath)
	}
}
