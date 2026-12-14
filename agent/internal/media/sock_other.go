//go:build !linux

package media

import "net"

// setMulticast is a no-op where the agent is not supported; the agent targets Linux hosts.
func setMulticast(*net.UDPConn, int, *net.Interface) error { return nil }

func listenMulticast(ifi *net.Interface, local *net.UDPAddr) (*net.UDPConn, error) {
	return net.ListenMulticastUDP("udp4", ifi, local)
}

func setReadBuffer(conn *net.UDPConn, size int) { _ = conn.SetReadBuffer(size) }

func setWriteBuffer(conn *net.UDPConn, size int) { _ = conn.SetWriteBuffer(size) }

func setTOS(*net.UDPConn, int) error { return nil }

func getTOS(*net.UDPConn) (int, error) { return 0, nil }
