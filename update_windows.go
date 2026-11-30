//go:build windows

package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type updateRequest struct {
	Target, Staged, Manifest, Health string
	PID                              int
}

func scheduleUpdate(root, exe string, m channelManifest, s channelSource) (bool, error) {
	if s.embedded {
		return false, nil
	}
	same, e := matches(exe, m.Launcher.SHA256)
	if e != nil || same {
		return false, e
	}
	if b, err := os.ReadFile(filepath.Join(root, "failed-update")); err == nil && strings.TrimSpace(string(b)) == m.Launcher.SHA256 {
		return false, errors.New("Poprzednia aktualizacja launchera nie uruchomiła się. Opublikuj poprawione wydanie lub pobierz nowy plik Cobblethrone.exe")
	}
	progress("Pobieranie aktualizacji launchera…")
	data, e := s.blob(root, m.Launcher.SHA256, ".exe", 128<<20, nil)
	if e != nil {
		return false, e
	}
	staged := exe + ".new"
	if e = replace(staged, data); e != nil {
		return false, e
	}
	// Preserve the signed envelope, not a locally fabricated digest.
	var signed []byte
	if s.endpoint != nil {
		signed, e = download(s.endpoint.String(), 256<<10)
	} else {
		signed, e = readLocal(filepath.Join(s.directory, "latest.json"), 256<<10)
	}
	if e != nil {
		return false, e
	}
	key, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKeyText))
	check, e := verifyChannel(signed, key)
	if e != nil {
		return false, e
	}
	if check.Launcher.SHA256 != m.Launcher.SHA256 {
		return false, errors.New("Kanał zmienił się podczas pobierania; ponów")
	}
	dir, e := os.MkdirTemp(root, "update-")
	if e != nil {
		return false, e
	}
	current, e := os.ReadFile(exe)
	if e != nil {
		return false, e
	}
	helper := filepath.Join(dir, "updater.exe")
	if e = replace(helper, current); e != nil {
		return false, e
	}
	req := updateRequest{exe, staged, string(signed), filepath.Join(dir, "ready"), os.Getpid()}
	raw, _ := json.Marshal(req)
	request := filepath.Join(dir, "request.json")
	if e = replace(request, raw); e != nil {
		return false, e
	}
	cmd := exec.Command(helper, "--apply-update", request)
	cmd.Dir = filepath.Dir(exe)
	if e = cmd.Start(); e != nil {
		return false, e
	}
	go cmd.Wait()
	return true, nil
}
func applyUpdate(path string) int {
	var req updateRequest
	raw, e := readLocal(path, 512<<10)
	if e != nil || json.Unmarshal(raw, &req) != nil {
		return 1
	}
	key, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKeyText))
	m, e := verifyChannel([]byte(req.Manifest), key)
	if e != nil {
		return 1
	}
	if !filepath.IsAbs(req.Target) || req.Staged != req.Target+".new" || req.Health != filepath.Join(filepath.Dir(path), "ready") {
		return 1
	}
	parent, e := syscall.OpenProcess(0x100000, false, uint32(req.PID))
	if e == nil {
		result, _ := syscall.WaitForSingleObject(parent, 30000)
		syscall.CloseHandle(parent)
		if result != 0 {
			return 1
		}
	}
	if e = swapLauncher(req.Target, req.Staged, m.Launcher.SHA256); e != nil {
		root := filepath.Join(os.Getenv("LOCALAPPDATA"), "AnyTryRPG")
		replace(filepath.Join(root, "failed-update"), []byte(m.Launcher.SHA256))
		old := exec.Command(req.Target)
		old.Dir = filepath.Dir(req.Target)
		old.Start()
		return 1
	}
	cmd := exec.Command(req.Target, "--update-health", req.Health)
	cmd.Dir = filepath.Dir(req.Target)
	if e = cmd.Start(); e == nil {
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(req.Health); err == nil {
				os.Remove(req.Target + ".previous")
				return 0
			}
			select {
			case <-done:
				e = errors.New("start failed")
			default:
			}
			if e != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if e == nil {
			cmd.Process.Kill()
			<-done
		}
	}
	root := filepath.Join(os.Getenv("LOCALAPPDATA"), "AnyTryRPG")
	replace(filepath.Join(root, "failed-update"), []byte(m.Launcher.SHA256))
	if restoreLauncher(req.Target) != nil {
		return 1
	}
	old := exec.Command(req.Target)
	old.Dir = filepath.Dir(req.Target)
	old.Start()
	return 1
}
