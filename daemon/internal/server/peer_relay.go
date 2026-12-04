package server

import (
	"errors"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var relayTransferPath = regexp.MustCompile(`^/api/v1/transfers/[a-zA-Z0-9_-]{1,64}/(chunk|complete|receipt)$`)

var relayRequestHeaders = []string{
	"Content-Type", "Authorization", "X-GazeDrop-Token", "X-GazeDrop-Session",
	"X-GazeDrop-Transfer-ID", "X-GazeDrop-Filename", "X-GazeDrop-Filename-UTF8",
	"X-GazeDrop-Mime", "X-GazeDrop-Size", "X-GazeDrop-SHA256", "X-GazeDrop-Kind",
	"X-GazeDrop-Require-Consent", capsuleIDHeader,
	"X-GazeDrop-Bundle-ID", "X-GazeDrop-Bundle-Bytes",
}

// Keep interim responses and trailers in a private header map. ReverseProxy can
// otherwise send them before or after its final-response filtering hook.
type peerRelayWriter struct {
	http.ResponseWriter
	header http.Header
}

func (w *peerRelayWriter) Header() http.Header { return w.header }

func (w *peerRelayWriter) WriteHeader(code int) {
	if code < 200 {
		return
	}
	for _, key := range []string{"Content-Type", "X-Content-Type-Options"} {
		if value := w.header.Get(key); value != "" {
			w.ResponseWriter.Header().Set(key, value)
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *peerRelayWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func relayAddress(value string) (netip.AddrPort, error) {
	addr, err := netip.ParseAddrPort(value)
	if err != nil || !addr.Addr().Unmap().IsLoopback() || addr.Addr().Zone() != "" || addr.Port() < 1024 {
		return netip.AddrPort{}, errors.New("peer relay requires a loopback IP and port 1024 or higher")
	}
	return netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port()), nil
}

func allowedPeerRequest(r *http.Request) bool {
	u := r.URL
	if u.IsAbs() || u.Host != "" || u.Opaque != "" || u.EscapedPath() != u.Path || u.RawPath != "" || u.ForceQuery {
		return false
	}
	switch u.Path {
	case "/api/v1/self", "/api/v1/health":
		return r.Method == http.MethodGet && u.RawQuery == ""
	case "/api/v1/handshake/init", "/api/v1/handshake/confirm", "/api/v1/transfers/init", "/api/v1/transfers/upload":
		return r.Method == http.MethodPost && u.RawQuery == ""
	}
	if u.Path == textExcerptPath {
		return r.Method == http.MethodPost && u.RawQuery == ""
	}
	if u.Path == contextBundlePath {
		return r.Method == http.MethodPost && u.RawQuery == ""
	}
	if textReceiptPath.MatchString(u.Path) {
		return r.Method == http.MethodGet && u.RawQuery == ""
	}
	parts := relayTransferPath.FindStringSubmatch(u.Path)
	if len(parts) == 0 {
		return false
	}
	switch parts[1] {
	case "chunk":
		offset, ok := strings.CutPrefix(u.RawQuery, "offset=")
		if r.Method != http.MethodPut || !ok || offset == "" {
			return false
		}
		_, err := strconv.ParseUint(offset, 10, 63)
		return err == nil
	case "complete":
		return r.Method == http.MethodPost && u.RawQuery == ""
	default: // Receipt for this pairing and transfer.
		return r.Method == http.MethodGet && u.RawQuery == ""
	}
}

// NewPeerRelay exposes the peer protocol to a local device tunnel. The upstream
// sees a non-owner Host even though both ends of the tunnel use loopback.
func NewPeerRelay(listenAddr, upstreamAddr string) (http.Handler, error) {
	local, err := relayAddress(listenAddr)
	if err != nil {
		return nil, err
	}
	upstream, err := relayAddress(upstreamAddr)
	if err != nil {
		return nil, err
	}
	if local == upstream {
		return nil, errors.New("peer relay endpoints must be distinct")
	}

	proxy := &httputil.ReverseProxy{
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			DisableCompression:    true,
			IdleConnTimeout:       60 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
		},
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = &url.URL{Scheme: "http", Host: upstream.String(), Path: pr.In.URL.Path, RawQuery: pr.In.URL.RawQuery}
			pr.Out.Host = "peer.gazedrop.invalid"
			headers := make(http.Header)
			isTransfer := strings.HasPrefix(pr.In.URL.Path, "/api/v1/transfers/")
			isExcerpt := pr.In.URL.Path == textExcerptPath || textReceiptPath.MatchString(pr.In.URL.Path)
			isBundle := pr.In.URL.Path == contextBundlePath
			for _, key := range relayRequestHeaders {
				if key == capsuleIDHeader && (!isExcerpt || pr.In.Method != http.MethodGet) {
					continue
				}
				if (key == "X-GazeDrop-Bundle-ID" || key == "X-GazeDrop-Bundle-Bytes") && !isBundle {
					continue
				}
				if !isTransfer && key != "Content-Type" {
					excerptAllowed := isExcerpt && (key == "Authorization" || key == "X-GazeDrop-Session" || key == capsuleIDHeader)
					bundleAllowed := isBundle && (key == "Authorization" || key == "X-GazeDrop-Session" ||
						key == "X-GazeDrop-SHA256" || key == "X-GazeDrop-Bundle-ID" || key == "X-GazeDrop-Bundle-Bytes")
					if !excerptAllowed && !bundleAllowed {
						continue
					}
				}
				if value := pr.Out.Header.Get(key); value != "" {
					headers.Set(key, value)
				}
			}
			headers.Set("User-Agent", "")
			pr.Out.Header = headers
			pr.Out.Trailer = nil
		},
		ModifyResponse: func(resp *http.Response) error {
			// No tunnel upgrades, redirects, cookies, trailers, or upstream authentication challenges.
			if resp.StatusCode < 200 || (resp.StatusCode >= 300 && resp.StatusCode < 400) {
				return errors.New("unexpected relay response")
			}
			if resp.Request.URL.Path == textExcerptPath || textReceiptPath.MatchString(resp.Request.URL.Path) {
				if err := filterTextRelayResponse(resp); err != nil {
					return err
				}
			}
			mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				return errors.New("unexpected relay response format")
			}
			if resp.Request.URL.Path == "/api/v1/self" && resp.StatusCode == http.StatusOK {
				if err := filterRelayIdentity(resp); err != nil {
					return err
				}
			}
			resp.Header = http.Header{"Content-Type": []string{"application/json; charset=utf-8"}, "X-Content-Type-Options": []string{"nosniff"}}
			resp.Trailer = nil
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "peer service unavailable", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRemote(r.RemoteAddr) || !isLoopbackRemote(r.Host) {
			http.Error(w, "loopback required", http.StatusForbidden)
			return
		}
		// The tunnel is used by device clients. Browser traffic belongs at the owner's web origin.
		if r.Header.Get("Origin") != "" || r.Header.Get("Upgrade") != "" || len(r.Trailer) > 0 {
			http.Error(w, "unsupported tunnel request", http.StatusForbidden)
			return
		}
		if !allowedPeerRequest(r) {
			http.NotFound(w, r)
			return
		}
		for _, key := range relayRequestHeaders {
			if len(r.Header.Values(key)) > 1 {
				http.Error(w, "repeated protocol header", http.StatusBadRequest)
				return
			}
		}
		if r.URL.Path == textExcerptPath || textReceiptPath.MatchString(r.URL.Path) {
			var ok bool
			r, ok = prepareTextRelay(w, r)
			if !ok {
				return
			}
		}
		proxy.ServeHTTP(&peerRelayWriter{ResponseWriter: w, header: make(http.Header)}, r)
	}), nil
}
