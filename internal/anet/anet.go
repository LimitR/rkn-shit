//go:build !android

// Package anet is a stub replacement for github.com/wlynxg/anet.
// The original uses go:linkname to access net.zoneCache which was removed in Go 1.23.
// This stub delegates directly to the standard net package.
// ICE host-candidate gathering may be limited on Android but relay/STUN candidates
// (used by our TURN-based transport) work correctly without it.
package anet

import "net"

func Interfaces() ([]net.Interface, error) {
	return net.Interfaces()
}

func InterfaceAddrs() ([]net.Addr, error) {
	return net.InterfaceAddrs()
}

func InterfaceByIndex(index int) (*net.Interface, error) {
	return net.InterfaceByIndex(index)
}

func InterfaceByName(name string) (*net.Interface, error) {
	return net.InterfaceByName(name)
}

func InterfaceAddrsByInterface(iface *net.Interface) ([]net.Addr, error) {
	return iface.Addrs()
}
