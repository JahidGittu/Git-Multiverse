package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	lanBeaconProto          = "gitm-lan-beacon/1"
	lanBeaconDiscoveryPort  = 41888
	lanBeaconMulticastGroup = "239.255.77.88"
)

// LANPeerBeacon describes a non-sensitive same-Wi-Fi listening GitMultiverse device.
// Pairing PINs and cryptographic secrets are NEVER transmitted in discovery beacons.
type LANPeerBeacon struct {
	Proto      string `json:"proto"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	Address    string `json:"address"`
	SPKIShort  string `json:"spkiShort"`
	ExpiresAt  string `json:"expiresAt"`
}

// ComputeLocalMachineSlotHash returns a privacy-preserving one-way hash identifying this
// OS installation + config profile slot so re-installs can replace superseded Vault keys cleanly.
func ComputeLocalMachineSlotHash(configDir string) string {
	machineID := strings.TrimSpace(readPlatformMachineUUID())
	host, _ := os.Hostname()
	cleanCfg := filepath.Clean(strings.TrimSpace(configDir))
	if runtime.GOOS == "windows" {
		cleanCfg = strings.ToLower(cleanCfg)
	}
	material := "gitm-machine-slot-v1:" + machineID + "|" + strings.ToLower(strings.TrimSpace(host)) + "|" + cleanCfg
	sum := sha256.Sum256([]byte(material))
	return "slot:" + hex.EncodeToString(sum[:12])
}

// BuildLANPairCode encodes address and single-use PIN into a compact copyable one-line pairing URI.
func BuildLANPairCode(addr, pin string) string {
	return fmt.Sprintf("gitm-lan://%s#%s", strings.TrimSpace(addr), strings.TrimSpace(pin))
}

// ParseLANPairInput accepts either raw host:port + separate PIN OR a copied gitm-lan://ip:port#pin code.
func ParseLANPairInput(addrOrCode, pin string) (string, string) {
	trimmed := strings.TrimSpace(addrOrCode)
	resolvedPin := strings.TrimSpace(pin)
	if strings.HasPrefix(strings.ToLower(trimmed), "gitm-lan://") {
		if u, err := url.Parse(trimmed); err == nil && u.Host != "" {
			if frag := strings.TrimSpace(u.Fragment); frag != "" && resolvedPin == "" {
				resolvedPin = frag
			} else if frag != "" {
				resolvedPin = frag
			}
			return strings.TrimSpace(u.Host), resolvedPin
		}
	}
	return trimmed, resolvedPin
}

func startLANBeaconBroadcaster(stopCh <-chan struct{}, dev *DeviceIdentity, listenAddr, spkiHash string, expiresAt time.Time) {
	startLANBeaconBroadcasterOnPort(stopCh, lanBeaconDiscoveryPort, dev, listenAddr, spkiHash, expiresAt)
}

func startLANBeaconBroadcasterOnPort(stopCh <-chan struct{}, port int, dev *DeviceIdentity, listenAddr, spkiHash string, expiresAt time.Time) {
	if dev == nil || strings.TrimSpace(listenAddr) == "" || port <= 0 {
		return
	}
	spkiShort := strings.TrimSpace(spkiHash)
	if len(spkiShort) > 16 {
		spkiShort = spkiShort[:16]
	}
	pkt := LANPeerBeacon{
		Proto:      lanBeaconProto,
		DeviceID:   dev.DeviceID,
		DeviceName: sanitizeGitConfigLineVal(dev.DeviceName),
		Address:    strings.TrimSpace(listenAddr),
		SPKIShort:  spkiShort,
		ExpiresAt:  expiresAt.UTC().Format(time.RFC3339),
	}
	raw, err := json.Marshal(pkt)
	if err != nil || len(raw) > 512 {
		return
	}

	go func() {
		conn, lErr := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
		if lErr != nil {
			return
		}
		defer func() { _ = conn.Close() }()

		targets := collectLANBroadcastTargets(port)
		sendBurst := func() {
			for _, dst := range targets {
				_ = conn.SetWriteDeadline(time.Now().Add(400 * time.Millisecond))
				_, _ = conn.WriteToUDP(raw, dst)
			}
		}

		sendBurst()
		ticker := time.NewTicker(1200 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				if time.Now().After(expiresAt) {
					return
				}
				sendBurst()
			}
		}
	}()
}

func collectLANBroadcastTargets(port int) []*net.UDPAddr {
	seen := make(map[string]bool)
	var out []*net.UDPAddr
	add := func(ip net.IP) {
		v4 := ip.To4()
		if v4 == nil {
			return
		}
		key := fmt.Sprintf("%s:%d", v4.String(), port)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, &net.UDPAddr{IP: v4, Port: port})
	}

	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if (iface.Flags&net.FlagUp) == 0 || (iface.Flags&net.FlagLoopback) != 0 || (iface.Flags&net.FlagBroadcast) == 0 {
				continue
			}
			addrs, aErr := iface.Addrs()
			if aErr != nil {
				continue
			}
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok {
					continue
				}
				ip4 := ipNet.IP.To4()
				if ip4 == nil || len(ipNet.Mask) != 4 {
					continue
				}
				bcast := make(net.IP, 4)
				for i := 0; i < 4; i++ {
					bcast[i] = ip4[i] | ^ipNet.Mask[i]
				}
				add(bcast)
			}
		}
	}
	add(net.IPv4bcast)
	if mIP := net.ParseIP(lanBeaconMulticastGroup); mIP != nil {
		add(mIP)
	}
	return out
}

// DiscoverLANPeers listens briefly on the local network for active GitMultiverse receivers
// (never contains PINs or secrets). Requires Direct LAN opt-in.
func DiscoverLANPeers(ctx context.Context, timeout time.Duration) ([]LANPeerBeacon, error) {
	if !IsExperimentalLANEnabled() {
		return nil, errors.New("direct Wi-Fi LAN discovery is disabled (enable Same-Network LAN first)")
	}
	if timeout <= 0 {
		timeout = 2200 * time.Millisecond
	}
	selfDev, _ := EnsureDeviceIdentity()
	selfID := ""
	if selfDev != nil {
		selfID = strings.TrimSpace(selfDev.DeviceID)
	}
	return discoverLANPeersOnPort(ctx, lanBeaconDiscoveryPort, timeout, selfID)
}

func discoverLANPeersOnPort(ctx context.Context, port int, timeout time.Duration, excludeDeviceID string) ([]LANPeerBeacon, error) {
	listenAddr := &net.UDPAddr{IP: net.IPv4zero, Port: port}
	conn, err := net.ListenUDP("udp4", listenAddr)
	if err != nil {
		mAddr := &net.UDPAddr{IP: net.ParseIP(lanBeaconMulticastGroup), Port: port}
		conn, err = net.ListenMulticastUDP("udp4", nil, mAddr)
		if err != nil {
			return nil, fmt.Errorf("unable to listen for LAN beacons on port %d: %w", port, err)
		}
	}
	defer func() { _ = conn.Close() }()

	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}

	found := make(map[string]LANPeerBeacon)
	buf := make([]byte, 1024)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			goto done
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
		n, _, rErr := conn.ReadFromUDP(buf)
		if rErr != nil {
			var netErr net.Error
			if errors.As(rErr, &netErr) && netErr.Timeout() {
				continue
			}
			break
		}
		beacon, ok := parseValidLANBeacon(buf[:n], excludeDeviceID)
		if ok {
			found[beacon.DeviceID] = beacon
		}
	}

done:
	out := make([]LANPeerBeacon, 0, len(found))
	for _, b := range found {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].DeviceName) < strings.ToLower(out[j].DeviceName)
	})
	return out, nil
}

func parseValidLANBeacon(raw []byte, excludeDeviceID string) (LANPeerBeacon, bool) {
	if len(raw) == 0 || len(raw) > 1024 {
		return LANPeerBeacon{}, false
	}
	var b LANPeerBeacon
	if json.Unmarshal(raw, &b) != nil {
		return LANPeerBeacon{}, false
	}
	if b.Proto != lanBeaconProto || strings.TrimSpace(b.DeviceID) == "" || b.DeviceID == excludeDeviceID {
		return LANPeerBeacon{}, false
	}
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(b.Address))
	if err != nil || net.ParseIP(host) == nil || portStr == "" {
		return LANPeerBeacon{}, false
	}
	if exp, pErr := time.Parse(time.RFC3339, strings.TrimSpace(b.ExpiresAt)); pErr != nil || time.Now().After(exp) {
		return LANPeerBeacon{}, false
	}
	b.DeviceName = sanitizeGitConfigLineVal(b.DeviceName)
	if b.DeviceName == "" {
		b.DeviceName = "GitMultiverse Peer"
	}
	b.Address = net.JoinHostPort(host, portStr)
	b.SPKIShort = strings.TrimSpace(b.SPKIShort)
	return b, true
}
