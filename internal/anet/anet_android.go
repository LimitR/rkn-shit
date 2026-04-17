//go:build android

// Package anet is a stub replacement for github.com/wlynxg/anet.
// On Android, NETLINK_ROUTE sockets are blocked by SELinux for regular apps,
// so net.Interfaces() fails. We detect the local IP via a UDP connect (which
// uses no NETLINK_ROUTE) and synthesize a single fake interface so that
// pion/ice can gather server-reflexive and relay candidates.
package anet

import (
	"net"
	"sync"
)

var (
	cachedIP   net.IP
	cachedOnce sync.Once
)

// localIP uses a single UDP connect to determine the outbound local IP without
// reading the routing table via netlink. Result is cached for the process lifetime.
func localIP() net.IP {
	cachedOnce.Do(func() {
		conn, err := net.Dial("udp4", "1.1.1.1:53")
		if err != nil {
			return
		}
		defer conn.Close()
		cachedIP = conn.LocalAddr().(*net.UDPAddr).IP
	})
	return cachedIP
}

// Interfaces returns a single synthetic interface with the detected local IP.
func Interfaces() ([]net.Interface, error) {
	if localIP() == nil {
		return nil, nil
	}
	return []net.Interface{{
		Index: 1,
		MTU:   1500,
		Name:  "wlan0",
		Flags: net.FlagUp | net.FlagBroadcast | net.FlagMulticast,
	}}, nil
}

func InterfaceAddrs() ([]net.Addr, error) {
	ip := localIP()
	if ip == nil {
		return nil, nil
	}
	// net.ParseCIDR zeros the host bits, returning the network address (e.g.
	// 192.168.1.0 instead of 192.168.1.42). pion uses the IP field to bind
	// host candidates — if it's the network address, bind fails. Build the
	// IPNet manually so the host IP is preserved.
	return []net.Addr{&net.IPNet{
		IP:   ip.To4(),
		Mask: net.CIDRMask(24, 32),
	}}, nil
}

func InterfaceByIndex(index int) (*net.Interface, error) {
	ifaces, err := Interfaces()
	if err != nil || len(ifaces) == 0 {
		return nil, nil
	}
	return &ifaces[0], nil
}

func InterfaceByName(name string) (*net.Interface, error) {
	ifaces, err := Interfaces()
	if err != nil || len(ifaces) == 0 {
		return nil, nil
	}
	return &ifaces[0], nil
}

func InterfaceAddrsByInterface(iface *net.Interface) ([]net.Addr, error) {
	return InterfaceAddrs()
}
