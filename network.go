package main

import (
	"fmt"
	"io"
	"net"
	"net/netip"

	"github.com/Soypete/pedro-auction/internal/qr"
	"github.com/Soypete/pedro-auction/internal/server"
)

// tailscale is the range Tailscale gives its devices addresses from.
var tailscale = netip.MustParsePrefix("100.64.0.0/10")

// listen opens addr, which must be a loopback address. With phone it opens the
// same port on every network instead.
func listen(addr string, phone bool) (net.Listener, error) {
	tcp, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return nil, err
	}
	if phone {
		return net.Listen("tcp4", fmt.Sprintf("0.0.0.0:%d", tcp.Port))
	}
	if !tcp.IP.IsLoopback() {
		return nil, fmt.Errorf("-addr %s is reachable from the network; use -phone for that", addr)
	}
	return net.ListenTCP("tcp", tcp)
}

// networkAddrs lists this computer's private addresses, the one other devices
// on the Wi-Fi most likely reach first.
func networkAddrs(port uint16) []netip.AddrPort {
	all, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var found []netip.AddrPort
	for _, a := range usable(all, outbound()) {
		found = append(found, netip.AddrPortFrom(a, port))
	}
	return found
}

// outbound is the address this computer uses to reach other networks, which
// tells the Wi-Fi from the private networks of virtual machines. Connecting a
// UDP socket only looks up the route: nothing is sent.
func outbound() netip.Addr {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
}

func usable(all []net.Addr, first netip.Addr) []netip.Addr {
	var wifi, vpn []netip.Addr
	for _, a := range all {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		switch addr := p.Addr().Unmap(); {
		case tailscale.Contains(addr):
			vpn = append(vpn, addr)
		case !addr.Is4() || !addr.IsPrivate():
		case addr == first:
			wifi = append([]netip.Addr{addr}, wifi...)
		default:
			wifi = append(wifi, addr)
		}
	}
	return append(wifi, vpn...)
}

// printPublishedLinks shows how to reach an auction whose port a container
// publishes. The container cannot see the Mac's addresses, so it is told them.
func printPublishedLinks(w io.Writer, key server.HostKey, published []netip.AddrPort) {
	var phone []netip.AddrPort
	for _, at := range published {
		if at.Addr().IsLoopback() {
			fmt.Fprintf(w, "  Host: %s\n  TV:   %s\n", key.Link(at), key.RoomLink(at))
			continue
		}
		phone = append(phone, at)
	}
	if len(phone) > 0 {
		printPhoneLinks(w, key, phone)
	}
}

func printPhoneLinks(w io.Writer, key server.HostKey, addrs []netip.AddrPort) {
	if len(addrs) == 0 {
		fmt.Fprintln(w, "  Phone: no network found. Join the Wi-Fi and start again.")
		return
	}
	fmt.Fprintln(w, "  Phone (keep these links private: they control the auction):")
	for _, a := range addrs {
		kind := "Wi-Fi"
		if tailscale.Contains(a.Addr()) {
			kind = "Tailscale"
		}
		fmt.Fprintf(w, "    %-10s %s\n", kind, key.Link(a))
	}
	if tailscale.Contains(addrs[0].Addr()) {
		return // no Wi-Fi address to show a code for
	}
	code, err := qr.Encode(key.Link(addrs[0]))
	if err != nil {
		fmt.Fprintf(w, "  No QR code: %v\n", err)
		return
	}
	fmt.Fprintf(w, "\n  Scan this with the phone's camera, on the same Wi-Fi:\n\n%s\n", code.Terminal())
}
