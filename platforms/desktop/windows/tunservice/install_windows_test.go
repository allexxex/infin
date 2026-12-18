//go:build windows

// Read-only parser, ACL and state-machine tests. No SCM, UAC or network changes.
package main

import (
	"bytes"
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

const accountSID = "S-1-5-21-100-200-300-1001"

func TestInstallerUserSID(t *testing.T) {
	for _, v := range []string{accountSID, "S-1-12-1-1-2-3-4"} {
		if canonicalInstallSID(v) == nil {
			t.Error("Unsupported user SID syntax")
		}
	}
	for _, v := range []string{"", "S-1-5-18", "S-1-5-32-544", "S-1-5-21-100-200-300", "S-1-5-21-100-200-300-1001-9", "BU", "S-1-12-1-001-2-3-4", accountSID + " --debug", accountSID + ") (A;;GA;;;WD)"} {
		if canonicalInstallSID(v) != nil {
			t.Error("Unexpected SID accepted", v)
		}
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	current := user.User.Sid.String()
	if (strings.HasPrefix(current, "S-1-5-21-") || strings.HasPrefix(current, "S-1-12-1-")) && !installUser(current) {
		t.Fatal("Interactive account was rejected")
	}
}

func TestInstalledAccess(t *testing.T) {
	for _, v := range []struct {
		sddl string
		ok   bool
	}{
		{installSD, true},
		{"O:SYD:(A;;FA;;;SY)(A;;FRFX;;;BU)", true},
		{"O:BAD:(A;;FA;;;SY)(A;;FW;;;BU)", false},
		{"O:BAD:(A;;WD;;;BU)", false},
		{"O:BAD:(A;;0x40;;;AU)", false},
		{"O:BUD:(A;;FA;;;SY)", false},
		{"O:BA", false},
	} {
		sd, err := windows.SecurityDescriptorFromString(v.sddl)
		if err != nil {
			t.Fatal(err)
		}
		if (checkFileSD(sd) == nil) != v.ok {
			t.Error("Wrong ACL result for", v.sddl)
		}
	}
	sd, err := servicePermissions(accountSID)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := sd.Owner()
	if err != nil || owner.String() != "S-1-5-32-544" {
		t.Fatal("Service owner")
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 3 {
		t.Fatal("Unexpected service DACL")
	}
	want := map[string]windows.ACCESS_MASK{accountSID: windows.SERVICE_QUERY_STATUS | windows.SERVICE_QUERY_CONFIG, "S-1-5-18": windows.SERVICE_ALL_ACCESS, "S-1-5-32-544": windows.SERVICE_ALL_ACCESS}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err = windows.GetAce(acl, i, &ace); err != nil {
			t.Fatal(err)
		}
		name := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || want[name] != ace.Mask || ace.Mask == 0 {
			t.Fatal("Unexpected SCM permissions")
		}
		delete(want, name)
	}
	if len(want) != 0 {
		t.Fatal("Missing service permissions")
	}
}

func TestInstallerIdentity(t *testing.T) {
	exe := filepath.Join("C:\\Program Files", serviceName, managedFile)
	c := mgr.Config{BinaryPathName: syscall.EscapeArg(exe) + " --service " + accountSID, DisplayName: managedDisplay, ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, ServiceStartName: "LocalSystem", Description: managedDescription}
	if !managedConfig(c, exe, accountSID) {
		t.Fatal("Expected image rejected")
	}
	for _, edit := range []func(*mgr.Config){
		func(c *mgr.Config) { c.BinaryPathName = exe + " --service " + accountSID },
		func(c *mgr.Config) { c.BinaryPathName = strings.ReplaceAll(c.BinaryPathName, "Program Files", "Temp") },
		func(c *mgr.Config) { c.BinaryPathName += " --install" },
		func(c *mgr.Config) {
			c.BinaryPathName = strings.ReplaceAll(c.BinaryPathName, accountSID, "S-1-5-21-1-2-3-4")
		},
		func(c *mgr.Config) { c.Description = "other" },
		func(c *mgr.Config) { c.ServiceType = windows.SERVICE_KERNEL_DRIVER },
		func(c *mgr.Config) { c.ServiceStartName = "LocalService" },
	} {
		bad := c
		edit(&bad)
		if managedConfig(bad, exe, accountSID) {
			t.Error("Foreign service accepted")
		}
	}
	receipt := func(owner, data string) []byte {
		v, e := bundleReceipt(owner, strings.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	original := receipt(accountSID, "A")
	if bytes.Equal(original, receipt(accountSID, "B")) || bytes.Equal(original, receipt("other", "A")) {
		t.Fatal("Receipt did not bind owner and contents")
	}
}

func TestInstallerReadOnlyPathChecks(t *testing.T) {
	name, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f, err := checkedPath(name, false, false)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if f, err = checkedPath(name, true, false); err == nil {
		f.Close()
		t.Fatal("Opened a file as a directory")
	}
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		t.Fatal(err)
	}
	f, err = checkedPath(base, true, true)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

type fakeSCM struct {
	state         svc.State
	refuse        bool
	starts, stops int
}

func (f *fakeSCM) Query() (svc.Status, error) { return svc.Status{State: f.state}, nil }
func (f *fakeSCM) Start(...string) error {
	f.starts++
	if !f.refuse {
		f.state = svc.Running
	}
	return nil
}
func (f *fakeSCM) Control(c svc.Cmd) (svc.Status, error) {
	if c != svc.Stop {
		return svc.Status{}, errors.New("wrong control")
	}
	f.stops++
	f.state = svc.Stopped
	return svc.Status{State: f.state}, nil
}

func TestManagerTransitions(t *testing.T) {
	f := &fakeSCM{state: svc.Stopped}
	for _, on := range []bool{false, true, true, false, false} {
		if err := runService(f, on); err != nil {
			t.Fatal(err)
		}
	}
	if f.starts != 1 || f.stops != 1 {
		t.Fatal("Duplicate operations")
	}
	f.refuse = true
	if runService(f, true) == nil || f.starts != 2 {
		t.Fatal("Failed start was accepted or retried")
	}
}
