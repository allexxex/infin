//go:build windows

// The service and the unprivileged Windows core use this same transport.
// Go 1.26's internal/poll tracks a shared file offset even for duplex named
// pipes. Keep os.File's netpoll reader, and submit writes independently.
package main

import (
	"io"
	"os"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

type infinPipe struct {
	reader        *os.File
	handle, event windows.Handle
	writer        sync.Mutex
	mu            sync.Mutex
	deadline      time.Time
	closed        bool
	once          sync.Once
}

// Takes ownership of an overlapped byte-mode pipe, including on failure.
func newInfinPipe(handle windows.Handle, name string) (*infinPipe, error) {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(handle)
		return nil, err
	}
	file := os.NewFile(uintptr(handle), name)
	if file == nil {
		windows.CloseHandle(event)
		windows.CloseHandle(handle)
		return nil, os.ErrInvalid
	}
	return &infinPipe{reader: file, handle: handle, event: event}, nil
}

func (p *infinPipe) Read(data []byte) (int, error) { return p.reader.Read(data) }

func (p *infinPipe) SetDeadline(t time.Time) error {
	if err := p.reader.SetReadDeadline(t); err != nil {
		return err
	}
	return p.SetWriteDeadline(t)
}

// Both callers set deadlines before sending a frame. Close interrupts an
// outstanding write even if no deadline was set.
func (p *infinPipe) SetWriteDeadline(t time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return os.ErrClosed
	}
	p.deadline = t
	return nil
}

func (p *infinPipe) Write(data []byte) (int, error) {
	p.writer.Lock()
	defer p.writer.Unlock()

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return 0, os.ErrClosed
	}
	if len(data) == 0 {
		p.mu.Unlock()
		return 0, nil
	}
	if len(data) > 65537 {
		p.mu.Unlock()
		return 0, os.ErrInvalid
	}
	timeout := uint32(windows.INFINITE)
	if !p.deadline.IsZero() {
		remaining := time.Until(p.deadline)
		if remaining <= 0 {
			p.mu.Unlock()
			return 0, os.ErrDeadlineExceeded
		}
		timeout = uint32(min((remaining-1)/time.Millisecond+1, windows.INFINITE-1))
	}
	if err := windows.ResetEvent(p.event); err != nil {
		p.mu.Unlock()
		return 0, err
	}
	// The low bit suppresses an IOCP notification for this OVERLAPPED.
	// The runtime owns the completion port, but knows only its own reads.
	ov := &windows.Overlapped{HEvent: p.event | 1}
	var pin runtime.Pinner
	pin.Pin(ov)
	pin.Pin(&data[0])
	defer pin.Unpin()
	var n uint32
	err := windows.WriteFile(p.handle, data, &n, ov)
	// Close must never cancel just before a write is submitted.
	p.mu.Unlock()
	if err == windows.ERROR_IO_PENDING {
		state, waitErr := windows.WaitForSingleObject(p.event, timeout)
		if waitErr != nil || state != windows.WAIT_OBJECT_0 {
			// Cancellation is asynchronous. Reap this exact request before
			// releasing its memory or reusing the event.
			_ = windows.CancelIoEx(p.handle, ov)
		}
		err = windows.GetOverlappedResult(p.handle, ov, &n, true)
		if err == windows.ERROR_OPERATION_ABORTED {
			switch {
			case waitErr != nil:
				err = waitErr
			case state == uint32(windows.WAIT_TIMEOUT):
				err = os.ErrDeadlineExceeded
			default:
				err = os.ErrClosed
			}
		}
	}
	if err == nil && int(n) != len(data) {
		err = io.ErrShortWrite
	}
	return int(n), err
}

func (p *infinPipe) Close() error {
	p.once.Do(func() {
		p.mu.Lock()
		p.closed = true
		_ = windows.CancelIoEx(p.handle, nil)
		p.mu.Unlock()
		// The reader owns the handle. Release it only after the writer has
		// observed completion, then let Go cancel and reap any pending read.
		p.writer.Lock()
		defer p.writer.Unlock()
		p.reader.Close()
		windows.CloseHandle(p.event)
	})
	return nil
}
