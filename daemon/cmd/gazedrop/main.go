package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/contextbundle"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/mcp"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/notices"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/server"
	"github.com/gorilla/websocket"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "status":
		err = runStatus(args)
	case "peers":
		err = runPeers(args)
	case "lock":
		err = runLock(args)
	case "send":
		err = runSend(args)
	case "pack":
		err = runPack(args)
	case "sessions":
		err = runSessions(args)
	case "beam-context":
		err = runBeamContext(args)
	case "inbox":
		err = runInbox(args)
	case "approve":
		err = runApprove(args)
	case "reject":
		err = runReject(args)
	case "watch":
		err = runWatch(args)
	case "scan":
		err = runScan(args)
	case "mcp":
		err = runMCP(args)
	case "version", "--version", "-v":
		fmt.Printf("gazedrop %s (protocol v%s)\n", server.Version, model.ProtocolVersion)
		return
	case "licenses", "--licenses":
		fmt.Print(notices.Licenses)
		return
	case "help", "--help", "-h":
		printUsage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", cmd)
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`gazedrop — local device pairing, file sharing and receiver decisions

Usage:
  gazedrop status [--daemon-url URL]
  gazedrop peers [--daemon-url URL] [--json]
  gazedrop lock [--to PEER_ID | --url TARGET_URL]
  gazedrop send [FILE] --to PEER_ID|--url TARGET_URL [--clipboard] [--text STR] [--require-consent]
  gazedrop pack [--cwd DIR] [--summary TEXT] [--intent TEXT] [--agent NAME] [--excerpts] [--out FILE.agctx.json]
  gazedrop pack --session RUNTIME:SESSION_ID [--messages N] [--diff|--no-diff] [--excerpts|--no-excerpts] [--out FILE.tar.gz]
  gazedrop sessions [--cwd DIR] [--json]
  gazedrop beam-context --to PEER_ID|--url TARGET_URL [--cwd DIR | --capsule FILE | --session RUNTIME:SESSION_ID] [--summary TEXT] [--intent TEXT] [--agent NAME]
  gazedrop inbox [--pending] [--json]
  gazedrop approve <ITEM_ID> [--dispatch] [--agent NAME]
  gazedrop reject <ITEM_ID> [--reason TEXT]
  gazedrop scan <IMAGE_PATH> [--hint TEXT] [--locale zh-CN|en] [--json]
  gazedrop watch [--daemon-url URL]
  gazedrop mcp [--daemon-url URL]
  gazedrop version
  gazedrop licenses`)
}

func parseFlagsFlexible(fs *flag.FlagSet, args []string) error {
	var flagsPart []string
	var posPart []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posPart = append(posPart, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flagsPart = append(flagsPart, a)
			// If flag has no '=' and is not a boolean flag, consume its value argument too.
			if !strings.Contains(a, "=") {
				name := strings.TrimLeft(a, "-")
				if fl := fs.Lookup(name); fl != nil {
					if bf, ok := fl.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							i++
							flagsPart = append(flagsPart, args[i])
						}
					}
				}
			}
			continue
		}
		posPart = append(posPart, a)
	}
	return fs.Parse(append(flagsPart, posPart...))
}

func defaultDaemonURL() string {
	if v := strings.TrimSpace(os.Getenv("GAZEDROP_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return fmt.Sprintf("http://127.0.0.1:%d", model.DefaultPort)
}

func doAPI(method, baseURL, path string, payload any) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, strings.TrimRight(baseURL, "/")+path, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok := strings.TrimSpace(os.Getenv("GAZEDROP_CONTROL_TOKEN")); tok != "" {
		req.Header.Set("X-GazeDrop-Control-Token", tok)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach gazedropd at %s: %w", baseURL, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("daemon returned %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

// doBeamFileMultipart streams a local file to the daemon's beam/file endpoint
// as multipart/form-data. The daemon forwards the bytes to the paired peer and
// only returns after the transfer reaches the consent gate, so no client
// timeout is imposed here.
func doBeamFileMultipart(baseURL string, fields map[string]string, filePath string) ([]byte, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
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

	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/v1/beam/file", pr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if tok := strings.TrimSpace(os.Getenv("GAZEDROP_CONTROL_TOKEN")); tok != "" {
		req.Header.Set("X-GazeDrop-Control-Token", tok)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach gazedropd at %s: %w", baseURL, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("daemon returned %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

func runStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	asJSON := fs.Bool("json", false, "Output raw JSON")
	_ = parseFlagsFlexible(fs, args)

	raw, err := doAPI(http.MethodGet, *daemonURL, "/api/v1/health", nil)
	if err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(raw))
		return nil
	}
	var h model.HealthResponse
	if err := json.Unmarshal(raw, &h); err != nil {
		return err
	}
	fmt.Printf("GazeDrop XR Daemon (%s v%s)\n", h.Service, h.Version)
	fmt.Printf("  Node:    %s (%s, %s)\n", h.DisplayName, h.PeerID, h.DeviceKind)
	fmt.Printf("  Port:    :%d  |  Peers: %d  |  Pending Inbox: %d  |  Uptime: %ds\n",
		h.Port, h.PeerCount, h.PendingInbox, h.UptimeSeconds)
	return nil
}

func runPeers(args []string) error {
	fs := flag.NewFlagSet("peers", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	asJSON := fs.Bool("json", false, "Output raw JSON")
	_ = parseFlagsFlexible(fs, args)

	raw, err := doAPI(http.MethodGet, *daemonURL, "/api/v1/peers", nil)
	if err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(raw))
		return nil
	}
	var resp model.PeersResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	fmt.Printf("SELF: %s [%s] (%s) %v\n", resp.Self.DisplayName, resp.Self.DeviceKind, resp.Self.PeerID, resp.Self.Addresses)
	if len(resp.Self.ActiveAgents) > 0 {
		var badges []string
		for _, a := range resp.Self.ActiveAgents {
			b := a.DisplayName
			if a.RepoName != "" {
				b += fmt.Sprintf("(%s:%s)", a.RepoName, a.Branch)
			}
			badges = append(badges, b)
		}
		fmt.Printf("  Active Agents: %s\n", strings.Join(badges, ", "))
	}
	fmt.Printf("\nLAN PEERS (%d):\n", len(resp.Peers))
	if len(resp.Peers) == 0 {
		fmt.Println("  (no other LAN peers discovered yet)")
	}
	for _, p := range resp.Peers {
		fmt.Printf("  - %s [%s] id=%s addr=%v:%d\n", p.DisplayName, p.DeviceKind, p.PeerID, p.Addresses, p.Port)
	}
	if len(resp.Sessions) > 0 {
		fmt.Printf("\nGAZE-LOCK SESSIONS (%d):\n", len(resp.Sessions))
		for _, s := range resp.Sessions {
			fmt.Printf("  - %s peer=%s sigil=[%s] status=%s expires=%s\n", s.SessionID, s.PeerName, s.Sigil, s.Status, s.ExpiresAt)
		}
	}
	return nil
}

func runLock(args []string) error {
	fs := flag.NewFlagSet("lock", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	peerID := fs.String("to", "", "Target peer_id")
	targetURL := fs.String("url", "", "Target peer HTTP URL")
	ttl := fs.Int("ttl", 300, "Session TTL in seconds")
	asJSON := fs.Bool("json", false, "Output raw JSON")
	_ = parseFlagsFlexible(fs, args)

	if *peerID == "" && *targetURL == "" && fs.NArg() > 0 {
		arg := fs.Arg(0)
		if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") {
			*targetURL = arg
		} else {
			*peerID = arg
		}
	}
	if *peerID == "" && *targetURL == "" {
		return errors.New("specify --to <peer_id> or --url <http://host:port>")
	}

	raw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/gaze/lock", map[string]any{
		"peer_id":      *peerID,
		"target_url":   *targetURL,
		"ttl_seconds":  *ttl,
		"auto_confirm": true,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(raw))
		return nil
	}
	var sess model.GazeSession
	if err := json.Unmarshal(raw, &sess); err != nil {
		return err
	}
	fmt.Printf("GAZE-LOCK ESTABLISHED\n  Session: %s\n  Peer:    %s (%s)\n  Sigil:   %s  [%s]\n  Expires: %s\n",
		sess.SessionID, sess.PeerName, sess.PeerID, sess.Sigil, sess.SigilFingerprint, sess.ExpiresAt)
	return nil
}

func runSend(args []string) error {
	fs := flag.NewFlagSet("send", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	peerID := fs.String("to", "", "Target peer_id")
	targetURL := fs.String("url", "", "Target peer HTTP URL")
	clipboard := fs.Bool("clipboard", false, "Beam current local clipboard")
	text := fs.String("text", "", "Beam inline text payload")
	filename := fs.String("filename", "", "Override filename")
	requireConsent := fs.Bool("require-consent", false, "Ask receiver consent before saving")
	asJSON := fs.Bool("json", false, "Output raw JSON")
	_ = parseFlagsFlexible(fs, args)

	if *peerID == "" && *targetURL == "" {
		return errors.New("specify --to <peer_id> or --url <http://host:port>")
	}

	if *clipboard {
		raw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/beam/clipboard", map[string]any{
			"peer_id":         *peerID,
			"target_url":      *targetURL,
			"text":            *text,
			"filename":        *filename,
			"require_consent": *requireConsent,
		})
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}

	var filePath string
	if fs.NArg() > 0 {
		filePath = fs.Arg(0)
	}
	if filePath == "" && *text == "" {
		return errors.New("provide a file path, --text, or --clipboard")
	}

	// The beam endpoint no longer auto-pairs or accepts caller-named server
	// paths. Establish the pairing through the explicit lock endpoint, then
	// hand the session to beam/file.
	lockRaw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/gaze/lock", map[string]any{
		"peer_id":      *peerID,
		"target_url":   *targetURL,
		"auto_confirm": true,
	})
	if err != nil {
		return fmt.Errorf("establish pairing before send: %w", err)
	}
	var locked model.GazeSession
	if err := json.Unmarshal(lockRaw, &locked); err != nil {
		return err
	}

	var raw []byte
	if filePath != "" {
		raw, err = doBeamFileMultipart(*daemonURL, map[string]string{
			"peer_id":    *peerID,
			"target_url": *targetURL,
			"session_id": locked.SessionID,
			"filename":   *filename,
		}, filePath)
	} else {
		raw, err = doAPI(http.MethodPost, *daemonURL, "/api/v1/beam/file", map[string]any{
			"peer_id":         *peerID,
			"target_url":      *targetURL,
			"session_id":      locked.SessionID,
			"text_content":    *text,
			"filename":        *filename,
			"require_consent": *requireConsent,
		})
	}
	if err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(raw))
		return nil
	}
	var rec model.TransferRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return err
	}
	fmt.Printf("BEAM COMPLETE [%s]\n  File:   %s (%d bytes)\n  Peer:   %s  Sigil: %s\n  SHA256: %s (verified=%v)\n",
		rec.Status, rec.Filename, rec.TotalBytes, rec.PeerName, rec.Sigil, rec.SHA256, rec.SHA256Verified)
	return nil
}

func runPack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ExitOnError)
	cwd := fs.String("cwd", ".", "Workspace directory to pack (v1 capsule)")
	summary := fs.String("summary", "", "Optional context summary")
	intent := fs.String("intent", "", "Prompt intent for receiver's AI Agent")
	agent := fs.String("agent", "", "Preferred target agent (claude-code|codex|antigravity|persona|buffin)")
	excerpts := fs.Bool("excerpts", false, "Include redacted excerpts of key files (v1 capsule)")
	outFile := fs.String("out", "", "Output file (.agctx.json for v1, .tar.gz for --session Bundle v2)")
	sessionRef := fs.String("session", "", "Bundle v2 session selector RUNTIME:SESSION_ID (e.g. claude-code:<uuid>)")
	messageLimit := fs.Int("messages", model.BundleDefaultMessages, "Bundle v2 recent-message window (max 50)")
	includeDiff := fs.Bool("diff", true, "Bundle v2: include redacted git diff")
	includeFileExcerpts := fs.Bool("file-excerpts", true, "Bundle v2: include redacted key-file excerpts")
	_ = parseFlagsFlexible(fs, args)

	hostname, _ := os.Hostname()
	sender := model.CapsuleSender{
		PeerID:      "local-cli",
		DisplayName: strings.TrimSuffix(hostname, ".local"),
	}

	// Bundle v2 lane: real session messages + git state + redaction report.
	if strings.TrimSpace(*sessionRef) != "" {
		runtime, sessionID, ok := contextbundle.ParseSessionRef(*sessionRef)
		if !ok {
			return errors.New("invalid --session selector; want RUNTIME:SESSION_ID (runtime: claude-code|codex|antigravity)")
		}
		scanner := contextbundle.NewScanner(contextbundle.Roots{})
		ref, err := scanner.Find(context.Background(), runtime, sessionID)
		if err != nil {
			return err
		}
		bundle, err := contextbundle.PackBundle(context.Background(), contextbundle.PackOptions{
			Ref:                 ref,
			MessageLimit:        *messageLimit,
			IncludeDiff:         *includeDiff,
			IncludeFileExcerpts: *includeFileExcerpts,
			Sender:              sender,
			Summary:             *summary,
			PromptIntent:        *intent,
			TargetAgent:         *agent,
		})
		if err != nil {
			return err
		}
		tarBytes, err := bundle.TarBytes()
		if err != nil {
			return err
		}
		out := strings.TrimSpace(*outFile)
		if out == "" {
			out = fmt.Sprintf("gazedrop-context-%s.tar.gz", bundle.Manifest.BundleID)
		}
		if err := os.WriteFile(out, tarBytes, 0o600); err != nil {
			return err
		}
		r := bundle.Manifest.Redaction
		fmt.Printf("Packed Context Bundle v2 -> %s (%d bytes)\n", out, len(tarBytes))
		fmt.Printf("  bundle=%s runtime=%s session=%s\n", bundle.Manifest.BundleID, runtime, sessionID)
		fmt.Printf("  repo=%s branch=%s messages=%d open_files=%d\n",
			bundle.Manifest.Source.RepoName, bundle.Manifest.Source.Branch,
			bundle.Manifest.Selection.MessageCount, len(bundle.Manifest.Selection.OpenFiles))
		fmt.Printf("  redaction: %d secret hits, %d PII hits, %d filtered files (rules %s)\n",
			r.SecretHits, r.PIIHits, r.FilteredFiles, r.RulesVersion)
		return nil
	}

	cap, err := capsule.PackWorkspace(context.Background(), capsule.PackOptions{
		CWD:             *cwd,
		Sender:          sender,
		Summary:         *summary,
		PromptIntent:    *intent,
		TargetAgent:     *agent,
		IncludeExcerpts: *excerpts,
	})
	if err != nil {
		return err
	}

	raw, err := json.MarshalIndent(cap, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if strings.TrimSpace(*outFile) != "" {
		if err := os.WriteFile(*outFile, raw, 0o600); err != nil {
			return err
		}
		fmt.Printf("Packed Context Capsule -> %s (repo=%s branch=%s key_files=%d redactions=%d)\n",
			*outFile, cap.RepoName, cap.Branch, len(cap.KeyFiles), cap.Redactions)
		return nil
	}
	_, err = os.Stdout.Write(raw)
	return err
}

func runSessions(args []string) error {
	fs := flag.NewFlagSet("sessions", flag.ExitOnError)
	cwd := fs.String("cwd", "", "Filter sessions whose workspace is this directory or below")
	asJSON := fs.Bool("json", false, "Output raw JSON")
	_ = parseFlagsFlexible(fs, args)

	refs, err := contextbundle.NewScanner(contextbundle.Roots{}).Scan(context.Background(), *cwd)
	if err != nil {
		return err
	}
	if *asJSON {
		raw, err := json.MarshalIndent(map[string]any{"sessions": refs}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}
	fmt.Printf("AGENT SESSIONS (%d):\n", len(refs))
	if len(refs) == 0 {
		fmt.Println("  (no readable Claude Code/Codex/Antigravity session transcripts found)")
		return nil
	}
	for _, ref := range refs {
		title := ref.Title
		if len([]rune(title)) > 48 {
			title = string([]rune(title)[:48]) + "…"
		}
		fmt.Printf("  - %s:%s  %s@%s  msgs=%d  last=%s\n",
			ref.Runtime, ref.SessionID, ref.RepoName, ref.Branch, ref.MessageCount, ref.LastActivityAt)
		fmt.Printf("      title: %s\n", title)
	}
	fmt.Println("\nPack one with: gazedrop pack --session <runtime>:<session-id> --out bundle.tar.gz")
	return nil
}

func runBeamContext(args []string) error {
	fs := flag.NewFlagSet("beam-context", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	peerID := fs.String("to", "", "Target peer_id")
	targetURL := fs.String("url", "", "Target peer HTTP URL")
	cwd := fs.String("cwd", "", "Workspace directory to pack & beam (v1)")
	capsuleFile := fs.String("capsule", "", "Existing .agctx.json file to beam (v1)")
	sessionRef := fs.String("session", "", "Bundle v2 session selector RUNTIME:SESSION_ID")
	messageLimit := fs.Int("messages", model.BundleDefaultMessages, "Bundle v2 recent-message window (max 50)")
	summary := fs.String("summary", "", "Context summary")
	intent := fs.String("intent", "", "Prompt intent for receiver's AI Agent")
	agent := fs.String("agent", "", "Preferred target agent")
	excerpts := fs.Bool("excerpts", false, "Include redacted file excerpts")
	_ = parseFlagsFlexible(fs, args)

	if *peerID == "" && *targetURL == "" {
		return errors.New("specify --to <peer_id> or --url <http://host:port>")
	}

	// Bundle v2: establish an explicit pairing first, then ask the daemon to
	// pack the selected local session and stream the tar to the peer.
	if strings.TrimSpace(*sessionRef) != "" {
		if _, _, ok := contextbundle.ParseSessionRef(*sessionRef); !ok {
			return errors.New("invalid --session selector; want RUNTIME:SESSION_ID")
		}
		lockRaw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/gaze/lock", map[string]any{
			"peer_id":      *peerID,
			"target_url":   *targetURL,
			"auto_confirm": true,
		})
		if err != nil {
			return fmt.Errorf("establish pairing before bundle beam: %w", err)
		}
		var locked model.GazeSession
		if err := json.Unmarshal(lockRaw, &locked); err != nil || locked.SessionID == "" {
			return fmt.Errorf("gaze/lock did not return a session: %s", string(lockRaw))
		}
		raw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/context-bundle/beam", map[string]any{
			"peer_id":       *peerID,
			"target_url":    *targetURL,
			"session_id":    locked.SessionID,
			"session_ref":   *sessionRef,
			"message_limit": *messageLimit,
			"summary":       *summary,
			"prompt_intent": *intent,
			"target_agent":  *agent,
		})
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}

	payload := map[string]any{
		"peer_id":          *peerID,
		"target_url":       *targetURL,
		"cwd":              *cwd,
		"summary":          *summary,
		"prompt_intent":    *intent,
		"target_agent":     *agent,
		"include_excerpts": *excerpts,
	}
	if *capsuleFile != "" {
		b, err := os.ReadFile(*capsuleFile)
		if err != nil {
			return err
		}
		var cap model.ContextCapsule
		if err := json.Unmarshal(b, &cap); err != nil {
			return fmt.Errorf("invalid capsule JSON: %w", err)
		}
		payload["capsule"] = cap
	} else if *cwd == "" && *summary == "" && *intent == "" {
		wd, _ := os.Getwd()
		payload["cwd"] = wd
	}

	raw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/beam/capsule", payload)
	if err != nil {
		return err
	}
	fmt.Println(string(raw))
	return nil
}

func runInbox(args []string) error {
	fs := flag.NewFlagSet("inbox", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	pendingOnly := fs.Bool("pending", false, "Show only items awaiting receiver consent")
	asJSON := fs.Bool("json", false, "Output raw JSON")
	_ = parseFlagsFlexible(fs, args)

	path := "/api/v1/inbox"
	if *pendingOnly {
		path += "?status=pending_approval"
	}
	raw, err := doAPI(http.MethodGet, *daemonURL, path, nil)
	if err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(raw))
		return nil
	}
	var resp struct {
		Items        []model.InboxItem `json:"items"`
		PendingCount int               `json:"pending_count"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	fmt.Printf("INBOX (%d items, %d pending approval):\n", len(resp.Items), resp.PendingCount)
	for _, it := range resp.Items {
		title := it.Kind
		if it.Capsule != nil {
			title = fmt.Sprintf("%s (%s): %s", it.Capsule.RepoName, it.Capsule.Branch, it.Capsule.PromptIntent)
		} else if it.Transfer != nil {
			title = it.Transfer.Filename
		}
		fmt.Printf("  - %s [%s] from=%s sigil=[%s] %s\n", it.ID, it.Status, it.Sender.DisplayName, it.Sigil, title)
	}
	return nil
}

func runApprove(args []string) error {
	fs := flag.NewFlagSet("approve", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	dispatch := fs.Bool("dispatch", false, "Dispatch approved capsule to local AI Agent")
	agent := fs.String("agent", "", "Target local AI Agent (claude-code|codex|antigravity|persona|buffin|auto)")
	_ = parseFlagsFlexible(fs, args)

	if fs.NArg() < 1 {
		return errors.New("usage: gazedrop approve <ITEM_ID> [--dispatch] [--agent NAME]")
	}
	id := fs.Arg(0)
	action := "save"
	if *dispatch {
		action = "dispatch"
	}
	raw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/inbox/"+url.PathEscape(id)+"/approve", map[string]any{
		"action":       action,
		"target_agent": *agent,
	})
	if err != nil {
		return err
	}
	fmt.Println(string(raw))
	return nil
}

func runReject(args []string) error {
	fs := flag.NewFlagSet("reject", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	reason := fs.String("reason", "", "Optional rejection reason")
	_ = parseFlagsFlexible(fs, args)

	if fs.NArg() < 1 {
		return errors.New("usage: gazedrop reject <ITEM_ID> [--reason TEXT]")
	}
	id := fs.Arg(0)
	raw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/inbox/"+url.PathEscape(id)+"/reject", map[string]any{
		"reason": *reason,
	})
	if err != nil {
		return err
	}
	fmt.Println(string(raw))
	return nil
}

func runWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	_ = parseFlagsFlexible(fs, args)

	wsURL := strings.Replace(*daemonURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)
	wsURL = strings.TrimRight(wsURL, "/") + "/ws"

	hdr := http.Header{}
	if tok := strings.TrimSpace(os.Getenv("GAZEDROP_CONTROL_TOKEN")); tok != "" {
		hdr.Set("X-GazeDrop-Control-Token", tok)
	}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		return fmt.Errorf("connect WS %s: %w", wsURL, err)
	}
	defer conn.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		fmt.Println(string(msg))
	}
}

func runScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	hint := fs.String("hint", "", "Optional focus hint for the scanned object")
	locale := fs.String("locale", "zh-CN", "Output locale (zh-CN or en)")
	asJSON := fs.Bool("json", false, "Output raw JSON")
	_ = parseFlagsFlexible(fs, args)

	if fs.NArg() < 1 {
		return errors.New("usage: gazedrop scan <IMAGE_PATH> [--hint TEXT] [--locale zh-CN|en]")
	}
	raw, err := doAPI(http.MethodPost, *daemonURL, "/api/v1/scan/analyze", model.KiroshiScanRequest{
		ImagePath: fs.Arg(0),
		Hint:      *hint,
		Locale:    *locale,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		fmt.Println(string(raw))
		return nil
	}
	var res model.KiroshiScanResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return err
	}
	fmt.Printf("KIROSHI SCAN [%s] (%s · %.0f%%)\n", res.EntityName, res.AnalyzerBackend, res.Confidence*100)
	fmt.Printf("  Category: %s\n", res.Category)
	fmt.Printf("  Summary:  %s\n", res.Summary)
	for _, sp := range res.Specs {
		fmt.Printf("  - %s: %s\n", sp.Label, sp.Value)
	}
	return nil
}

func runMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	daemonURL := fs.String("daemon-url", defaultDaemonURL(), "Local gazedropd base URL")
	controlToken := fs.String("control-token", os.Getenv("GAZEDROP_CONTROL_TOKEN"), "Optional control token")
	_ = parseFlagsFlexible(fs, args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mcp.NewServer(*daemonURL, *controlToken, nil)
	return srv.ServeStdio(ctx, os.Stdin, os.Stdout)
}
