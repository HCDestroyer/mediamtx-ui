//go:build !(linux && (amd64 || arm64))

package srt

import "net"

type batchSender struct{}

func newBatchSender(pc *net.UDPConn) *batchSender { return nil }

func (b *batchSender) send(data [][]byte, addrs []*net.UDPAddr) bool { return false }
