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

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/server"
)

func main() {
	var (
		listenAddr    = flag.String("listen", fmt.Sprintf(":%d", model.DefaultPort), "HTTP/WebSocket listen address (e.g. :9499 or 127.0.0.1:9499)")
		peerID        = flag.String("peer-id", "", "Optional fixed peer ID")
		displayName   = flag.String("name", "", "Public display name advertised over mDNS")
		deviceKind    = flag.String("kind", "", "Device kind: mac | pico-space-pro | linux | windows")
		avatarColor   = flag.String("color", "", "Avatar halo hex color (e.g. #00F0FF)")
		downloadsDir  = flag.String("downloads-dir", "", "Directory for received files (default ~/Downloads/GazeDrop)")
		stagingDir    = flag.String("staging-dir", "", "Private directory for pending file transfers")
		webDir        = flag.String("web-dir", "", "Optional built companion web/dist directory for the loopback owner")
		inboxDir      = flag.String("inbox-dir", "", "Directory for approved context capsules (default ~/.gazedrop/inbox)")
		_             = flag.String("file-consent", "prompt", "Legacy option. Received files always require approval.")
		syncClipboard = flag.Bool("sync-clipboard", false, "Copy approved clipboard text to local OS clipboard")
		dispatchExec  = flag.Bool("dispatch-exec", false, "Execute local AI Agent CLI automatically after explicit capsule dispatch approval")
		noMDNS        = flag.Bool("no-mdns", false, "Disable _gazedrop._tcp.local. mDNS advertiser & browser")
		noAgentScan   = flag.Bool("no-agent-scan", false, "Disable live local AI agent process scanning")
		noNotify      = flag.Bool("no-notify", false, "Disable native macOS notifications")
		_             = flag.String("control-token", "", "Legacy option. Control routes are loopback only.")
		showVersion   = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("gazedropd %s (protocol v%s)\n", server.Version, model.ProtocolVersion)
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

	srv := server.New(server.Config{
		WebUI:         webUI,
		StagingDir:    *stagingDir,
		ListenAddr:    *listenAddr,
		PeerID:        *peerID,
		DisplayName:   *displayName,
		DeviceKind:    *deviceKind,
		AvatarColor:   *avatarColor,
		DownloadsDir:  *downloadsDir,
		InboxDir:      *inboxDir,
		SyncClipboard: *syncClipboard,
		DispatchExec:  *dispatchExec,
		DisableMDNS:   *noMDNS,
		DisableScan:   *noAgentScan,
		DisableNotify: *noNotify,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.Start(ctx); err != nil {
		log.Fatalf("gazedropd startup failed: %v", err)
	}

	httpServer := &http.Server{
		Addr:              *listenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	self := srv.Registry.Self()
	log.Printf("GazeDrop XR daemon v%s online — peer=%s name=%q kind=%s listen=%s mdns=%v",
		server.Version, self.PeerID, self.DisplayName, self.DeviceKind, *listenAddr, !*noMDNS)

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
	srv.Stop()
	_ = httpServer.Shutdown(shutdownCtx)
}
