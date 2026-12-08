package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func openApp(target, dir string) error {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		edge := filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, e := os.Stat(edge); e != nil {
			continue
		}
		cmd := exec.Command(edge, "--kiosk", target, "--edge-kiosk-type=fullscreen", "--kiosk-idle-timeout-minutes=0", "--no-first-run", "--disable-background-mode", "--user-data-dir="+filepath.Join(dir, "edge-profile"))
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		return cmd.Start()
	}
	return fmt.Errorf("Edge não instalado")
}
