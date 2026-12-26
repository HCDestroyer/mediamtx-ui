package uplink

import (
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
			i.Virtual = virtualName(x.about)
		}
	}
}
