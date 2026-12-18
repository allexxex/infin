//go:build windows

// The privileged process only owns one fixed Wintun interface. It never
// launches a user program or accepts paths, configuration text, or commands.
package main

import (
	"context"
	"errors"
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

const pipeName = "\\\\.\\pipe\\infin-tun-v1"

func main() {
	if windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32) != nil || len(os.Args) != 3 {
		os.Exit(2)
	}
	action, owner := os.Args[1], os.Args[2]
	sid, err := windows.StringToSid(owner)
	if err != nil || sid.String() != owner {
		os.Exit(2)
	}
	switch action {
	case "--install", "--uninstall":
		if !windows.GetCurrentProcessToken().IsElevated() {
			os.Exit(3)
		}
		if manage(action[2:], owner) != nil {
			os.Exit(4)
		}
	case "--service":
		ok, err := svc.IsWindowsService()
		if err != nil || !ok || svc.Run(serviceName, &adapterService{owner}) != nil {
			os.Exit(5)
		}
	default:
		os.Exit(2)
	}
}

type adapterService struct{ owner string }

func (s *adapterService) Execute(_ []string, changes <-chan svc.ChangeRequest, send chan<- svc.Status) (bool, uint32) {
	send <- svc.Status{State: svc.StartPending, WaitHint: 10000}
	pipe, err := createPipe(pipeName, s.owner)
	if err != nil {
		return true, 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, s.owner, pipe) }()
	serving := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	send <- serving
	for {
		select {
		case <-done:
			return true, 2
		case change := <-changes:
			switch change.Cmd {
			case svc.Interrogate:
				send <- serving
			case svc.Stop, svc.Shutdown:
				send <- svc.Status{State: svc.StopPending, WaitHint: 8000}
				cancel()
				<-done
				return false, 0
			}
		}
	}
}

// No GENERIC_WRITE for clients. On a pipe it includes permission to create
// another server instance. Only the installed account may open the data side.
func createPipe(name, owner string) (windows.Handle, error) {
	sid, err := windows.StringToSid(owner)
	if err != nil || sid.String() != owner {
		return 0, windows.ERROR_INVALID_SID
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;0x00120083;;;" + owner + ")")
	if err != nil {
		return 0, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	const flags = windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED | windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	h, err := windows.CreateNamedPipe(n, flags, windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 256<<10, 256<<10, 1000, sa)
	runtime.KeepAlive(sd)
	return h, err
}

func connectPipe(ctx context.Context, h windows.Handle) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	ov := &windows.Overlapped{HEvent: event}
	err = windows.ConnectNamedPipe(h, ov)
	if err == nil || errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}
	cancelled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = windows.CancelIoEx(h, ov); close(cancelled) })
	var n uint32
	err = windows.GetOverlappedResult(h, ov, &n, true)
	if !stop() {
		<-cancelled
	}
	return err
}

// Verify the connecting process user in addition to the pipe DACL. Never
// impersonate the client or open an executable path supplied by it.
func clientAllowed(h windows.Handle, owner string) bool {
	var pid uint32
	if windows.GetNamedPipeClientProcessId(h, &pid) != nil || pid == 0 {
		return false
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var token windows.Token
	if windows.OpenProcessToken(p, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	return err == nil && user.User.Sid.String() == owner
}

func serve(ctx context.Context, owner string, pipe windows.Handle) error {
	for {
		err := connectPipe(ctx, pipe)
		if err == nil && ctx.Err() == nil && clientAllowed(pipe, owner) {
			f, err := newInfinPipe(pipe, pipeName)
			if err != nil {
				return err
			}
			cancel := context.AfterFunc(ctx, func() { f.Close() })
			serveSession(f, openAdapter)
			cancel()
			f.Close()
		} else {
			windows.CloseHandle(pipe)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Windows may keep the previous instance alive briefly after the peer
		// closes. Never join another process's instance if the name is occupied.
		for i := 0; ; i++ {
			pipe, err = createPipe(pipeName, owner)
			if err == nil {
				break
			}
			if i == 60 {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
}
