package node

import (
	"net"

	"github.com/mae-cli/mae-core/pkg/tools"
)

type Node struct {
	ID       string
	Address  string
	Snapshot *Snapshot
}

func (e *Node) Clone() *Node {
	if e == nil {
		return nil
	}
	c := *e
	if e.Snapshot != nil {
		s := *e.Snapshot
		s.Gpus = append([]GpuInfo(nil), e.Snapshot.Gpus...)
		s.ToolNames = append([]string(nil), e.Snapshot.ToolNames...)
		s.Tools = append([]tools.ToolInfo(nil), e.Snapshot.Tools...)
		s.LoadedModels = cloneModels(e.Snapshot.LoadedModels)
		s.AvailableModels = cloneModels(e.Snapshot.AvailableModels)
		c.Snapshot = &s
	}
	return &c
}

func cloneModels(in []*ModelInfo) []*ModelInfo {
	out := make([]*ModelInfo, len(in))
	for i, m := range in {
		if m != nil {
			cp := *m
			cp.Capabilities = append([]string(nil), m.Capabilities...)
			out[i] = &cp
		}
	}
	return out
}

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
