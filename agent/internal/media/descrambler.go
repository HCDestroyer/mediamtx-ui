package media

import "time"

// Descrambler removes the scrambling of one program of an input. It is optional: an edition without the descramble
// module has none, and a service that asks for descrambling then runs without it.
type Descrambler interface {
	// ProcessChunk descrambles a chunk (a multiple of 188 bytes) and returns what can go on; it may keep data while
	// it waits for a key.
	ProcessChunk(data []byte) []byte
	// Stats reports the work done so far.
	Stats() DescrambleStats
	// Close ends the pending key requests.
	Close()
}

// DescrambleStats summarizes the descrambling of one input.
type DescrambleStats struct {
	Descrambled uint64 // packets whose scrambling was removed
	Dropped     uint64 // scrambled packets thrown away because no key was available yet
	ECMs        uint64 // ECMs sent
	ECMFailed   uint64 // ECMs the servers did not answer
	CAID        uint16 // CAID in use, 0 when the program is not scrambled or no server offers it
	Scrambled   bool   // the program carries CA descriptors
	LastKeyAt   time.Time
	LastError   string
}

// DescramblerFactory makes the descrambler of an input. pnr is the program to descramble (0: the first one) and cam
// the card server the service picked (empty: any).
type DescramblerFactory interface {
	NewDescrambler(pnr uint16, cam string) Descrambler
}
