package node

import (
	"net"
)

// Returns the non-loopback local IP address of the node.
func GetLocalIP() string {
	// Try outward-bound UDP socket routing trick first (doesn't send actual packets)
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err == nil {
		defer conn.Close()
		if localAddr, ok := conn.LocalAddr().(*net.UDPAddr); ok && localAddr.IP != nil {
			return localAddr.IP.String()
		}
	}

	// Fallback: Iterate network interfaces if dialing failed
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
				if ipNet.IP.To4() != nil {
					return ipNet.IP.String()
				}
			}
		}
	}

	// Last resort fallback
	return "127.0.0.1"
}
