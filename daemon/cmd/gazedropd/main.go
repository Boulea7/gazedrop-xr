package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/discovery"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/notices"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/server"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/transfer"
)

func main() {
	var (
		listenAddr       = flag.String("listen", fmt.Sprintf(":%d", model.DefaultPort), "HTTP/WebSocket listen address (e.g. :9499 or 127.0.0.1:9499)")
		peerForward      string
		peerID           = flag.String("peer-id", "", "Fixed peer ID (default: stored with this companion's staged files)")
		displayName      = flag.String("name", "", "Public display name advertised over mDNS")
		deviceKind       = flag.String("kind", "", "Device kind: mac | pico-space-pro | linux | windows")
		avatarColor      = flag.String("color", "", "Avatar halo hex color (e.g. #00F0FF)")
		downloadsDir     = flag.String("downloads-dir", "", "Directory for received files (default ~/Downloads/GazeDrop)")
		stagingDir       = flag.String("staging-dir", "", "Private directory for pending file transfers")
		legacyPendingDir = flag.String("legacy-pending-dir", "", "Private absolute directory of exported legacy pending inbox capsules (reject only)")
		webDir           = flag.String("web-dir", "", "Optional built companion web/dist directory for the loopback owner")
		inboxDir         = flag.String("inbox-dir", "", "Directory for approved context capsules (default ~/.gazedrop/inbox)")
		bundleDir        = flag.String("bundle-dir", "", "Directory for approved Context Bundle v2 archives and staging (default ~/.gazedrop/bundles)")
		_                = flag.String("file-consent", "prompt", "Legacy option. Received files always require approval.")
		syncClipboard    = flag.Bool("sync-clipboard", false, "Copy approved clipboard text to local OS clipboard")
		dispatchExec     = flag.Bool("dispatch-exec", false, "Execute local AI Agent CLI automatically after explicit capsule dispatch approval")
		noMDNS           = flag.Bool("no-mdns", false, "Disable _gazedrop._tcp.local. mDNS advertiser & browser")
		noAgentScan      = flag.Bool("no-agent-scan", false, "Disable live local AI agent process scanning")
		noNotify         = flag.Bool("no-notify", false, "Disable native macOS notifications")
		notifyLocale     = flag.String("notify-locale", "", "Notification language: zh-CN or en (default: GAZEDROP_LOCALE/LANG, then zh-CN)")
		controlToken     = flag.String("control-token", os.Getenv("GAZEDROP_CONTROL_TOKEN"), "Optional shared secret required by loopback control routes (also GAZEDROP_CONTROL_TOKEN)")
		showVersion      = flag.Bool("version", false, "Print version and exit")
		showLicenses     = flag.Bool("licenses", false, "Print the included software licenses and exit")
	)
	flag.Func("peer-forward", "Run only a device peer relay to an explicit loopback IP and port", func(value string) error {
		if value == "" {
			return errors.New("a loopback IP and port are required")
		}
		peerForward = value
		return nil
	})
	flag.Parse()

	if *showLicenses {
		fmt.Print(notices.Licenses)
		return
	}
	if *showVersion {
		fmt.Printf("gazedropd %s (protocol v%s)\n", server.Version, model.ProtocolVersion)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if peerForward != "" {
		if *legacyPendingDir != "" {
			log.Fatal("legacy inbox migration is only available in companion mode")
		}
		relay, err := server.NewPeerRelay(*listenAddr, peerForward)
		if err != nil {
			log.Fatalf("configure peer relay: %v", err)
		}
		log.Printf("GazeDrop peer relay listening on %s for %s", *listenAddr, peerForward)
		serve(ctx, *listenAddr, relay, nil)
		return
	}

	var webUI http.Handler
	if *webDir != "" {
		var err error
		webUI, err = server.LoadWebUI(*webDir)
		if err != nil {
			log.Fatalf("load companion web build: %v", err)
		}
	}

	if *peerID == "" && transfer.ReceiptRecoverySupported {
		var err error
		*peerID, err = discovery.CompanionPeerID(*stagingDir)
		if err != nil {
			log.Fatalf("load companion identity: %v", err)
		}
	}
	srv := server.New(server.Config{
		WebUI:            webUI,
		StagingDir:       *stagingDir,
		LegacyPendingDir: *legacyPendingDir,
		ListenAddr:       *listenAddr,
		PeerID:           *peerID,
		DisplayName:      *displayName,
		DeviceKind:       *deviceKind,
		AvatarColor:      *avatarColor,
		DownloadsDir:     *downloadsDir,
		InboxDir:         *inboxDir,
		BundleDir:        *bundleDir,
		SyncClipboard:    *syncClipboard,
		DispatchExec:     *dispatchExec,
		DisableMDNS:      *noMDNS,
		DisableScan:      *noAgentScan,
		DisableNotify:    *noNotify,
		NotifyLocale:     *notifyLocale,
		ControlToken:     *controlToken,
	})

	if err := srv.Start(ctx); err != nil {
		log.Fatalf("gazedropd startup failed: %v", err)
	}

	self := srv.Registry.Self()
	log.Printf("GazeDrop XR daemon v%s online — peer=%s name=%q kind=%s listen=%s mdns=%v",
		server.Version, self.PeerID, self.DisplayName, self.DeviceKind, *listenAddr, !*noMDNS)

	serve(ctx, *listenAddr, srv.Handler(), srv.Stop)
}

func serve(ctx context.Context, addr string, handler http.Handler, onStop func()) {
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		log.Printf("shutting down gazedropd...")
	case err := <-errCh:
		if err != nil {
			log.Fatalf("gazedropd listen error: %v", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Drain owner decisions before releasing the spool. On timeout the exiting process
	// retains the lock until the OS has closed its remaining resources.
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		_ = httpServer.Close()
		return
	}
	if onStop != nil {
		onStop()
	}
}
