package server

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/contextbundle"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/discovery"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/events"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/handshake"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/notify"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/scan"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/transfer"
)

const Version = "0.1.0"

// Config configures the GazeDrop XR HTTP/WS daemon server.
type Config struct {
	WebUI            http.Handler
	ListenAddr       string
	PeerID           string
	DisplayName      string
	DeviceKind       string
	AvatarColor      string
	DownloadsDir     string
	StagingDir       string
	LegacyPendingDir string
	InboxDir         string
	// BundleDir stores received Context Bundle v2 directories and their staging
	// area (default ~/.gazedrop/bundles).
	BundleDir string
	// ContextBundleRoots overrides native agent session store roots (tests).
	ContextBundleRoots contextbundle.Roots
	SyncClipboard      bool
	DispatchExec       bool
	DisableMDNS        bool
	DisableScan        bool
	DisableNotify      bool
	// ControlToken, when non-empty, requires every loopback owner/control route
	// to present X-GazeDrop-Control-Token with the same value. Empty keeps the
	// loopback-only boundary for backward compatibility with the same-origin Web
	// companion and local CLI defaults.
	ControlToken string
	// NotifyLocale forces the native notification language ("zh-CN"|"en").
	// Empty resolves GAZEDROP_LOCALE/LANG and defaults to zh-CN.
	NotifyLocale string
	// HandshakeLimiter optionally overrides the default per-IP handshake rate
	// limiter (used by tests). Nil installs handshake.NewRateLimiter defaults.
	HandshakeLimiter *handshake.RateLimiter
	HTTPClient       *http.Client
	DispatchFn       capsule.DispatchFunc
	BundleDispatchFn capsule.BundleDispatchFunc
	AgentScannerFn   func(context.Context) []model.ActiveAgent
	ScanOptions      scan.Options
}

// Server owns all GazeDrop XR subsystems and exposes the REST + WebSocket API.
type Server struct {
	cfg            Config
	startedAt      time.Time
	Hub            *events.Hub
	Registry       *discovery.Registry
	Handshake      *handshake.Manager
	handshakeLimit *handshake.RateLimiter
	Transfer       *transfer.Manager
	Inbox          *capsule.InboxManager
	BundleScanner  *contextbundle.Scanner
	Scanner        *scan.Analyzer
	Notifier       *notify.Notifier
	handler        http.Handler
	stopCleanup    context.CancelFunc
	cleanupDone    chan struct{}
	receiptLock    *os.File
}

// New constructs a fully wired GazeDrop XR server.
func New(cfg Config) *Server {
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		cfg.ListenAddr = fmt.Sprintf(":%d", model.DefaultPort)
	}
	port := parsePort(cfg.ListenAddr, model.DefaultPort)

	hub := events.NewHub()
	notifier := notify.NewWithLocale(!cfg.DisableNotify, notify.Locale(cfg.NotifyLocale))
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}

	reg := discovery.NewRegistry(discovery.Options{
		PeerID:         cfg.PeerID,
		DisplayName:    cfg.DisplayName,
		DeviceKind:     cfg.DeviceKind,
		AvatarColor:    cfg.AvatarColor,
		Port:           port,
		DisableMDNS:    cfg.DisableMDNS,
		DisableScan:    cfg.DisableScan,
		HTTPClient:     httpClient,
		AgentScannerFn: cfg.AgentScannerFn,
		OnPeerUpdated: func(card model.IdentityCard) {
			hub.Publish("peer.updated", card)
		},
		OnPeerLost: func(card model.IdentityCard) {
			hub.Publish("peer.lost", card)
		},
	})

	// Pairing credentials and selected files belong only to the selected endpoint.
	peerClient := *httpClient
	peerClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	hs := handshake.NewManager(&peerClient)
	hsLimit := cfg.HandshakeLimiter
	if hsLimit == nil {
		hsLimit = handshake.NewRateLimiter(handshake.DefaultHandshakeRateLimit, handshake.DefaultHandshakeRateWindow)
	}
	inbox := capsule.NewInboxManager(capsule.InboxOptions{
		LocalPeerID:      reg.Self().PeerID,
		PairingActive:    func(id string) bool { p, ok := hs.Get(id); return ok && p.Status == "locked" },
		InboxDir:         cfg.InboxDir,
		BundleDir:        cfg.BundleDir,
		DispatchExec:     cfg.DispatchExec,
		Hub:              hub,
		Notifier:         notifier,
		HTTPClient:       &peerClient,
		DispatchFn:       cfg.DispatchFn,
		BundleDispatchFn: cfg.BundleDispatchFn,
	})
	bundleScanner := contextbundle.NewScanner(cfg.ContextBundleRoots)

	fileClient := peerClient
	if cfg.HTTPClient == nil {
		fileClient.Timeout = 30 * time.Minute
	}
	xfer := transfer.NewManager(transfer.Options{
		LocalPeerID:      reg.Self().PeerID,
		DownloadsDir:     cfg.DownloadsDir,
		StagingDir:       cfg.StagingDir,
		SyncClipboard:    cfg.SyncClipboard,
		Hub:              hub,
		Notifier:         notifier,
		HTTPClient:       &fileClient,
		OnReceiptExpired: inbox.ForgetFile,
		OnPendingFile: func(rec model.TransferRecord, sigil string, sigilSymbols []string) {
			inbox.AddPendingFile(rec, sigil, sigilSymbols)
		},
	})
	inbox.SetFileHooks(capsule.FileDecisionHooks{
		Approve: xfer.FinalizePendingFile,
		Reject:  xfer.RejectPendingFile,
	})

	scanner := scan.NewAnalyzer(cfg.ScanOptions)

	s := &Server{
		cfg:            cfg,
		startedAt:      time.Now().UTC(),
		Hub:            hub,
		Registry:       reg,
		Handshake:      hs,
		handshakeLimit: hsLimit,
		Transfer:       xfer,
		Inbox:          inbox,
		BundleScanner:  bundleScanner,
		Scanner:        scanner,
		Notifier:       notifier,
	}

	hub.SetSnapshotProvider(func() any {
		return map[string]any{
			"self":      s.Registry.Self(),
			"peers":     s.Registry.ListPeers(),
			"sessions":  s.Handshake.List(),
			"inbox":     s.Inbox.List(""),
			"transfers": s.Transfer.List(),
		}
	})

	s.handler = s.buildRouter()
	return s
}

// Start starts discovery and background maintenance loops.
func (s *Server) Start(ctx context.Context) (startErr error) {
	dir, err := lockReceiptDirectory(s.Transfer.ReceiptDirectory())
	if err != nil {
		return err
	}
	if dir != nil {
		defer func() {
			if startErr != nil {
				dir.Close()
			}
		}()
	}
	receipts, err := s.Transfer.Restore()
	if err != nil {
		return fmt.Errorf("open local received files: %w", err)
	}
	for _, receipt := range receipts {
		s.Inbox.RestoreFile(receipt.Record, receipt.ComparisonFingerprint)
	}
	if s.cfg.LegacyPendingDir != "" {
		if err := s.Inbox.ImportLegacyPending(s.cfg.LegacyPendingDir); err != nil {
			return err
		}
	}
	if err := s.Registry.Start(ctx); err != nil {
		s.Inbox.CloseLegacyPending()
		return err
	}
	if !transfer.ReceiptRecoverySupported {
		return nil
	}
	s.receiptLock = dir
	run, cancel := context.WithCancel(ctx)
	s.stopCleanup = cancel
	done := make(chan struct{})
	s.cleanupDone = done
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-run.Done():
				return
			case now := <-ticker.C:
				s.Inbox.PruneTextExcerpts(now)
				s.Inbox.PruneBundles(now)
				if err := s.Transfer.PruneRecovered(now); err != nil {
					log.Print("could not clean up expired file receipts; will retry")
				}
			}
		}
	}()
	return nil
}

// Stop stops background services cleanly.
func (s *Server) Stop() {
	if s.stopCleanup != nil {
		s.stopCleanup()
		<-s.cleanupDone
	}
	s.Registry.Stop()
	s.Inbox.CloseLegacyPending()
	if s.receiptLock != nil {
		s.receiptLock.Close()
		s.receiptLock = nil
	}
}

// Handler returns the HTTP handler for net/http or httptest.
func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) buildRouter() http.Handler {
	mux := http.NewServeMux()

	// Public & LAN Peer-to-Peer endpoints
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/self", s.handleSelf)
	mux.HandleFunc("POST /api/v1/peers/announce", s.handlePeerAnnounce)
	mux.HandleFunc("POST /api/v1/handshake/init", s.handleHandshakeInit)
	mux.HandleFunc("POST /api/v1/handshake/confirm", s.handleHandshakeConfirm)
	mux.HandleFunc("POST /api/v1/transfers/upload", s.handleTransferUpload)
	mux.HandleFunc("POST /api/v1/transfers/init", s.handleTransferInit)
	mux.HandleFunc("PUT /api/v1/transfers/{id}/chunk", s.handleTransferChunk)
	mux.HandleFunc("POST /api/v1/transfers/{id}/complete", s.handleTransferComplete)
	mux.HandleFunc("GET /api/v1/transfers/{id}/receipt", s.handleTransferReceipt)
	mux.HandleFunc("POST /api/v1/capsules/receive", s.handleCapsuleReceive)
	mux.HandleFunc("POST "+textExcerptPath, s.handleTextExcerpt)
	mux.HandleFunc("GET /api/v1/capsules/{id}/receipt", s.handleTextReceipt)
	// Context Bundle v2 tar lane (P2P paired face; auth inside the handler).
	mux.HandleFunc("POST /api/v1/context-bundles", s.handleContextBundleReceive)

	// Local control and event streams are available from the owner loopback connection.
	mux.Handle("GET /ws", s.requireLocalControl(http.HandlerFunc(s.Hub.ServeWS)))
	mux.Handle("GET /api/v1/peers", s.requireLocalControl(http.HandlerFunc(s.handlePeers)))
	mux.Handle("GET /api/v1/gaze/sessions", s.requireLocalControl(http.HandlerFunc(s.handleListSessions)))
	mux.Handle("POST /api/v1/gaze/lock", s.requireLocalControl(http.HandlerFunc(s.handleGazeLock)))
	mux.Handle("DELETE /api/v1/gaze/sessions/{id}", s.requireLocalControl(http.HandlerFunc(s.handleRevokeSession)))
	mux.Handle("POST /api/v1/beam/file", s.requireLocalControl(http.HandlerFunc(s.handleBeamFile)))
	mux.Handle("POST /api/v1/beam/clipboard", s.requireLocalControl(http.HandlerFunc(s.handleBeamClipboard)))
	mux.Handle("POST /api/v1/capsule/pack", s.requireLocalControl(http.HandlerFunc(s.handleCapsulePack)))
	mux.Handle("POST /api/v1/beam/capsule", s.requireLocalControl(http.HandlerFunc(s.handleBeamCapsule)))
	mux.Handle("GET /api/v1/context-bundle/sessions", s.requireLocalControl(http.HandlerFunc(s.handleContextBundleSessions)))
	mux.Handle("POST /api/v1/context-bundle/pack", s.requireLocalControl(http.HandlerFunc(s.handleContextBundlePack)))
	mux.Handle("POST /api/v1/context-bundle/beam", s.requireLocalControl(http.HandlerFunc(s.handleContextBundleBeam)))
	mux.Handle("GET /api/v1/transfers", s.requireLocalControl(http.HandlerFunc(s.handleListTransfers)))
	mux.Handle("GET /api/v1/transfers/{id}", s.requireLocalControl(http.HandlerFunc(s.handleGetTransfer)))
	mux.Handle("GET /api/v1/transfers/{id}/download", s.requireLocalControl(http.HandlerFunc(s.handleDownloadTransfer)))
	mux.Handle("GET /api/v1/inbox", s.requireLocalControl(http.HandlerFunc(s.handleListInbox)))
	mux.Handle("POST /api/v1/inbox/{id}/approve", s.requireLocalControl(http.HandlerFunc(s.handleApproveInbox)))
	mux.Handle("POST /api/v1/inbox/{id}/reject", s.requireLocalControl(http.HandlerFunc(s.handleRejectInbox)))
	mux.Handle("POST /api/v1/scan/analyze", s.requireLocalControl(http.HandlerFunc(s.handleScanAnalyze)))

	if s.cfg.WebUI != nil {
		mux.Handle("GET /", s.requireLocalControl(s.cfg.WebUI))
	}
	return corsMiddleware(mux)
}

// controlTokenHeader is the shared-secret header used by the local CLI and MCP
// client when the daemon is started with --control-token / GAZEDROP_CONTROL_TOKEN.
const controlTokenHeader = "X-GazeDrop-Control-Token"

func (s *Server) requireLocalControl(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemote(r.RemoteAddr) || !isLoopbackRemote(r.Host) {
			writeError(w, http.StatusForbidden, "local control requires a loopback connection")
			return
		}
		if expected := strings.TrimSpace(s.cfg.ControlToken); expected != "" {
			provided := strings.TrimSpace(r.Header.Get(controlTokenHeader))
			if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
				writeError(w, http.StatusUnauthorized, "valid local control token required")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	self := s.Registry.Self()
	if !isLoopbackRemote(r.RemoteAddr) || !isLoopbackRemote(r.Host) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "gazedropd", "protocol_version": model.ProtocolVersion})
		return
	}
	writeJSON(w, http.StatusOK, model.HealthResponse{
		Status:          "ok",
		Service:         "gazedropd",
		Version:         Version,
		PeerID:          self.PeerID,
		DisplayName:     self.DisplayName,
		DeviceKind:      self.DeviceKind,
		Port:            self.Port,
		UptimeSeconds:   int64(time.Since(s.startedAt).Seconds()),
		PeerCount:       len(s.Registry.ListPeers()),
		PendingInbox:    s.Inbox.PendingCount(),
		ProtocolVersion: model.ProtocolVersion,
	})
}

func (s *Server) handleSelf(w http.ResponseWriter, r *http.Request) {
	card := s.Registry.Self()
	card.Capabilities = append(card.Capabilities, capsule.TextExcerptKind, model.ContextBundleCap)
	if !isLoopbackRemote(r.RemoteAddr) || !isLoopbackRemote(r.Host) {
		// LAN peers only need identity, capabilities and reachable addresses
		// (the receipt peer-match reads peer_id). Do not expose local agent
		// activity or the OS-hostname-derived mDNS target over the HTTP face.
		card.ActiveAgents = nil
		card.Hostname = ""
	}
	writeJSON(w, http.StatusOK, card)
}

func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, model.PeersResponse{
		Self:              s.Registry.Self(),
		Peers:             s.Registry.ListPeers(),
		Sessions:          s.Handshake.List(),
		PendingInboxCount: s.Inbox.PendingCount(),
	})
}

func (s *Server) handlePeerAnnounce(w http.ResponseWriter, r *http.Request) {
	var card model.IdentityCard
	if err := json.NewDecoder(io.LimitReader(r.Body, 128*1024)).Decode(&card); err != nil {
		writeError(w, http.StatusBadRequest, "invalid identity card JSON: "+err.Error())
		return
	}
	if strings.TrimSpace(card.PeerID) == "" {
		writeError(w, http.StatusBadRequest, "peer_id is required")
		return
	}
	if len(card.Addresses) == 0 {
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() {
				card.Addresses = []string{ip.String()}
			}
		}
	}
	card.Source = "announce"
	var added bool
	if discovery.HasLoopbackRoute(card) {
		origin := r.Header.Get("Origin")
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		fetchSite := r.Header.Get("Sec-Fetch-Site")
		if !isLoopbackRemote(r.RemoteAddr) || !isLoopbackRemote(r.Host) ||
			(origin != "" && origin != scheme+"://"+r.Host) ||
			(fetchSite != "" && fetchSite != "same-origin" && fetchSite != "none") {
			writeError(w, http.StatusForbidden, "only the local owner can register a loopback forward")
			return
		}
		added = s.Registry.SetOwnerForward(card)
		if !added {
			writeError(w, http.StatusBadRequest, "invalid local forwarding identity or endpoint")
			return
		}
		card.Source = discovery.OwnerForwardSource
		card.Hostname = card.Addresses[0]
	} else {
		added = s.Registry.UpsertPeer(card, false)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"added": added,
		"peer":  card,
	})
}

func (s *Server) handleHandshakeInit(w http.ResponseWriter, r *http.Request) {
	if !s.handshakeLimit.Allow(clientRateKey(r.RemoteAddr)) {
		writeError(w, http.StatusTooManyRequests, "too many handshake requests from this address; slow down")
		return
	}
	var req model.HandshakeInitRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid handshake init JSON")
		return
	}
	resp, sess, err := s.Handshake.HandleInit(req, s.Registry.Self())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Hub.Publish("gaze_lock.pending", sess)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleHandshakeConfirm(w http.ResponseWriter, r *http.Request) {
	if !s.handshakeLimit.Allow(clientRateKey(r.RemoteAddr)) {
		writeError(w, http.StatusTooManyRequests, "too many handshake requests from this address; slow down")
		return
	}
	var req model.HandshakeConfirmRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid handshake confirm JSON")
		return
	}
	resp, sess, err := s.Handshake.HandleConfirm(req)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.Hub.Publish("gaze_lock.established", sess)
	writeJSON(w, http.StatusOK, resp)
}

// clientRateKey normalizes a TCP peer address to its IP host for per-IP rate
// limiting. Hostnames and unparseable values fall back to the raw address.
func clientRateKey(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return strings.TrimSpace(remoteAddr)
	}
	return strings.Trim(host, "[]")
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions": s.Handshake.List(),
	})
}

func (s *Server) handleGazeLock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PeerID      string `json:"peer_id"`
		TargetURL   string `json:"target_url"`
		TTLSeconds  int    `json:"ttl_seconds"`
		AutoConfirm *bool  `json:"auto_confirm"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid gaze lock request")
		return
	}
	targetURL, _, ok := s.Registry.ResolvePeerURL(req.PeerID, req.TargetURL)
	if !ok {
		writeError(w, http.StatusNotFound, "peer not found and no target_url provided")
		return
	}
	autoConfirm := true
	if req.AutoConfirm != nil {
		autoConfirm = *req.AutoConfirm
	}

	sess, err := s.Handshake.InitiateWithPeer(r.Context(), targetURL, s.Registry.Self(), req.TTLSeconds, autoConfirm)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if req.PeerID != "" && sess.PeerID != req.PeerID {
		s.Handshake.Revoke(sess.SessionID)
		writeError(w, http.StatusBadGateway, "selected device identity does not match pairing response")
		return
	}
	if sess.Status == "locked" {
		s.Hub.Publish("gaze_lock.established", sess)
	} else {
		s.Hub.Publish("gaze_lock.pending", sess)
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, live := s.Handshake.Revoke(id)
	if live {
		s.Inbox.PruneTextExcerpts(time.Now())
	}
	received, err := s.Transfer.RevokeReceiptSession(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record revocation; retry")
		return
	}
	if !live && !received {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if live {
		s.Hub.Publish("gaze_lock.closed", sess)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": sess})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) verifyPeerSession(r *http.Request, sessionID string) (model.GazeSession, error) {
	sid := strings.TrimSpace(sessionID)
	headerID := strings.TrimSpace(r.Header.Get("X-GazeDrop-Session"))
	if sid != "" && headerID != "" && sid != headerID {
		return model.GazeSession{}, errors.New("pairing identifiers do not match")
	}
	if sid == "" {
		sid = headerID
	}
	if sid == "" {
		return model.GazeSession{}, errors.New("paired session is required")
	}
	sess, ok := s.Handshake.VerifyToken(sid, peerToken(r))
	if !ok {
		return model.GazeSession{}, errors.New("invalid or expired Gaze-Lock session token")
	}
	return sess, nil
}

func peerToken(r *http.Request) string {
	if token := extractBearer(r.Header.Get("Authorization")); token != "" {
		return token
	}
	return strings.TrimSpace(r.Header.Get("X-GazeDrop-Token"))
}

func receivedFileFrom(sess model.GazeSession) transfer.ReceiveParams {
	expires, _ := time.Parse(time.RFC3339, sess.ExpiresAt)
	return transfer.ReceiveParams{
		SessionID: sess.SessionID, SenderID: sess.PeerID, SenderName: sess.PeerName,
		Sigil: sess.Sigil, SigilSymbols: sess.SigilSymbols, ReceiptFingerprint: sess.SigilFingerprint,
		ReceiptVerifier: transfer.ReceiptVerifier(sess.SessionToken), ReceiptExpiresAt: expires,
	}
}

func (s *Server) handleTransferUpload(w http.ResponseWriter, r *http.Request) {
	sess, err := s.verifyPeerSession(r, "")
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}

	filename := r.Header.Get("X-GazeDrop-Filename")
	if encoded := r.Header.Get("X-GazeDrop-Filename-UTF8"); encoded != "" {
		decoded, err := url.PathUnescape(encoded)
		if err != nil || !utf8.ValidString(decoded) {
			writeError(w, http.StatusBadRequest, "invalid encoded filename")
			return
		}
		filename = decoded
	}

	params := receivedFileFrom(sess)
	params.TransferID = r.Header.Get("X-GazeDrop-Transfer-ID")
	params.Filename = filename
	params.MimeType = r.Header.Get("X-GazeDrop-Mime")
	params.Kind = r.Header.Get("X-GazeDrop-Kind")
	params.ExpectedSHA256 = r.Header.Get("X-GazeDrop-SHA256")
	if sizeHdr := r.Header.Get("X-GazeDrop-Size"); sizeHdr != "" {
		n, err := strconv.ParseInt(sizeHdr, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "invalid transfer size")
			return
		}
		params.TotalBytes, params.SizeKnown = n, true
	} else if r.ContentLength >= 0 && !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
		params.TotalBytes, params.SizeKnown = r.ContentLength, true
	}

	var reader io.Reader = r.Body
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		mr, err := r.MultipartReader()
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
			return
		}
		var fileFound bool
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				writeError(w, http.StatusBadRequest, "read multipart part: "+err.Error())
				return
			}
			if part.FormName() == "file" {
				if params.Filename == "" {
					params.Filename = part.FileName()
				}
				if params.MimeType == "" {
					params.MimeType = part.Header.Get("Content-Type")
				}
				reader = part
				fileFound = true
				break
			}
		}
		if !fileFound {
			writeError(w, http.StatusBadRequest, "multipart form missing 'file' field")
			return
		}
	}

	rec, err := s.Transfer.ReceiveStream(params, reader)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "sha256 mismatch") {
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleTransferInit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TransferID     string `json:"transfer_id"`
		SessionID      string `json:"session_id"`
		SenderID       string `json:"sender_id"`
		SenderName     string `json:"sender_name"`
		Filename       string `json:"filename"`
		MimeType       string `json:"mime_type"`
		Kind           string `json:"kind"`
		TotalBytes     *int64 `json:"total_bytes"`
		ExpectedSHA256 string `json:"sha256"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid transfer init JSON")
		return
	}
	sess, err := s.verifyPeerSession(r, req.SessionID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	params := receivedFileFrom(sess)
	params.TransferID = req.TransferID
	params.Filename = req.Filename
	params.MimeType = req.MimeType
	params.Kind = req.Kind
	params.ExpectedSHA256 = req.ExpectedSHA256
	if req.TotalBytes != nil {
		params.TotalBytes = *req.TotalBytes
		params.SizeKnown = true
	}
	rec, chunkSize, err := s.Transfer.InitChunked(params)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"transfer":   rec,
		"chunk_size": chunkSize,
	})
}

func (s *Server) handleTransferChunk(w http.ResponseWriter, r *http.Request) {
	sess, err := s.verifyPeerSession(r, "")
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	id := r.PathValue("id")
	offsetStr := r.URL.Query().Get("offset")
	offset, err := strconv.ParseInt(offsetStr, 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "valid non-negative offset query parameter is required")
		return
	}
	rec, err := s.Transfer.WriteChunk(id, sess.SessionID, offset, r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleTransferComplete(w http.ResponseWriter, r *http.Request) {
	sess, err := s.verifyPeerSession(r, "")
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	id := r.PathValue("id")
	var req struct {
		SHA256 string `json:"sha256"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req)
	rec, err := s.Transfer.CompleteChunked(id, sess.SessionID, req.SHA256)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// The paired sender can see the receiver's decision without exposing local paths.
func (s *Server) handleTransferReceipt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, found := s.Transfer.Get(id)
	remote, managed, permitted := s.Transfer.LookupReadOnlyReceipt(id, strings.TrimSpace(r.Header.Get("X-GazeDrop-Session")), peerToken(r))
	if permitted {
		writeJSON(w, http.StatusOK, remote)
		return
	}
	sess, err := s.verifyPeerSession(r, "")
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	// A second handshake cannot replace the original authorization attached to a durable receipt.
	if managed || !found || rec.Direction != "receive" || rec.SessionID != sess.SessionID || rec.PeerID != sess.PeerID ||
		(rec.Status != "pending_approval" && rec.Status != "completed" && rec.Status != "rejected") {
		writeError(w, http.StatusNotFound, "receipt not found")
		return
	}
	rec.SavedPath = ""
	rec.Error = ""
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleCapsuleReceive(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed reading capsule payload")
		return
	}
	var wrapper struct {
		SessionID string                `json:"session_id"`
		Capsule   *model.ContextCapsule `json:"capsule"`
	}
	var cap model.ContextCapsule
	var sessionID string
	if err := json.Unmarshal(bodyBytes, &wrapper); err == nil && wrapper.Capsule != nil {
		cap = *wrapper.Capsule
		sessionID = wrapper.SessionID
	} else {
		if err := json.Unmarshal(bodyBytes, &cap); err != nil {
			writeError(w, http.StatusBadRequest, "invalid ContextCapsule JSON: "+err.Error())
			return
		}
	}

	sess, err := s.verifyPeerSession(r, sessionID)
	// A local owner may still import a legacy context capsule into the consent inbox.
	localImport := isLoopbackRemote(r.RemoteAddr) && isLoopbackRemote(r.Host) && sessionID == "" && r.Header.Get("X-GazeDrop-Session") == ""
	if err != nil && !localImport {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if sess.PeerID != "" {
		cap.Sender.PeerID = sess.PeerID
	}
	if sess.PeerName != "" {
		cap.Sender.DisplayName = sess.PeerName
	}
	if sess.PeerKind != "" {
		cap.Sender.DeviceKind = sess.PeerKind
	}

	item := s.Inbox.ReceiveCapsule(cap, sess.SessionID, sess.Sigil, sess.SigilSymbols)
	writeJSON(w, http.StatusAccepted, item)
}

func (s *Server) ensureOutboundSession(ctx context.Context, peerID, targetURL, sessionID string) (model.GazeSession, error) {
	if sessionID != "" {
		sess, ok := s.Handshake.Get(sessionID)
		if !ok || !sess.MatchesDestination(peerID, targetURL) {
			return model.GazeSession{}, errors.New("selected pairing is expired or does not match this device")
		}
		return sess, nil
	}
	if sess, ok := s.Handshake.FindActiveByPeer(peerID, targetURL); ok {
		return sess, nil
	}
	sess, err := s.Handshake.InitiateWithPeer(ctx, targetURL, s.Registry.Self(), 0, true)
	if err != nil {
		return model.GazeSession{}, err
	}
	if !sess.MatchesDestination(peerID, targetURL) {
		s.Handshake.Revoke(sess.SessionID)
		return model.GazeSession{}, errors.New("pairing did not match the selected device")
	}
	s.Hub.Publish("gaze_lock.established", sess)
	return sess, nil
}

// requireOutboundSession resolves an already-established pairing for an owner
// beam request. It never initiates a handshake: beam/file must not auto-pair an
// attacker-supplied target_url without an explicit owner lock action.
func (s *Server) requireOutboundSession(peerID, targetURL, sessionID string) (model.GazeSession, error) {
	if sessionID != "" {
		sess, ok := s.Handshake.Get(sessionID)
		if !ok || !sess.MatchesDestination(peerID, targetURL) {
			return model.GazeSession{}, errors.New("selected pairing is expired or does not match this device")
		}
		return sess, nil
	}
	if sess, ok := s.Handshake.FindActiveByPeer(peerID, targetURL); ok {
		return sess, nil
	}
	return model.GazeSession{}, errors.New("no established pairing for this destination; lock the device first")
}

func (s *Server) handleBeamFile(w http.ResponseWriter, r *http.Request) {
	var (
		transferID string
		peerID     string
		targetURL  string
		sessionID  string
		filename   string
		mimeType   string
		kind       string
		content    []byte
		stream     io.ReadSeeker
		streamSize int64
	)

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart beam request: "+err.Error())
			return
		}
		transferID = r.FormValue("transfer_id")
		peerID = r.FormValue("peer_id")
		targetURL = r.FormValue("target_url")
		sessionID = r.FormValue("session_id")
		kind = r.FormValue("kind")
		f, hdr, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "missing 'file' in multipart request")
			return
		}
		defer f.Close()
		if hdr.Size > s.Transfer.MaxBytes() {
			writeError(w, http.StatusRequestEntityTooLarge, "file exceeds the configured transfer limit")
			return
		}
		stream, streamSize = f, hdr.Size
		filename = firstNonEmpty(r.FormValue("filename"), hdr.Filename)
		mimeType = firstNonEmpty(r.FormValue("mime"), hdr.Header.Get("Content-Type"))
	} else {
		var req struct {
			TransferID    string `json:"transfer_id"`
			PeerID        string `json:"peer_id"`
			TargetURL     string `json:"target_url"`
			SessionID     string `json:"session_id"`
			FilePath      string `json:"file_path"`
			Filename      string `json:"filename"`
			Mime          string `json:"mime"`
			ContentBase64 string `json:"content_base64"`
			TextContent   string `json:"text_content"`
			Kind          string `json:"kind"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid beam file JSON: "+err.Error())
			return
		}
		// The HTTP control API never reads caller-named server paths: that
		// confused-deputy vector allowed a loopback/web caller to exfiltrate
		// arbitrary daemon-readable files. Clients upload bytes instead.
		if strings.TrimSpace(req.FilePath) != "" {
			writeError(w, http.StatusBadRequest, "file_path is no longer accepted by the beam API; upload the file content as multipart or content_base64")
			return
		}
		transferID = req.TransferID
		peerID = req.PeerID
		targetURL = req.TargetURL
		sessionID = req.SessionID
		filename = req.Filename
		mimeType = req.Mime
		kind = req.Kind
		if req.ContentBase64 != "" {
			decoded, err := base64.StdEncoding.DecodeString(req.ContentBase64)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid content_base64")
				return
			}
			content = decoded
		} else if req.TextContent != "" {
			content = []byte(req.TextContent)
			if kind == "" {
				kind = "clipboard"
			}
		}
	}

	resolvedURL, peerCard, ok := s.Registry.ResolvePeerURL(peerID, targetURL)
	if !ok {
		writeError(w, http.StatusNotFound, "peer not found; pass valid peer_id or target_url")
		return
	}
	if stream == nil && content == nil {
		writeError(w, http.StatusBadRequest, "content_base64, text_content, or multipart file is required")
		return
	}

	sess, err := s.requireOutboundSession(peerCard.PeerID, resolvedURL, sessionID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	rec, err := s.Transfer.SendFile(r.Context(), transfer.SendParams{
		TransferID:   transferID,
		TargetURL:    resolvedURL,
		PeerID:       firstNonEmpty(peerCard.PeerID, sess.PeerID),
		PeerName:     firstNonEmpty(peerCard.DisplayName, sess.PeerName),
		SessionID:    sess.SessionID,
		SessionToken: sess.SessionToken,
		Sigil:        sess.Sigil,
		Sender:       s.Registry.Self(),
		Filename:     filename,
		MimeType:     mimeType,
		Kind:         kind,
		Content:      content,
		Stream:       stream,
		StreamSize:   streamSize,
	})
	if err != nil {
		status := http.StatusBadGateway
		switch {
		case errors.Is(err, transfer.ErrInvalidTransferID):
			status = http.StatusBadRequest
		case errors.Is(err, transfer.ErrTransferIDInUse):
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleBeamClipboard(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PeerID    string `json:"peer_id"`
		TargetURL string `json:"target_url"`
		SessionID string `json:"session_id"`
		Text      string `json:"text"`
		Filename  string `json:"filename"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid beam clipboard JSON")
		return
	}
	text := req.Text
	if text == "" {
		var err error
		text, err = notify.ReadClipboardText(r.Context())
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read local clipboard: "+err.Error())
			return
		}
	}
	resolvedURL, peerCard, ok := s.Registry.ResolvePeerURL(req.PeerID, req.TargetURL)
	if !ok {
		writeError(w, http.StatusNotFound, "peer not found; pass valid peer_id or target_url")
		return
	}
	sess, err := s.ensureOutboundSession(r.Context(), peerCard.PeerID, resolvedURL, req.SessionID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	rec, err := s.Transfer.SendFile(r.Context(), transfer.SendParams{
		TargetURL:    resolvedURL,
		PeerID:       firstNonEmpty(peerCard.PeerID, sess.PeerID),
		PeerName:     firstNonEmpty(peerCard.DisplayName, sess.PeerName),
		SessionID:    sess.SessionID,
		SessionToken: sess.SessionToken,
		Sigil:        sess.Sigil,
		Sender:       s.Registry.Self(),
		Filename:     firstNonEmpty(req.Filename, fmt.Sprintf("clipboard-%d.txt", time.Now().Unix())),
		MimeType:     "text/plain; charset=utf-8",
		Kind:         "clipboard",
		Content:      []byte(text),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleCapsulePack(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CWD             string   `json:"cwd"`
		Summary         string   `json:"summary"`
		PromptIntent    string   `json:"prompt_intent"`
		TargetAgent     string   `json:"target_agent"`
		KeyFiles        []string `json:"key_files"`
		IncludeExcerpts bool     `json:"include_excerpts"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid capsule pack JSON")
		return
	}
	self := s.Registry.Self()
	cap, err := capsule.PackWorkspace(r.Context(), capsule.PackOptions{
		CWD: req.CWD,
		Sender: model.CapsuleSender{
			PeerID:      self.PeerID,
			DisplayName: self.DisplayName,
			DeviceKind:  self.DeviceKind,
			AvatarColor: self.AvatarColor,
		},
		Summary:         req.Summary,
		PromptIntent:    req.PromptIntent,
		TargetAgent:     req.TargetAgent,
		KeyFiles:        req.KeyFiles,
		IncludeExcerpts: req.IncludeExcerpts,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cap)
}

func (s *Server) handleBeamCapsule(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PeerID          string                `json:"peer_id"`
		TargetURL       string                `json:"target_url"`
		SessionID       string                `json:"session_id"`
		Capsule         *model.ContextCapsule `json:"capsule"`
		CWD             string                `json:"cwd"`
		RepoName        string                `json:"repo_name"`
		Branch          string                `json:"branch"`
		Summary         string                `json:"summary"`
		PromptIntent    string                `json:"prompt_intent"`
		TargetAgent     string                `json:"target_agent"`
		KeyFiles        []string              `json:"key_files"`
		IncludeExcerpts bool                  `json:"include_excerpts"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid beam capsule JSON: "+err.Error())
		return
	}
	resolvedURL, peerCard, ok := s.Registry.ResolvePeerURL(req.PeerID, req.TargetURL)
	if !ok {
		writeError(w, http.StatusNotFound, "peer not found; pass valid peer_id or target_url")
		return
	}

	self := s.Registry.Self()
	sender := model.CapsuleSender{
		PeerID:      self.PeerID,
		DisplayName: self.DisplayName,
		DeviceKind:  self.DeviceKind,
		AvatarColor: self.AvatarColor,
	}

	var cap model.ContextCapsule
	if req.Capsule != nil {
		cap = *req.Capsule
		if cap.Sender.PeerID == "" {
			cap.Sender = sender
		}
	} else if req.CWD != "" {
		packed, err := capsule.PackWorkspace(r.Context(), capsule.PackOptions{
			CWD:             req.CWD,
			Sender:          sender,
			Summary:         req.Summary,
			PromptIntent:    req.PromptIntent,
			TargetAgent:     req.TargetAgent,
			KeyFiles:        req.KeyFiles,
			IncludeExcerpts: req.IncludeExcerpts,
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		cap = packed
	} else {
		cap = model.ContextCapsule{
			Version:      model.CapsuleVersion,
			Sender:       sender,
			RepoName:     firstNonEmpty(req.RepoName, "workspace"),
			Branch:       firstNonEmpty(req.Branch, "main"),
			Summary:      req.Summary,
			KeyFiles:     req.KeyFiles,
			PromptIntent: req.PromptIntent,
			TargetAgent:  req.TargetAgent,
			Timestamp:    model.NowRFC3339(),
		}
	}

	sess, err := s.ensureOutboundSession(r.Context(), peerCard.PeerID, resolvedURL, req.SessionID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if sess.Sigil != "" {
		cap.Sender.Sigil = sess.Sigil
	}

	remoteItem, err := s.Inbox.SendCapsule(r.Context(), resolvedURL, sess.SessionID, sess.SessionToken, cap)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sent":              true,
		"session":           sess,
		"capsule":           cap,
		"remote_inbox_item": remoteItem,
	})
}

func (s *Server) handleListTransfers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"transfers": s.Transfer.List(),
	})
}

func (s *Server) handleGetTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.Transfer.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "transfer not found")
		return
	}
	if rec.Direction == "send" && rec.Status == "pending_approval" {
		session, _ := s.Handshake.Get(rec.SessionID)
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		rec, _ = s.Transfer.RefreshReceipt(ctx, rec, session)
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDownloadTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.Transfer.Get(id)
	if !ok || rec.SavedPath == "" {
		writeError(w, http.StatusNotFound, "saved transfer file not found")
		return
	}
	if _, err := os.Stat(rec.SavedPath); err != nil {
		writeError(w, http.StatusNotFound, "saved file no longer on disk")
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(rec.SavedPath)))
	if rec.MimeType != "" {
		w.Header().Set("Content-Type", rec.MimeType)
	}
	http.ServeFile(w, r, rec.SavedPath)
}

func (s *Server) handleListInbox(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	writeJSON(w, http.StatusOK, map[string]any{
		"items":         s.Inbox.List(status),
		"pending_count": s.Inbox.PendingCount(),
	})
}

func (s *Server) handleApproveInbox(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Action      string `json:"action"`
		TargetAgent string `json:"target_agent"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
	if item, ok := s.Inbox.Get(id); ok && item.Purpose == capsule.TextExcerptKind {
		decoder.DisallowUnknownFields()
		var trailing any
		if decoder.Decode(&req) != nil || decoder.Decode(&trailing) != io.EOF {
			writeError(w, http.StatusBadRequest, "invalid_excerpt_decision")
			return
		}
	} else {
		_ = decoder.Decode(&req)
	}
	item, err := s.Inbox.Approve(r.Context(), id, capsule.ApproveOptions{
		Action:      req.Action,
		TargetAgent: req.TargetAgent,
	})
	if errors.Is(err, capsule.ErrLegacyApproval) || errors.Is(err, capsule.ErrExcerptAction) {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleRejectInbox(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req)
	item, err := s.Inbox.Reject(id, req.Reason)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleScanAnalyze(w http.ResponseWriter, r *http.Request) {
	var req model.KiroshiScanRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 24<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid scan analyze JSON: "+err.Error())
		return
	}
	result, err := s.Scanner.Analyze(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Hub.Publish("scan.completed", result)
	writeJSON(w, http.StatusOK, result)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !isAllowedOrigin(origin, r.Host) {
				// Reject at the middleware for every method, including simple
				// cross-origin POSTs that would otherwise reach the handler.
				writeError(w, http.StatusForbidden, "untrusted browser origin")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-GazeDrop-Session, X-GazeDrop-Token, X-GazeDrop-Control-Token, X-GazeDrop-Transfer-ID, X-GazeDrop-Sender-ID, X-GazeDrop-Sender-Name, X-GazeDrop-Filename, X-GazeDrop-Filename-UTF8, X-GazeDrop-Mime, X-GazeDrop-Size, X-GazeDrop-SHA256, X-GazeDrop-Kind, X-GazeDrop-Require-Consent, X-GazeDrop-Bundle-ID, X-GazeDrop-Bundle-Bytes")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// devOrigins are the explicit Vite dev/preview origins used while developing
// the React companion against this daemon. They are fixed ports, not a wildcard
// over every loopback port.
var devOrigins = map[string]bool{
	"http://127.0.0.1:5179": true,
	"http://localhost:5179": true,
	"http://127.0.0.1:4179": true,
	"http://localhost:4179": true,
}

// isAllowedOrigin permits only the daemon's own browser origin (Origin host:port
// exactly matching the request Host, which covers the same-origin built WebUI
// and the Vite proxy) plus the fixed local Vite dev/preview origins. Arbitrary
// loopback origins on other ports (other local dev servers, malicious local
// pages) are no longer reflected.
func isAllowedOrigin(origin, requestHost string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Path != "" || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if strings.EqualFold(u.Host, strings.TrimSpace(requestHost)) && requestHost != "" {
		return true
	}
	return devOrigins[strings.ToLower(origin)]
}

func isLoopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func extractBearer(authHeader string) string {
	parts := strings.Fields(strings.TrimSpace(authHeader))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

func parsePort(listenAddr string, fallback int) int {
	_, portStr, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return fallback
	}
	if p, err := strconv.Atoi(portStr); err == nil && p > 0 {
		return p
	}
	return fallback
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{
		"error":  message,
		"status": status,
	})
}
