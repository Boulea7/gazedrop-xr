package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/scan"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/server"
)

func TestMCPStdioAllFiveToolsRoundTrip(t *testing.T) {
	tmpA := t.TempDir()
	tmpB := t.TempDir()

	srvA := server.New(server.Config{
		PeerID:        "gd-mac-mcp-a",
		DisplayName:   "StudioMac-A",
		DeviceKind:    "mac",
		DownloadsDir:  filepath.Join(tmpA, "Downloads"),
		StagingDir:    filepath.Join(tmpA, "staging"),
		InboxDir:      filepath.Join(tmpA, "inbox"),
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
		ScanOptions:   scan.Options{DisableAutoNet: true},
	})
	tsA := httptest.NewServer(srvA.Handler())
	defer func() {
		srvA.Stop()
		tsA.Close()
	}()

	srvB := server.New(server.Config{
		PeerID:        "gd-pico-mcp-b",
		DisplayName:   "SpacePro-B",
		DeviceKind:    "pico-space-pro",
		DownloadsDir:  filepath.Join(tmpB, "Downloads"),
		StagingDir:    filepath.Join(tmpB, "staging"),
		InboxDir:      filepath.Join(tmpB, "inbox"),
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
		DispatchFn: func(_ context.Context, agent, capPath, _ string, _ model.ContextCapsule) (string, error) {
			return "mcp-dispatched:" + agent + ":" + filepath.Base(capPath), nil
		},
	})
	tsB := httptest.NewServer(srvB.Handler())
	defer func() {
		srvB.Stop()
		tsB.Close()
	}()

	mcpA := NewServer(tsA.URL, "", tsA.Client())
	mcpB := NewServer(tsB.URL, "", tsB.Client())

	call := func(m *Server, reqs ...string) []rpcResponse {
		in := bytes.NewBufferString(strings.Join(reqs, "\n") + "\n")
		var out bytes.Buffer
		if err := m.ServeStdio(context.Background(), in, &out); err != nil {
			t.Fatalf("ServeStdio failed: %v", err)
		}
		var resps []rpcResponse
		for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var r rpcResponse
			if err := json.Unmarshal([]byte(line), &r); err != nil {
				t.Fatalf("invalid rpcResponse %q: %v", line, err)
			}
			resps = append(resps, r)
		}
		return resps
	}

	// 1. initialize + tools/list + gazedrop_list_peers
	resps := call(mcpA,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"gazedrop_list_peers","arguments":{}}}`,
	)
	if len(resps) != 3 {
		t.Fatalf("expected 3 responses (notification skipped), got %d", len(resps))
	}
	listRaw, _ := json.Marshal(resps[1].Result)
	for _, tool := range []string{
		"gazedrop_list_peers",
		"gazedrop_send_file",
		"gazedrop_send_context",
		"gazedrop_inbox_list",
		"gazedrop_approve_dispatch",
		"gazedrop_scan_analyze",
	} {
		if !strings.Contains(string(listRaw), tool) {
			t.Fatalf("tools/list missing %q: %s", tool, string(listRaw))
		}
	}

	// 2. gazedrop_send_file (text/file) and gazedrop_send_context from A -> B
	sampleFile := filepath.Join(tmpA, "brief.txt")
	if err := os.WriteFile(sampleFile, []byte("hello from MCP"), 0o644); err != nil {
		t.Fatal(err)
	}
	sendFileReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "gazedrop_send_file",
			"arguments": map[string]any{
				"target_url": tsB.URL,
				"file_path":  sampleFile,
			},
		},
	})
	sendCtxReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "gazedrop_send_context",
			"arguments": map[string]any{
				"target_url":    tsB.URL,
				"summary":       "MCP context handoff",
				"prompt_intent": "Run unit tests on receiver",
				"target_agent":  "codex",
			},
		},
	})
	sendResps := call(mcpA, string(sendFileReq), string(sendCtxReq))
	if len(sendResps) != 2 {
		t.Fatalf("expected 2 send responses, got %d", len(sendResps))
	}

	// 3. gazedrop_inbox_list on B, then gazedrop_approve_dispatch on B
	inboxResps := call(mcpB, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"gazedrop_inbox_list","arguments":{"status":"pending_approval"}}}`)
	if len(inboxResps) != 1 {
		t.Fatalf("expected 1 inbox response")
	}
	resMap := inboxResps[0].Result.(map[string]any)
	contentArr := resMap["content"].([]any)
	inboxText := contentArr[0].(map[string]any)["text"].(string)

	var parsedInbox struct {
		Items []model.InboxItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(inboxText), &parsedInbox); err != nil || len(parsedInbox.Items) != 2 {
		t.Fatalf("expected both a file and context in the approval inbox (count=%d, err=%v)", len(parsedInbox.Items), err)
	}

	var contextItemID string
	for _, item := range parsedInbox.Items {
		if item.Kind == "capsule" {
			contextItemID = item.ID
		}
	}
	approveReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "gazedrop_approve_dispatch",
			"arguments": map[string]any{
				"item_id":      contextItemID,
				"action":       "dispatch",
				"target_agent": "codex",
			},
		},
	})
	approveResps := call(mcpB, string(approveReq))
	approveMap := approveResps[0].Result.(map[string]any)
	if isErr, _ := approveMap["isError"].(bool); isErr {
		t.Fatalf("gazedrop_approve_dispatch returned isError=true: %+v", approveMap)
	}
	approveText := approveMap["content"].([]any)[0].(map[string]any)["text"].(string)
	var approvedItem model.InboxItem
	if err := json.Unmarshal([]byte(approveText), &approvedItem); err != nil {
		t.Fatalf("failed decoding approve item: %v (%s)", err, approveText)
	}
	if approvedItem.Status != "dispatched" || approvedItem.DispatchedAgent != "codex" {
		t.Fatalf("expected dispatched to codex, got %+v", approvedItem)
	}

	// 4. gazedrop_scan_analyze on A with a real 8x8 PNG
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.SetRGBA(0, 0, color.RGBA{R: 0, G: 240, B: 255, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	scanReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      8,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "gazedrop_scan_analyze",
			"arguments": map[string]any{
				"image_base64": base64.StdEncoding.EncodeToString(pngBuf.Bytes()),
				"hint":         "Desk Router",
				"locale":       "zh-CN",
			},
		},
	})
	scanResps := call(mcpA, string(scanReq))
	scanMap := scanResps[0].Result.(map[string]any)
	if isErr, _ := scanMap["isError"].(bool); isErr {
		t.Fatalf("gazedrop_scan_analyze returned isError=true: %+v", scanMap)
	}
	scanText := scanMap["content"].([]any)[0].(map[string]any)["text"].(string)
	var scanRes model.KiroshiScanResult
	if err := json.Unmarshal([]byte(scanText), &scanRes); err != nil {
		t.Fatalf("decode scan result failed: %v (%s)", err, scanText)
	}
	if scanRes.AnalyzerBackend != "local-image-inspect" || scanRes.EntityName != "Desk Router" {
		t.Fatalf("unexpected MCP scan result: %+v", scanRes)
	}
}
