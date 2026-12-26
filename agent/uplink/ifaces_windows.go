package uplink

import (
	"net"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// details asks Windows what each adapter is.
func details() func(*Iface) {
	type info struct {
		kind, about string
		gateway     bool
	}
	known := map[int]info{}
	size := uint32(32 << 10)
	for range 4 {
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, windows.GAA_FLAG_INCLUDE_GATEWAYS|windows.GAA_FLAG_SKIP_DNS_SERVER|windows.GAA_FLAG_SKIP_MULTICAST, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			break
		}
		for a := first; a != nil; a = a.Next {
			x := info{about: windows.UTF16PtrToString(a.Description), gateway: a.FirstGatewayAddress != nil}
			about := strings.ToLower(x.about)
			switch {
			case strings.Contains(about, "remote ndis") || strings.Contains(about, "rndis") || strings.Contains(about, "apple mobile device"):
				x.kind = KindMobile // a phone that shares its data by the cable
			case a.IfType == 243 || a.IfType == 244:
				x.kind = KindMobile
			case a.IfType == windows.IF_TYPE_IEEE80211:
				x.kind = KindWifi
			case a.IfType == windows.IF_TYPE_ETHERNET_CSMACD:
				x.kind = KindCable
			default:
				x.kind = KindOther
			}
			known[int(a.IfIndex)] = x
		}
		break
	}
	return func(i *Iface) {
		if x, ok := known[i.Index]; ok {
			i.Kind, i.Gateway = x.kind, x.gateway
			if x.gateway {
				i.Next = router(i.Index)
			}
			i.Virtual = virtualName(x.about)
		}
	}
}

var bestRoute = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetBestRoute2")

// router asks Windows which of its routers it uses by an interface. It chooses it by where the packet goes and never by the
// address it leaves with.
func router(index int) net.IP {
	to := windows.RawSockaddrInet4{Family: windows.AF_INET, Addr: [4]byte{203, 0, 113, 1}} // nobody's: nothing is sent
	var row windows.MibIpForwardRow2
	var from windows.RawSockaddrInet
	if r, _, _ := bestRoute.Call(0, uintptr(index), 0, uintptr(unsafe.Pointer(&to)), 0, uintptr(unsafe.Pointer(&row)), uintptr(unsafe.Pointer(&from))); r != 0 || row.NextHop.Family != windows.AF_INET {
		return nil
	}
	a := (*windows.RawSockaddrInet4)(unsafe.Pointer(&row.NextHop)).Addr
	if a == [4]byte{} {
		return nil
	}
	return net.IPv4(a[0], a[1], a[2], a[3]).To4()
}
