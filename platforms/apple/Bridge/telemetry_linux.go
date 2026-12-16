// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import "golang.org/x/sys/unix"

func kernelCounts(fd uintptr) (sent, retrans uint64) {
	i, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
	if err != nil {
		return 0, 0
	}
	if i.Bytes_sent != 0 {
		return i.Bytes_sent, i.Bytes_retrans
	}
	// Older Linux/Android kernels expose counters in segments only.
	return uint64(i.Segs_out), uint64(i.Total_retrans)
}
