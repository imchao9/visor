package stream

import (
	"net"
	"strconv"
	"strings"

	"github.com/imchao9/visor/shared/protocol"
)

func physicalNIC(n net.Interface) bool {
	if !strings.HasPrefix(n.Name, "en") || n.Flags&net.FlagLoopback != 0 || n.Flags&net.FlagUp == 0 || len(n.HardwareAddr) != 6 || n.HardwareAddr[0]&1 != 0 || n.HardwareAddr.String() == "00:00:00:00:00:00" {
		return false
	}
	_, err := strconv.ParseUint(n.Name[2:], 10, 32)
	return err == nil
}
func wakeTarget(n net.Interface, ip *net.IPNet) (protocol.WakeTarget, bool) {
	v := ip.IP.To4()
	ones, bits := ip.Mask.Size()
	if !physicalNIC(n) || v == nil || !v.IsPrivate() || bits != 32 || ones == 0 || ones > 30 {
		return protocol.WakeTarget{}, false
	}
	b := make(net.IP, 4)
	for i := range b {
		b[i] = v[i] | ^ip.Mask[i]
	}
	return protocol.WakeTarget{MAC: n.HardwareAddr.String(), IP: v.String(), Broadcast: b.String()}, true
}
func WakeTargets() []protocol.WakeTarget {
	out := []protocol.WakeTarget{}
	nics, _ := net.Interfaces()
	for _, n := range nics {
		if !physicalNIC(n) {
			continue
		}
		addrs, _ := n.Addrs()
		for _, a := range addrs {
			if ip, ok := a.(*net.IPNet); ok {
				if t, valid := wakeTarget(n, ip); valid {
					out = append(out, t)
				}
			}
		}
	}
	return out
}
