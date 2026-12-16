package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func desktop() error {
	dir := "../packages/desktop"
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	var sums bytes.Buffer
	for _, target := range targets {
		base := "../platforms/desktop/"
		var files []entry
		name := "infin-desktop-" + target + ".tar.gz"
		specs := []string{base + "README.md", "../host/README.md", "../bin/host-" + target + "/infin-console", "../assets/infin.svg"}
		if strings.HasPrefix(target, "windows") {
			name = "infin-windows-x64.zip"
			specs = []string{base + "README.md", "../host/README.md", "../bin/host-" + target + "/infin-console.exe", "../bin/desktop-windows-amd64/infin.exe"}
		} else if strings.HasPrefix(target, "darwin") {
			specs = append(specs, base+"macos/Menu.swift", base+"macos/build.sh", "../assets/icons/infin.icns")
		} else {
			specs = append(specs, base+"linux/infin-tray.py", base+"linux/infin-profile.service")
		}
		for i, f := range specs {
			data, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			filename := filepath.Base(f)
			if i == 1 {
				filename = "Console.md"
			}
			if i == 2 {
				if err := checkTarget(data, target); err != nil {
					return err
				}
			}
			mode := os.FileMode(0644)
			if i == 2 || strings.HasSuffix(f, ".exe") || strings.HasSuffix(f, ".sh") || strings.HasSuffix(f, ".py") {
				mode = 0755
			}
			files = append(files, entry{filename, data, mode})
		}
		menu, err := menuEntries(target)
		if err != nil {
			return err
		}
		files = append(files, menu...)
		var b bytes.Buffer
		pack := writeTarGz
		if strings.HasSuffix(name, ".zip") {
			pack = writeZip
		}
		if err := pack(&b, files); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0644); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b.Bytes()), name)
		fmt.Println(name)
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS.txt"), sums.Bytes(), 0644)
}
