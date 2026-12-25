package main

import (
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Soypete/pedro-auction/internal/server"
)

func TestListenStaysOnThisComputerWithoutPhone(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", ":0", "[::]:0", "192.168.50.14:0"} {
		if ln, err := listen(addr, false); err == nil {
			ln.Close()
			t.Errorf("%s: listened on %s without -phone", addr, ln.Addr())
		}
	}
	ln, err := listen("127.0.0.1:0", false)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if ip := ln.Addr().(*net.TCPAddr).IP; !ip.IsLoopback() {
		t.Errorf("listening on %s", ip)
	}
	open, err := listen("127.0.0.1:0", true)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	if ip := open.Addr().(*net.TCPAddr).IP; !ip.IsUnspecified() {
		t.Errorf("with -phone: listening on %s", ip)
	}
}

func TestUsableAddresses(t *testing.T) {
	var all []net.Addr
	for _, s := range []string{"127.0.0.1/8", "fe80::1/64", "100.64.0.7/32", "192.168.64.1/24", "192.168.50.14/24", "169.254.3.4/16", "8.8.8.8/24"} {
		ip, n, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, &net.IPNet{IP: ip, Mask: n.Mask})
	}
	got := usable(all, netip.MustParseAddr("192.168.50.14"))
	want := []netip.Addr{netip.MustParseAddr("192.168.50.14"), netip.MustParseAddr("192.168.64.1"), netip.MustParseAddr("100.64.0.7")}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// In a container the links come from what the launcher says, never from the
// container's own addresses.
func TestPublishedLinks(t *testing.T) {
	key, err := server.LoadHostKey(filepath.Join(t.TempDir(), "host.key"))
	if err != nil {
		t.Fatal(err)
	}
	mac, wifi := netip.MustParseAddrPort("127.0.0.1:8088"), netip.MustParseAddrPort("192.168.50.14:8088")
	var out strings.Builder
	printPublishedLinks(&out, key, []netip.AddrPort{mac})
	if s := out.String(); strings.Contains(s, "Phone") || !strings.Contains(s, "TV:   http://127.0.0.1:8088/host?key=") {
		t.Errorf("without a phone:\n%s", s)
	}
	printPublishedLinks(&out, key, []netip.AddrPort{mac, wifi})
	for _, want := range []string{"Host: http://127.0.0.1:8088/host?key=", "Wi-Fi      http://192.168.50.14:8088/host?key=", "█"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}

func TestPhoneLinks(t *testing.T) {
	key, err := server.LoadHostKey(filepath.Join(t.TempDir(), "host.key"))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	printPhoneLinks(&out, key, []netip.AddrPort{netip.MustParseAddrPort("192.168.50.14:8080"), netip.MustParseAddrPort("100.64.0.7:9090")})
	for _, want := range []string{"Wi-Fi      http://192.168.50.14:8080/host?key=", "Tailscale  http://100.64.0.7:9090/host?key=", "█"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}
