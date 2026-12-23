package engine

import srt "github.com/datarhei/gosrt"

// LinkStats is how an SRT output's connection is doing.
type LinkStats struct {
	RTTms      float64 `json:"rttMs"`
	LossPct    float64 `json:"lossPct"`    // packets the server reported lost
	RetransPct float64 `json:"retransPct"` // packets sent again
	BufferMs   uint64  `json:"bufferMs"`   // what waits in the send buffer
	Mbps       float64 `json:"mbps"`
}

// statser is a link that can say how its connection is doing.
type statser interface{ stats() LinkStats }

func (l *srtLink) stats() LinkStats {
	var s srt.Statistics
	l.c.Stats(&s)
	a := s.Accumulated
	st := LinkStats{RTTms: s.Instantaneous.MsRTT, BufferMs: s.Instantaneous.MsSendBuf, Mbps: s.Instantaneous.MbpsSentRate}
	if a.PktSent > 0 {
		st.LossPct = float64(a.PktSendLoss) * 100 / float64(a.PktSent)
		st.RetransPct = float64(a.PktRetrans) * 100 / float64(a.PktSent)
	}
	return st
}
