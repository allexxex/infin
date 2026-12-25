package main

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"debug/pe"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const consolePath = "infin.local/console"
const corePath = "github.com/sagernet/sing-box/cmd/sing-box"
const notices = "../third-party"

var commonNotices = []string{
	"Go-LICENSE.txt", "Go-additional-LICENSES.txt", "js-yaml-LICENSE.txt",
	"jsQR-LICENSE.txt", "Lucide-LICENSE.txt", "Manrope-LICENSE.txt",
	"qrcode-LICENSE.txt", "x-net-LICENSE.txt", "x-sys-LICENSE.txt",
}

// Only read explicitly named regular assets. In particular, never include
// adjacent profiles, private settings, caches or native macOS app bundles.
func asset(root, name string) ([]byte, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", root, err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 160<<20 {
		return nil, fmt.Errorf("invalid package input %s", filepath.Join(root, name))
	}
	return dir.ReadFile(name)
}

func license(name string) ([]byte, error) {
	data, err := asset(notices, name)
	if err != nil {
		return nil, err
	}
	manifest, err := asset(notices, "SHA256SUMS.txt")
	if err != nil {
		return nil, err
	}
	expected := fmt.Sprintf("%x  %s", sha256.Sum256(data), name)
	if !slices.Contains(strings.Split(strings.ReplaceAll(string(manifest), "\r\n", "\n"), "\n"), expected) {
		return nil, fmt.Errorf("license checksum mismatch: %s", name)
	}
	return data, nil
}

func checkPayload(info *buildinfo.BuildInfo, platform, arch, program string) error {
	settings := make(map[string]string)
	for _, item := range info.Settings {
		settings[item.Key] = item.Value
	}
	cpu := arch
	if cpu == "armv7" {
		cpu = "arm"
	}
	if info.Path != program || settings["GOOS"] != platform || settings["GOARCH"] != cpu ||
		settings["CGO_ENABLED"] != "0" || settings["-buildmode"] != "exe" {
		return fmt.Errorf("expected a %s/%s executable for %s", platform, arch, program)
	}
	if arch == "amd64" && settings["GOAMD64"] != "v1" ||
		arch == "arm64" && settings["GOARM64"] != "v8.0" ||
		arch == "armv7" && settings["GOARM"] != "7" {
		return fmt.Errorf("unexpected CPU level for %s/%s", platform, arch)
	}
	if program == corePath {
		tags := strings.Split(settings["-tags"], ",")
		for _, tag := range []string{"with_infin", "with_clash_api", "with_quic"} {
			if !slices.Contains(tags, tag) {
				return fmt.Errorf("expected enhanced sing-box with %s", tag)
			}
		}
	}
	return nil
}

func checkLinux(data []byte, arch, program string) error {
	bin, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return err
	}
	machine := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64, "armv7": elf.EM_ARM}[arch]
	if bin.Type != elf.ET_EXEC || bin.Machine != machine || bin.Data != elf.ELFDATA2LSB || bin.Entry == 0 {
		return fmt.Errorf("wrong ELF format for %s", arch)
	}
	for _, p := range bin.Progs {
		if p.Type == elf.PT_INTERP || p.Type == elf.PT_DYNAMIC {
			return errors.New("desktop helpers must be static Linux executables")
		}
	}
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil {
		return err
	}
	return checkPayload(info, "linux", arch, program)
}

func checkWindows(data []byte, name string) error {
	bin, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		return err
	}
	isDLL := bin.Characteristics&pe.IMAGE_FILE_DLL != 0
	if bin.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || bin.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 ||
		isDLL != strings.HasSuffix(name, ".dll") {
		return errors.New("expected an x64 Windows executable or loader")
	}
	if name == "app/infin-console.exe" {
		return checkTarget(data, "windows-amd64")
	}
	if name == "app/infin-tun-service.exe" {
		// Use the console's own allowlist for the helper that requests elevation.
		source, err := asset(".", "tunservice_windows.go")
		if err != nil {
			return err
		}
		pin := regexp.MustCompile(`(?m)^\s*tunServiceHash\s*=\s*"([a-fA-F0-9]{64})"`).FindSubmatch(source)
		if pin == nil || !strings.EqualFold(string(pin[1]), fmt.Sprintf("%x", sha256.Sum256(data))) {
			return errors.New("TUN service checksum mismatch")
		}
	}
	// The Windows builder also permits the pinned unmodified upstream core.
	if name == "app/sing-box.exe" && fmt.Sprintf("%x", sha256.Sum256(data)) != "3b05bed4dcbfcaf2cea3de786486d8bcc0354582b104a31db67c3a7c27ff9b2c" {
		info, err := buildinfo.Read(bytes.NewReader(data))
		if err != nil {
			return err
		}
		return checkPayload(info, "windows", "amd64", corePath)
	}
	return nil
}

func windowsDesktop(root, out string) error {
	var files []entry
	for _, name := range []string{
		"infin.exe", "app/infin-console.exe", "app/infin-tun-service.exe", "app/sing-box.exe", "app/WebView2Loader.dll", "README.txt",
		"notices/WebView2-LICENSE.txt", "notices/WebView2-NOTICE.txt", "notices/json-LICENSE.txt",
	} {
		data, err := asset(root, name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, ".exe") || strings.HasSuffix(name, ".dll") {
			if err := checkWindows(data, name); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		files = append(files, entry{name, data, 0644})
	}
	for _, name := range slices.Concat(commonNotices, []string{"sing-box-LICENSE.txt", "GPLv3.txt", "THIRD-PARTY.md"}) {
		data, err := license(name)
		if err != nil {
			return err
		}
		files = append(files, entry{"notices/" + name, data, 0644})
	}
	return archiveFile(out, files, writeZip)
}

func linuxDesktop(bin, cores, arch, base, dest string) error {
	var files []entry
	const gui = "../platforms/desktop/linux"
	prefix := base + "/"
	for _, spec := range []struct {
		root, file, name string
		mode             os.FileMode
	}{
		{"..", "LICENSE", "LICENSE", 0644},
		{gui, "infin", "infin", 0755},
		{gui, "infin-tray.py", "infin-tray.py", 0755},
		{"../assets", "infin.svg", "infin.svg", 0644},
		{gui, "infin-profile.service", "infin-profile.service", 0644},
		{bin, "host-linux-" + arch + "/infin-console", "infin-console", 0755},
		{cores, arch + "/sing-box", "sing-box", 0755},
		{"../docs", "Linux桌面使用.md", "README.md", 0644},
	} {
		data, err := asset(spec.root, spec.file)
		if err != nil {
			return err
		}
		switch spec.name {
		case "infin-console":
			err = checkLinux(data, arch, consolePath)
		case "sing-box":
			err = checkLinux(data, arch, corePath)
		default:
			data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		}
		if err != nil {
			return fmt.Errorf("%s: %w", spec.name, err)
		}
		files = append(files, entry{prefix + spec.name, data, spec.mode})
	}
	for _, name := range slices.Concat(commonNotices, []string{"sing-box-LICENSE.txt", "GPLv3.txt"}) {
		data, err := license(name)
		if err != nil {
			return err
		}
		if slices.Contains(commonNotices, name) {
			name = "notices/" + name
		}
		files = append(files, entry{prefix + name, data, 0644})
	}
	guide, err := asset(gui, "CORE.md")
	if err != nil {
		return err
	}
	files = append(files, entry{prefix + "CORE.md", bytes.ReplaceAll(guide, []byte("\r\n"), []byte("\n")), 0644})
	return archiveFile(filepath.Join(dest, base+".tar.gz"), files, writeTarGz)
}
