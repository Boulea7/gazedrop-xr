package discovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"
)

const (
	mdnsMulticastIP   = "224.0.0.251"
	mdnsMulticastPort = 5353
	mdnsServiceFQDN   = "_gazedrop._tcp.local."
	defaultPeerTTL    = 90 * time.Second
)

// DefaultCapabilities lists the GazeDrop XR v1 features advertised by gazedropd.
var DefaultCapabilities = []string{"file_beam", "context_capsule", "agent_dispatch"}

// Options configures the local IdentityCard and peer discovery lifecycle.
type Options struct {
	PeerID         string
	DisplayName    string
	DeviceKind     string
	AvatarColor    string
	Port           int
	DisableMDNS    bool
	DisableScan    bool
	PeerTTL        time.Duration
	OnPeerUpdated  func(model.IdentityCard)
	OnPeerLost     func(model.IdentityCard)
	HTTPClient     *http.Client
	AgentScannerFn func(context.Context) []model.ActiveAgent
}

// Registry maintains the local node's live IdentityCard and discovered LAN peers.
type Registry struct {
	mu           sync.RWMutex
	peerUpdates  sync.Mutex // Keep route changes and their WebSocket notifications in the same order.
	self         model.IdentityCard
	peers        map[string]peerEntry
	opts         Options
	httpClient   *http.Client
	mdns         *mdnsNode
	agentScanner func(context.Context) []model.ActiveAgent
	cancel       context.CancelFunc
}

type peerEntry struct {
	card         model.IdentityCard
	lastSeen     time.Time
	ownerForward *model.IdentityCard
	ownerUntil   time.Time
}

// OwnerForwardSource is assigned by the local server, never by an advertiser.
const OwnerForwardSource = "owner_forward"

var forwardPeerID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)

func (entry peerEntry) visible(now time.Time, ttl time.Duration) (model.IdentityCard, bool) {
	if entry.ownerForward != nil && now.Before(entry.ownerUntil) {
		return *entry.ownerForward, true
	}
	if !entry.lastSeen.IsZero() && now.Before(entry.lastSeen.Add(ttl)) {
		return entry.card, true
	}
	return model.IdentityCard{}, false
}

// HasLoopbackRoute identifies addresses that must never be accepted as regular LAN routes.
func HasLoopbackRoute(card model.IdentityCard) bool {
	isLocal := func(host string) bool {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		address, err := netip.ParseAddr(strings.Trim(host, "[]"))
		return host == "localhost" || strings.HasSuffix(host, ".localhost") || err == nil && (address.Unmap().IsLoopback() || address.Unmap().IsUnspecified())
	}
	if isLocal(card.Hostname) {
		return true
	}
	for _, host := range card.Addresses {
		if isLocal(host) {
			return true
		}
	}
	return false
}

func validOwnerForward(card model.IdentityCard) bool {
	if !forwardPeerID.MatchString(card.PeerID) || card.PeerID == "." || card.PeerID == ".." || len(card.Addresses) == 0 || card.Port < 1024 || card.Port > 65535 {
		return false
	}
	for _, host := range card.Addresses {
		addr, err := netip.ParseAddr(host)
		if err != nil || addr.Zone() != "" || !addr.Unmap().IsLoopback() {
			return false
		}
	}
	return true
}

// NewRegistry creates a peer discovery registry for the local node.
func NewRegistry(opts Options) *Registry {
	if opts.Port <= 0 {
		opts.Port = model.DefaultPort
	}
	if strings.TrimSpace(opts.DeviceKind) == "" {
		opts.DeviceKind = detectDeviceKind()
	}
	hostname, _ := os.Hostname()
	hostname = strings.TrimSuffix(hostname, ".local")
	if strings.TrimSpace(opts.PeerID) == "" {
		opts.PeerID = generatePeerID(opts.DeviceKind)
	}
	if strings.TrimSpace(opts.DisplayName) == "" {
		// T41/M8 privacy: the OS hostname often contains the owner's real name
		// or organization (e.g. "Zhang's MacBook Pro", "Acme-MacBook"). It must
		// not be broadcast as the default display name over mDNS TXT or served
		// on the LAN self face. An explicit --name remains the owner's choice.
		opts.DisplayName = PrivacyDisplayName(opts.DeviceKind, opts.PeerID)
	}
	if strings.TrimSpace(opts.AvatarColor) == "" {
		opts.AvatarColor = defaultAvatarColor(opts.DeviceKind)
	}
	if opts.PeerTTL <= 0 {
		opts.PeerTTL = defaultPeerTTL
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 2500 * time.Millisecond}
	}
	scanner := opts.AgentScannerFn
	if scanner == nil {
		if opts.DisableScan {
			scanner = func(context.Context) []model.ActiveAgent { return []model.ActiveAgent{} }
		} else {
			scanner = DetectActiveAgents
		}
	}

	fqHost := hostname
	if fqHost != "" && !strings.HasSuffix(fqHost, ".local") {
		fqHost += ".local"
	}

	self := model.IdentityCard{
		PeerID:          opts.PeerID,
		DisplayName:     opts.DisplayName,
		DeviceKind:      opts.DeviceKind,
		AvatarColor:     opts.AvatarColor,
		Hostname:        fqHost,
		Addresses:       LocalIPv4Addresses(),
		Port:            opts.Port,
		ActiveAgents:    []model.ActiveAgent{},
		Capabilities:    append([]string(nil), DefaultCapabilities...),
		ProtocolVersion: model.ProtocolVersion,
		LastSeen:        model.NowRFC3339(),
		Source:          "self",
	}

	return &Registry{
		self:         self,
		peers:        make(map[string]peerEntry),
		opts:         opts,
		httpClient:   httpClient,
		agentScanner: scanner,
	}
}

// Start begins periodic live agent scanning, peer TTL reaping, and mDNS advertise/browse.
func (r *Registry) Start(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	r.cancel = cancel
	r.mu.Unlock()

	// Perform an immediate self-refresh so the first /api/v1/self call already shows live agents.
	r.RefreshSelf(runCtx)

	go r.refreshLoop(runCtx)
	go r.reapLoop(runCtx)

	if !r.opts.DisableMDNS {
		node, err := startMDNSNode(runCtx, r)
		if err == nil {
			r.mu.Lock()
			r.mdns = node
			r.mu.Unlock()
		}
	}
	return nil
}

// Stop halts background loops and sends mDNS goodbye packets.
func (r *Registry) Stop() {
	r.mu.Lock()
	cancel := r.cancel
	mdns := r.mdns
	r.mdns = nil
	r.mu.Unlock()

	if mdns != nil {
		mdns.Close()
	}
	if cancel != nil {
		cancel()
	}
}

// RefreshSelf updates local active agents and LAN IPv4 addresses.
func (r *Registry) RefreshSelf(ctx context.Context) model.IdentityCard {
	agents := r.agentScanner(ctx)
	if agents == nil {
		agents = []model.ActiveAgent{}
	}
	addrs := LocalIPv4Addresses()

	r.mu.Lock()
	r.self.ActiveAgents = agents
	if len(addrs) > 0 {
		r.self.Addresses = addrs
	}
	r.self.LastSeen = model.NowRFC3339()
	copySelf := cloneCard(r.self)
	r.mu.Unlock()
	return copySelf
}

// Self returns a snapshot of this node's live IdentityCard.
func (r *Registry) Self() model.IdentityCard {
	r.mu.RLock()
	defer r.mu.RUnlock()
	card := cloneCard(r.self)
	card.LastSeen = model.NowRFC3339()
	return card
}

// ListPeers returns all currently discovered/announced remote peers sorted by display name.
func (r *Registry) ListPeers() []model.IdentityCard {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]model.IdentityCard, 0, len(r.peers))
	now := time.Now()
	for _, entry := range r.peers {
		if card, ok := entry.visible(now, r.opts.PeerTTL); ok {
			out = append(out, cloneCard(card))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DisplayName == out[j].DisplayName {
			return out[i].PeerID < out[j].PeerID
		}
		return out[i].DisplayName < out[j].DisplayName
	})
	return out
}

// GetPeer looks up a peer by peer_id.
func (r *Registry) GetPeer(peerID string) (model.IdentityCard, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if peerID == r.self.PeerID {
		return cloneCard(r.self), true
	}
	entry, ok := r.peers[peerID]
	if !ok {
		return model.IdentityCard{}, false
	}
	card, ok := entry.visible(time.Now(), r.opts.PeerTTL)
	return cloneCard(card), ok
}

// ResolvePeerURL returns the best HTTP base URL for a peer_id or explicit targetURL.
func (r *Registry) ResolvePeerURL(peerID, targetURL string) (string, model.IdentityCard, bool) {
	if strings.TrimSpace(targetURL) != "" {
		norm := strings.TrimRight(strings.TrimSpace(targetURL), "/")
		if peerID != "" {
			if card, ok := r.GetPeer(peerID); ok {
				return norm, card, true
			}
		}
		return norm, model.IdentityCard{PeerID: peerID, DisplayName: norm}, true
	}
	if strings.TrimSpace(peerID) == "" {
		return "", model.IdentityCard{}, false
	}
	card, ok := r.GetPeer(peerID)
	if !ok {
		return "", model.IdentityCard{}, false
	}
	port := card.Port
	if port <= 0 {
		port = model.DefaultPort
	}
	if len(card.Addresses) > 0 {
		return fmt.Sprintf("http://%s", net.JoinHostPort(card.Addresses[0], fmt.Sprintf("%d", port))), card, true
	}
	if card.Hostname != "" {
		return fmt.Sprintf("http://%s", net.JoinHostPort(card.Hostname, fmt.Sprintf("%d", port))), card, true
	}
	return "", card, false
}

// UpsertPeer records or refreshes a discovered/announced remote peer.
func (r *Registry) UpsertPeer(card model.IdentityCard, hydrate bool) bool {
	return r.upsertPeer(card, hydrate, false, time.Now().UTC())
}

// SetOwnerForward renews a local forwarding route explicitly registered by the owner.
func (r *Registry) SetOwnerForward(card model.IdentityCard) bool {
	return r.upsertPeer(card, false, true, time.Now().UTC())
}

func (r *Registry) upsertPeer(card model.IdentityCard, hydrate, owner bool, now time.Time) bool {
	if owner {
		if !validOwnerForward(card) {
			return false
		}
		card.Source = OwnerForwardSource
		card.Hostname = card.Addresses[0]
	} else {
		if HasLoopbackRoute(card) {
			return false
		}
		// Addresses are IP literals; hostnames have their own field.
		for _, address := range card.Addresses {
			if _, err := netip.ParseAddr(address); err != nil {
				return false
			}
		}
		if card.Source == OwnerForwardSource {
			card.Source = "announce"
		}
	}
	if strings.TrimSpace(card.PeerID) == "" {
		return false
	}
	r.peerUpdates.Lock()
	defer r.peerUpdates.Unlock()
	r.mu.Lock()
	if card.PeerID == r.self.PeerID {
		r.mu.Unlock()
		return false
	}
	if card.Port <= 0 {
		card.Port = model.DefaultPort
	}
	if card.DeviceKind == "" {
		card.DeviceKind = "unknown"
	}
	if card.AvatarColor == "" {
		card.AvatarColor = defaultAvatarColor(card.DeviceKind)
	}
	if card.ProtocolVersion == "" {
		card.ProtocolVersion = model.ProtocolVersion
	}
	if card.ActiveAgents == nil {
		card.ActiveAgents = []model.ActiveAgent{}
	}
	if card.Capabilities == nil {
		card.Capabilities = []string{}
	}
	card.LastSeen = now.Format(time.RFC3339)

	entry := r.peers[card.PeerID]
	visibleUpdate := true
	if owner {
		owned := cloneCard(card)
		entry.ownerForward = &owned
		entry.ownerUntil = now.Add(r.opts.PeerTTL)
	} else {
		// Lightweight mDNS heartbeats may reuse details only from the ordinary LAN observation.
		if len(card.ActiveAgents) == 0 && len(entry.card.ActiveAgents) > 0 {
			card.ActiveAgents = entry.card.ActiveAgents
		}
		if len(card.Addresses) == 0 && len(entry.card.Addresses) > 0 {
			card.Addresses = entry.card.Addresses
		}
		entry.card = cloneCard(card)
		entry.lastSeen = now
		if entry.ownerForward != nil && now.Before(entry.ownerUntil) {
			visibleUpdate = false
		} else {
			entry.ownerForward = nil
		}
	}
	r.peers[card.PeerID] = entry
	cb := r.opts.OnPeerUpdated
	r.mu.Unlock()
	if visibleUpdate && cb != nil {
		cb(cloneCard(card))
	}
	if hydrate && len(card.Addresses) > 0 {
		go r.hydratePeer(card)
	}
	return true
}

func (r *Registry) hydratePeer(card model.IdentityCard) {
	if len(card.Addresses) == 0 {
		return
	}
	url := fmt.Sprintf("http://%s/api/v1/self", net.JoinHostPort(card.Addresses[0], fmt.Sprintf("%d", card.Port)))
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return
	}
	resp, err := r.httpClient.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var full model.IdentityCard
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128*1024)).Decode(&full); err != nil {
		return
	}
	if full.PeerID == "" {
		full.PeerID = card.PeerID
	} else if full.PeerID != card.PeerID {
		return
	}
	if len(full.Addresses) == 0 {
		full.Addresses = card.Addresses
	} else {
		// Keep the actually reachable IP first.
		merged := []string{card.Addresses[0]}
		for _, a := range full.Addresses {
			if a != card.Addresses[0] {
				merged = append(merged, a)
			}
		}
		full.Addresses = merged
	}
	full.Source = card.Source
	if full.Source == "" {
		full.Source = "mdns"
	}
	r.UpsertPeer(full, false)
}

func (r *Registry) refreshLoop(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.RefreshSelf(ctx)
		}
	}
}

func (r *Registry) reapLoop(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.ReapExpired(time.Now().UTC())
		}
	}
}

// ReapExpired falls back to a live LAN observation once its local route expires.
func (r *Registry) ReapExpired(now time.Time) []model.IdentityCard {
	r.peerUpdates.Lock()
	defer r.peerUpdates.Unlock()
	r.mu.Lock()
	var lost, updated []model.IdentityCard
	for id, entry := range r.peers {
		card, active := entry.visible(now, r.opts.PeerTTL)
		if !active {
			last := entry.card
			if entry.ownerForward != nil {
				last = *entry.ownerForward
			}
			lost = append(lost, cloneCard(last))
			delete(r.peers, id)
		} else if entry.ownerForward != nil && !now.Before(entry.ownerUntil) {
			entry.ownerForward = nil
			r.peers[id] = entry
			updated = append(updated, cloneCard(card))
		}
	}
	onUpdated, onLost := r.opts.OnPeerUpdated, r.opts.OnPeerLost
	r.mu.Unlock()
	if onUpdated != nil {
		for _, c := range updated {
			onUpdated(c)
		}
	}
	if onLost != nil {
		for _, c := range lost {
			onLost(c)
		}
	}
	return lost
}

// EncodeTXT builds compact RFC 6763 mDNS TXT key=value pairs from an IdentityCard.
func EncodeTXT(card model.IdentityCard) []string {
	return []string{
		"v=" + model.ProtocolVersion,
		"id=" + card.PeerID,
		"name=" + truncateRunes(card.DisplayName, 48),
		"kind=" + card.DeviceKind,
		"color=" + card.AvatarColor,
		"caps=" + strings.Join(card.Capabilities, ","),
	}

}

// DecodeTXT parses RFC 6763 key=value TXT records into a map.
func DecodeTXT(records []string) map[string]string {
	out := make(map[string]string, len(records))
	for _, rec := range records {
		k, v, ok := strings.Cut(rec, "=")
		if !ok {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	return out
}

// LocalIPv4Addresses returns reachable non-loopback IPv4 LAN addresses sorted with
// primary physical interfaces (en0/en1/eth0/wlan0) first and virtual/TUN interfaces filtered out.
func LocalIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var primaryLAN []string
	var secondaryLAN []string
	var fallbackIPs []string
	seen := make(map[string]struct{})

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualOrTunnelIface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			var ones int
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
				ones, _ = v.Mask.Size()
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			v4 := ip.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsLinkLocalMulticast() {
				continue
			}
			// Skip RFC 2544 / TUN fake-IP benchmark space (198.18.0.0/15) and /31 P2P links.
			if v4[0] == 198 && (v4[1] == 18 || v4[1] == 19) {
				continue
			}
			if ones >= 31 || v4[3] == 0 {
				continue
			}
			s := v4.String()
			if _, ok := seen[s]; ok {
				continue
			}
			seen[s] = struct{}{}
			if isPrimaryLANIface(iface.Name) && isRFC1918(v4) {
				primaryLAN = append(primaryLAN, s)
			} else if isRFC1918(v4) {
				secondaryLAN = append(secondaryLAN, s)
			} else {
				fallbackIPs = append(fallbackIPs, s)
			}
		}
	}
	sort.Strings(primaryLAN)
	sort.Strings(secondaryLAN)
	sort.Strings(fallbackIPs)
	out := make([]string, 0, len(primaryLAN)+len(secondaryLAN)+len(fallbackIPs))
	out = append(out, primaryLAN...)
	out = append(out, secondaryLAN...)
	out = append(out, fallbackIPs...)
	return out
}

func isPrimaryLANIface(name string) bool {
	n := strings.ToLower(name)
	return n == "en0" || n == "en1" || n == "eth0" || n == "wlan0" || strings.HasPrefix(n, "wl")
}

func isVirtualOrTunnelIface(name string) bool {
	n := strings.ToLower(name)
	for _, prefix := range []string{
		"utun", "awdl", "llw", "bridge", "vmenet", "feth",
		"docker", "tailscale", "ap", "anpi", "gif", "stf", "lo", "vmnet", "vnic",
	} {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

func isRFC1918(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	if v4[0] == 10 {
		return true
	}
	if v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31 {
		return true
	}
	return v4[0] == 192 && v4[1] == 168
}

func detectDeviceKind() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case "linux":
		return "linux"
	case "windows":
		return "windows"
	default:
		return "unknown"
	}
}

func defaultAvatarColor(kind string) string {
	switch kind {
	case "pico-space-pro":
		return "#FFB800"
	case "mac":
		return "#00F0FF"
	case "linux":
		return "#38F8A6"
	default:
		return "#7C6CFF"
	}
}

func generatePeerID(kind string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	prefix := "node"
	switch kind {
	case "mac":
		prefix = "mac"
	case "pico-space-pro":
		prefix = "pico"
	case "linux":
		prefix = "linux"
	case "windows":
		prefix = "win"
	}
	return fmt.Sprintf("gd-%s-%s", prefix, hex.EncodeToString(b))
}

func cloneCard(c model.IdentityCard) model.IdentityCard {
	cp := c
	if c.Addresses != nil {
		cp.Addresses = append([]string(nil), c.Addresses...)
	}
	if c.ActiveAgents != nil {
		cp.ActiveAgents = append([]model.ActiveAgent(nil), c.ActiveAgents...)
	}
	if c.Capabilities != nil {
		cp.Capabilities = append([]string(nil), c.Capabilities...)
	}
	return cp
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}

// --- Pure-Go RFC 6762/6763 mDNS Advertiser & Browser ---

type mdnsNode struct {
	registry *Registry
	conn     net.PacketConn
	pconn    *ipv4.PacketConn
	mcast    *net.UDPAddr
	closeCh  chan struct{}
	once     sync.Once
}

func startMDNSNode(ctx context.Context, reg *Registry) (*mdnsNode, error) {
	lc := net.ListenConfig{Control: mdnsSocketControl}
	pc, err := lc.ListenPacket(ctx, "udp4", fmt.Sprintf("0.0.0.0:%d", mdnsMulticastPort))
	if err != nil {
		return nil, err
	}

	mcastAddr := &net.UDPAddr{IP: net.ParseIP(mdnsMulticastIP), Port: mdnsMulticastPort}
	pconn := ipv4.NewPacketConn(pc)
	_ = pconn.SetMulticastLoopback(true)

	ifaces, _ := net.Interfaces()
	joined := 0
	for i := range ifaces {
		iface := ifaces[i]
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagMulticast == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if err := pconn.JoinGroup(&iface, mcastAddr); err == nil {
			joined++
		}
	}
	if joined == 0 {
		_ = pconn.JoinGroup(nil, mcastAddr)
	}

	node := &mdnsNode{
		registry: reg,
		conn:     pc,
		pconn:    pconn,
		mcast:    mcastAddr,
		closeCh:  make(chan struct{}),
	}

	go node.readLoop()
	go node.announceAndBrowseLoop(ctx)
	return node, nil
}

func (n *mdnsNode) Close() {
	n.once.Do(func() {
		close(n.closeCh)
		// Send RFC 6762 goodbye (TTL=0) before closing socket.
		_ = n.sendAnnouncement(0)
		_ = n.conn.Close()
	})
}

func (n *mdnsNode) announceAndBrowseLoop(ctx context.Context) {
	_ = n.sendAnnouncement(120)
	_ = n.sendBrowseQuery()
	time.AfterFunc(1200*time.Millisecond, func() {
		select {
		case <-n.closeCh:
		default:
			_ = n.sendAnnouncement(120)
		}
	})

	announceTicker := time.NewTicker(25 * time.Second)
	browseTicker := time.NewTicker(15 * time.Second)
	defer announceTicker.Stop()
	defer browseTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-n.closeCh:
			return
		case <-announceTicker.C:
			_ = n.sendAnnouncement(120)
		case <-browseTicker.C:
			_ = n.sendBrowseQuery()
		}
	}
}

func (n *mdnsNode) readLoop() {
	buf := make([]byte, 65536)
	for {
		nr, src, err := n.conn.ReadFrom(buf)
		if err != nil {
			select {
			case <-n.closeCh:
				return
			default:
				return
			}
		}
		if nr == 0 {
			continue
		}
		msg := new(dns.Msg)
		if err := msg.Unpack(buf[:nr]); err != nil {
			continue
		}
		if !msg.Response {
			n.handleQuery(msg)
		} else {
			var srcIP string
			if udpAddr, ok := src.(*net.UDPAddr); ok && udpAddr.IP != nil {
				srcIP = udpAddr.IP.String()
			}
			if card, ok := ParseMDNSResponse(msg, srcIP); ok {
				n.registry.UpsertPeer(card, true)
			}
		}
	}
}

func (n *mdnsNode) handleQuery(q *dns.Msg) {
	self := n.registry.Self()
	instFQDN := instanceFQDN(self)
	hostFQDN := hostTargetFQDN(self)

	shouldRespond := false
	for _, ques := range q.Question {
		name := strings.ToLower(ques.Name)
		if name == mdnsServiceFQDN ||
			name == strings.ToLower(instFQDN) ||
			name == strings.ToLower(hostFQDN) ||
			name == "_services._dns-sd._udp.local." {
			shouldRespond = true
			break
		}
	}
	if shouldRespond {
		_ = n.sendAnnouncement(120)
	}
}

func (n *mdnsNode) sendAnnouncement(ttl uint32) error {
	msg := BuildMDNSAnnouncement(n.registry.Self(), ttl)
	raw, err := msg.Pack()
	if err != nil {
		return err
	}
	_, err = n.conn.WriteTo(raw, n.mcast)
	return err
}

func (n *mdnsNode) sendBrowseQuery() error {
	msg := new(dns.Msg)
	msg.SetQuestion(mdnsServiceFQDN, dns.TypePTR)
	msg.RecursionDesired = false
	raw, err := msg.Pack()
	if err != nil {
		return err
	}
	_, err = n.conn.WriteTo(raw, n.mcast)
	return err
}

func instanceFQDN(card model.IdentityCard) string {
	label := sanitizeMDNSLabel(card.PeerID)
	if label == "" {
		label = "gazedrop-node"
	}
	return fmt.Sprintf("%s.%s", label, mdnsServiceFQDN)
}

func hostTargetFQDN(card model.IdentityCard) string {
	host := strings.TrimSuffix(strings.TrimSpace(card.Hostname), ".")
	host = strings.TrimSuffix(host, ".local")
	host = sanitizeMDNSLabel(host)
	if host == "" {
		host = sanitizeMDNSLabel(card.PeerID)
	}
	if host == "" {
		host = "gazedrop"
	}
	return host + ".local."
}

func sanitizeMDNSLabel(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteRune('-')
		}
		if b.Len() >= 60 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// BuildMDNSAnnouncement constructs an RFC 6762/6763 DNS response advertising a GazeDrop peer.
func BuildMDNSAnnouncement(card model.IdentityCard, ttl uint32) *dns.Msg {
	inst := instanceFQDN(card)
	target := hostTargetFQDN(card)
	port := card.Port
	if port <= 0 {
		port = model.DefaultPort
	}

	msg := new(dns.Msg)
	msg.Response = true
	msg.Authoritative = true

	msg.Answer = append(msg.Answer,
		&dns.PTR{
			Hdr: dns.RR_Header{Name: mdnsServiceFQDN, Rrtype: dns.TypePTR, Class: dns.ClassINET, Ttl: ttl},
			Ptr: inst,
		},
		&dns.SRV{
			Hdr:      dns.RR_Header{Name: inst, Rrtype: dns.TypeSRV, Class: dns.ClassINET | 0x8000, Ttl: ttl},
			Priority: 0,
			Weight:   0,
			Port:     uint16(port),
			Target:   target,
		},
		&dns.TXT{
			Hdr: dns.RR_Header{Name: inst, Rrtype: dns.TypeTXT, Class: dns.ClassINET | 0x8000, Ttl: ttl},
			Txt: EncodeTXT(card),
		},
	)

	for _, addr := range card.Addresses {
		ip := net.ParseIP(addr)
		if v4 := ip.To4(); v4 != nil {
			msg.Extra = append(msg.Extra, &dns.A{
				Hdr: dns.RR_Header{Name: target, Rrtype: dns.TypeA, Class: dns.ClassINET | 0x8000, Ttl: ttl},
				A:   v4,
			})
		}
	}
	return msg
}

// ParseMDNSResponse extracts a GazeDrop peer IdentityCard from an mDNS response message.
func ParseMDNSResponse(msg *dns.Msg, fallbackIP string) (model.IdentityCard, bool) {
	allRRs := make([]dns.RR, 0, len(msg.Answer)+len(msg.Extra))
	allRRs = append(allRRs, msg.Answer...)
	allRRs = append(allRRs, msg.Extra...)

	var (
		matchedInstance string
		srvPort         int
		srvTarget       string
		txtMap          map[string]string
		ips             []string
		isGoodbye       bool
	)

	for _, rr := range allRRs {
		switch v := rr.(type) {
		case *dns.PTR:
			if strings.EqualFold(v.Hdr.Name, mdnsServiceFQDN) {
				if v.Hdr.Ttl == 0 {
					isGoodbye = true
				}
				matchedInstance = v.Ptr
			}
		case *dns.SRV:
			if strings.HasSuffix(strings.ToLower(v.Hdr.Name), "."+mdnsServiceFQDN) {
				if v.Hdr.Ttl == 0 {
					isGoodbye = true
				}
				matchedInstance = v.Hdr.Name
				srvPort = int(v.Port)
				srvTarget = v.Target
			}
		case *dns.TXT:
			if strings.HasSuffix(strings.ToLower(v.Hdr.Name), "."+mdnsServiceFQDN) {
				if v.Hdr.Ttl == 0 {
					isGoodbye = true
				}
				matchedInstance = v.Hdr.Name
				txtMap = DecodeTXT(v.Txt)
			}
		}
	}

	if matchedInstance == "" || isGoodbye {
		return model.IdentityCard{}, false
	}

	for _, rr := range allRRs {
		if a, ok := rr.(*dns.A); ok && a.A != nil {
			if srvTarget == "" || strings.EqualFold(a.Hdr.Name, srvTarget) {
				ips = append(ips, a.A.String())
			}
		}
	}
	if len(ips) == 0 && fallbackIP != "" {
		if ip := net.ParseIP(fallbackIP); ip != nil && ip.To4() != nil && !ip.IsLoopback() {
			ips = append(ips, ip.To4().String())
		}
	}

	peerID := txtMap["id"]
	if peerID == "" {
		// Derive fallback ID from instance label if TXT was omitted.
		peerID = strings.TrimSuffix(matchedInstance, "."+mdnsServiceFQDN)
	}
	name := txtMap["name"]
	if name == "" {
		name = peerID
	}
	kind := txtMap["kind"]
	if kind == "" {
		kind = "unknown"
	}
	color := txtMap["color"]
	if color == "" {
		color = defaultAvatarColor(kind)
	}
	if srvPort <= 0 {
		srvPort = model.DefaultPort
	}

	var caps []string
	if rawCaps := txtMap["caps"]; rawCaps != "" {
		for _, c := range strings.Split(rawCaps, ",") {
			if c = strings.TrimSpace(c); c != "" {
				caps = append(caps, c)
			}
		}
	}

	var agents []model.ActiveAgent
	if rawAgents := txtMap["agents"]; rawAgents != "" {
		for _, a := range strings.Split(rawAgents, ",") {
			if a = strings.TrimSpace(a); a != "" {
				agents = append(agents, model.ActiveAgent{
					Name:        a,
					DisplayName: displayAgentName(a),
					Status:      "active",
				})
			}
		}
	}

	return model.IdentityCard{
		PeerID:          peerID,
		DisplayName:     name,
		DeviceKind:      kind,
		AvatarColor:     color,
		Hostname:        strings.TrimSuffix(srvTarget, "."),
		Addresses:       ips,
		Port:            srvPort,
		ActiveAgents:    agents,
		Capabilities:    caps,
		ProtocolVersion: txtMap["v"],
		LastSeen:        model.NowRFC3339(),
		Source:          "mdns",
	}, true
}

func displayAgentName(name string) string {
	for _, m := range knownAgents {
		if m.Name == name {
			return m.DisplayName
		}
	}
	return name
}
