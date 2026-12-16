// Adapted from infin/host by sync.cjs. Keep private to the packet extension.
package tunnel

import (
	"encoding/binary"
	"golang.org/x/sys/windows"
)

// SIO_TCP_INFO = _WSAIORW(IOC_VENDOR, 39), TCP_INFO_v0. Older Windows
// builds without SIO_TCP_INFO supply no sample, not a zero loss estimate.
func kernelCounts(fd uintptr) (sent, retrans uint64) {
	var version [4]byte
	var b [128]byte
	var n uint32
	if windows.WSAIoctl(windows.Handle(fd), 0xd8000027, &version[0], 4, &b[0], uint32(len(b)), &n, nil, 0) != nil || n < 72 {
		return 0, 0
	}
	return binary.LittleEndian.Uint64(b[48:]), uint64(binary.LittleEndian.Uint32(b[68:]))
}
