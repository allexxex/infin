// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import "golang.org/x/sys/unix"

func kernelCounts(fd uintptr) (sent, retrans uint64) {
	i, err := unix.GetsockoptTCPConnectionInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_CONNECTION_INFO)
	if err != nil {
		return 0, 0
	}
	return i.Txbytes, i.Txretransmitbytes
}
