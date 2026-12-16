package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/macho"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Optional native bundles, produced from the same checkout by apple-preview.yml.
// Only accept our five expected files from an explicitly supplied directory.
func menuEntries(target string) ([]entry, error) {
	dir := os.Getenv("INFIN_MENU_DIR")
	if dir == "" || !strings.HasPrefix(target, "darwin-") {
		return nil, nil
	}
	arch := strings.TrimPrefix(target, "darwin-")
	f, err := os.Open(filepath.Join(dir, "infin-menu-"+arch+".tar.gz"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	const base = "infin.app/Contents/"
	wanted := map[string]os.FileMode{
		base + "MacOS/infin": 0755, base + "Helpers/infin-console": 0755,
		base + "Info.plist": 0644, base + "Resources/infin.icns": 0644, base + "_CodeSignature/CodeResources": 0644,
	}
	var out []entry
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		mode, ok := wanted[h.Name]
		if !ok || h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > 64<<20 {
			return nil, fmt.Errorf("unexpected Mac menu entry %q", h.Name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		if mode == 0755 {
			bin, err := macho.NewFile(bytes.NewReader(data))
			expected := map[string]macho.Cpu{"arm64": macho.CpuArm64, "amd64": macho.CpuAmd64}[arch]
			if err != nil || bin.Cpu != expected || bin.Type != macho.TypeExec {
				return nil, fmt.Errorf("invalid Mac executable %s for %s", h.Name, target)
			}
			if h.Name == base+"Helpers/infin-console" {
				if err := checkTarget(data, target); err != nil {
					return nil, err
				}
			}
		}
		out = append(out, entry{h.Name, data, mode})
		delete(wanted, h.Name)
	}
	if len(wanted) > 0 {
		return nil, fmt.Errorf("incomplete Mac menu: %v", wanted)
	}
	return out, nil
}
