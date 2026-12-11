package descramble

// CA is one conditional access descriptor (tag 0x09) found in a PMT.
type CA struct {
	CAID     uint16
	PID      uint16 // where the ECMs travel
	Provider uint32 // from the descriptor's private data, when the system puts it there; 0 otherwise
}

// ParseCA reads every CA descriptor of a descriptor loop.
func ParseCA(loop []byte) []CA {
	var out []CA
	for i := 0; i+2 <= len(loop); {
		tag, n := loop[i], int(loop[i+1])
		if i+2+n > len(loop) {
			break
		}
		d := loop[i+2 : i+2+n]
		if tag == 0x09 && len(d) >= 4 {
			ca := CA{CAID: uint16(d[0])<<8 | uint16(d[1]), PID: uint16(d[2]&0x1f)<<8 | uint16(d[3])}
			ca.Provider = providerFromDescriptor(ca.CAID, d[4:])
			if ca.PID != 0 && ca.PID != 0x1fff {
				out = append(out, ca)
			}
		}
		i += 2 + n
	}
	return out
}

// providerFromDescriptor reads the provider id out of private data for the systems that put it there. Where the
// layout is not known the result is 0, which servers that do not filter by provider accept.
func providerFromDescriptor(caid uint16, private []byte) uint32 {
	switch caid >> 8 {
	case 0x05: // Viaccess: 0x14 03 pp pp pp
		if len(private) >= 5 && private[0] == 0x14 && private[1] == 0x03 {
			return uint32(private[2])<<16 | uint32(private[3])<<8 | uint32(private[4])&0xf0
		}
	case 0x01: // SECA/Mediaguard: two byte provider
		if len(private) >= 2 {
			return uint32(private[0])<<8 | uint32(private[1])
		}
	}
	return 0
}

// ProviderFor completes the provider id from the ECM for systems that carry it there (Viaccess tag 0x90).
func ProviderFor(caid uint16, fromDescriptor uint32, ecm []byte) uint32 {
	if caid>>8 == 0x05 && len(ecm) > 8 {
		for i := 3; i+2 < len(ecm); {
			tag, n := ecm[i], int(ecm[i+1])
			if tag == 0x90 && n >= 3 && i+2+3 <= len(ecm) {
				return uint32(ecm[i+2])<<16 | uint32(ecm[i+3])<<8 | uint32(ecm[i+4])&0xf0
			}
			if n == 0 {
				break
			}
			i += 2 + n
		}
	}
	return fromDescriptor
}
