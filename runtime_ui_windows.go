//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var appRoot, appExe string
var profileBox, quarantineButton, logButton, heading, subtitle, progressBar uintptr
var profiles []string
var uiResults = make(chan uiResult, 32)
var currentBridge *gameBridge
var currentManifest channelManifest
var currentInstance string

type uiResult struct {
	kind, message    string
	manifest         channelManifest
	instance, images string
	bridge           *gameBridge
}

func deliver(r uiResult)  { uiResults <- r; ui("PostMessageW", window, 0x8002, 0, 0) }
func statusText(s string) { ui("SetWindowTextW", status, uintptr(unsafe.Pointer(wide(s)))) }
func launchTask(profile string) {
	fail := func(e error) { log.Printf("launch: %s", e); deliver(uiResult{kind: "error", message: e.Error()}) }
	progress("Sprawdzanie podpisanych aktualizacji…")
	m, source, e := loadChannel(appRoot, filepath.Dir(appExe))
	if e != nil {
		fail(e)
		return
	}
	updated, e := scheduleUpdate(appRoot, appExe, m, source)
	if e != nil {
		fail(e)
		return
	}
	if updated {
		deliver(uiResult{kind: "quit"})
		return
	}
	prism := filepath.Join(appRoot, "prism-"+prismVersion, "prismlauncher.exe")
	if e = checkPrismClosed(prism); e != nil {
		fail(e)
		return
	}
	progress("Przygotowywanie Prism…")
	prism, e = ensurePrism(appRoot, progress)
	if e != nil {
		fail(e)
		return
	}
	progress("Sprawdzanie paczki gry…")
	blob, e := source.blob(appRoot, m.Pack.ArchiveSha256, ".zip", packLimit, payload)
	if e != nil {
		fail(e)
		return
	}
	images, e := source.blob(appRoot, m.Branding.ArchiveSha256, ".zip", 32<<20, builtinBranding)
	if e != nil {
		fail(e)
		return
	}
	imageDir, e := installBrand(appRoot, m.Branding, images)
	if e != nil {
		fail(e)
		return
	}
	deliver(uiResult{kind: "branding", manifest: m, images: imageDir})
	target, e := prepareManaged(appRoot, m, blob, imageDir)
	if e != nil {
		deliver(uiResult{kind: "error", message: e.Error(), manifest: m, instance: managedPath(appRoot, m.Pack)})
		return
	}
	bridge, e := newBridge()
	if e != nil {
		fail(e)
		return
	}
	if e = instanceLaunchConfig(target, appExe, m, bridge); e != nil {
		bridge.close()
		fail(e)
		return
	}
	args := []string{"--dir", filepath.Join(appRoot, "dane-prism"), "--launch", managedID(m.Pack)}
	if profile != "" {
		args = append(args, "--profile", profile)
	}
	cmd := exec.Command(prism, args...)
	cmd.Dir = filepath.Dir(prism)
	if e = cmd.Start(); e != nil {
		bridge.close()
		fail(errors.New("Nie udało się uruchomić Prism"))
		return
	}
	deliver(uiResult{kind: "launched", manifest: m, instance: target, images: imageDir, bridge: bridge, message: "Prism przygotowuje grę. Jeśli potrzebne jest logowanie, dokończ je w oknie Prism."})
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	watch := time.NewTicker(time.Second)
	defer watch.Stop()
	var gameHandle syscall.Handle
	defer func() {
		if gameHandle != 0 {
			syscall.CloseHandle(gameHandle)
		}
	}()
	var prismExitedAt, gameExitedAt time.Time
	for {
		select {
		case event := <-bridge.events:
			switch event.Type {
			case "starting":
				progress("Ostatnie sprawdzenie modów…")
			case "started":
				gameHandle, _ = syscall.OpenProcess(0x100000, false, uint32(event.PID))
				progress("Ładowanie Minecrafta…")
			case "ready":
				if event.PackID != m.Pack.ID {
					bridge.close()
					fail(errors.New("Uruchomiono inną paczkę"))
					return
				}
				if e = markActive(appRoot, m.Pack); e != nil {
					log.Printf("active instance: %s", e)
				}
				deliver(uiResult{kind: "ready"})
			case "switch-account":
				progress("Zamykanie gry przed zmianą konta…")
			case "failed":
				bridge.close()
				fail(errors.New(event.Message))
				return
			case "exited":
				bridge.mu.Lock()
				switching, wasReady := bridge.switching, bridge.ready
				bridge.mu.Unlock()
				bridge.close()
				// Prism's post-exit steps need a moment; wait for the process we started, not another installation.
				select {
				case <-done:
				case <-time.After(10 * time.Second):
				}
				if switching {
					deliver(uiResult{kind: "accounts", message: "Wybierz konto i kliknij Uruchom. Nowe konto dodasz przez Konta Prism."})
				} else if event.Code != 0 || !wasReady {
					fail(fmt.Errorf("Gra zakończyła się przedwcześnie (kod %d). Sprawdź log gry w Prism", event.Code))
				} else {
					deliver(uiResult{kind: "quit"})
				}
				return
			}
		case <-done:
			bridge.mu.Lock()
			started := bridge.started
			bridge.mu.Unlock()
			if !started {
				bridge.close()
				fail(errors.New("Prism zakończył uruchamianie lub anulowano logowanie. Możesz ponowić"))
				return
			}
			done = nil
			prismExitedAt = time.Now()
		case now := <-watch.C:
			if gameHandle != 0 {
				if result, err := syscall.WaitForSingleObject(gameHandle, 0); err == nil && result == 0 && gameExitedAt.IsZero() {
					gameExitedAt = now
				}
			}
			// Allow the wrapper to report the exit code first. If it was killed or
			// its final message was lost, never leave an invisible launcher stuck.
			lostExit := !gameExitedAt.IsZero() && now.Sub(gameExitedAt) > 3*time.Second
			lostStart := gameHandle == 0 && !prismExitedAt.IsZero() && now.Sub(prismExitedAt) > 3*time.Second
			if lostExit || lostStart {
				bridge.close()
				fail(errors.New("Gra lub proces uruchamiający zakończył się bez potwierdzenia. Sprawdź log gry w Prism i ponów start"))
				return
			}
		}
	}
}
func setBusy(value bool) {
	busy = value
	enable := uintptr(1)
	if value {
		enable = 0
	}
	for _, h := range []uintptr{play, accounts, profileBox, quarantineButton} {
		ui("EnableWindow", h, enable)
	}
	if value {
		ui("ShowWindow", progressBar, 1)
		ui("SendMessageW", progressBar, 0x040a, 1, 40)
	} else {
		ui("SendMessageW", progressBar, 0x040a, 0, 0)
		ui("ShowWindow", progressBar, 0)
	}
}
func refreshProfiles() {
	names, e := prismProfiles(appRoot)
	if e != nil {
		statusText(e.Error())
		return
	}
	profiles = append([]string{""}, names...)
	ui("SendMessageW", profileBox, 0x014b, 0, 0)
	labels := append([]string{"Domyślne konto Prism"}, names...)
	for _, name := range labels {
		ui("SendMessageW", profileBox, 0x0143, 0, uintptr(unsafe.Pointer(wide(name))))
	}
	ui("SendMessageW", profileBox, 0x014e, 0, 0)
}
func selectedProfile() string {
	i := ui("SendMessageW", profileBox, 0x0147, 0, 0)
	if int(i) >= len(profiles) {
		return ""
	}
	return profiles[i]
}
func handleWindow(hwnd uintptr, message uint32, w, l uintptr) uintptr {
	switch message {
	case 0x0111:
		action := w & 0xffff
		if action == 5 {
			exec.Command("notepad.exe", filepath.Join(appRoot, "launcher.log")).Start()
			return 0
		}
		if busy {
			return 0
		}
		switch action {
		case 1:
			setBusy(true)
			profile := selectedProfile()
			go launchTask(profile)
		case 3:
			setBusy(true)
			go func() {
				p, e := ensurePrism(appRoot, progress)
				if e != nil {
					deliver(uiResult{kind: "error", message: e.Error()})
					return
				}
				cmd := exec.Command(p, "--dir", filepath.Join(appRoot, "dane-prism"))
				cmd.Dir = filepath.Dir(p)
				if e = cmd.Start(); e != nil {
					deliver(uiResult{kind: "error", message: "Nie udało się otworzyć Prism"})
					return
				}
				progress("W Prism: Konta → Zarządzaj kontami. Po zakończeniu zamknij Prism.")
				cmd.Wait()
				deliver(uiResult{kind: "accounts", message: "Konta odświeżone. Wybierz konto i kliknij Uruchom."})
			}()
		case 4:
			setBusy(true)
			go func() {
				p := filepath.Join(appRoot, "prism-"+prismVersion, "prismlauncher.exe")
				if e := checkPrismClosed(p); e != nil {
					deliver(uiResult{kind: "error", message: e.Error()})
					return
				}
				paths := []string{activePath(appRoot), currentInstance}
				seen := map[string]bool{}
				for _, path := range paths {
					if path == "" || seen[path] {
						continue
					}
					seen[path] = true
					c, e := readContext(path)
					allowed := c.Pack.Files
					if e != nil {
						allowed = currentManifest.Pack.Files
					}
					if len(allowed) == 0 {
						continue
					}
					if e = quarantineExtras(appRoot, path, allowed); e != nil {
						deliver(uiResult{kind: "error", message: e.Error()})
						return
					}
				}
				deliver(uiResult{kind: "accounts", message: "Dodatkowe mody zachowano w folderze odlozone-mody. Możesz ponowić start."})
			}()
		}
		return 0
	case 0x8002:
		r := <-uiResults
		if r.instance != "" {
			currentInstance = r.instance
			currentManifest = r.manifest
		}
		switch r.kind {
		case "quit":
			ui("DestroyWindow", hwnd)
		case "ready":
			ui("ShowWindow", hwnd, 0)
		case "branding":
			applyBrand(r.manifest.Branding, r.images)
		case "launched":
			currentBridge = r.bridge
			applyBrand(r.manifest.Branding, r.images)
			statusText(r.message)
		default:
			if currentBridge != nil {
				currentBridge.close()
				currentBridge = nil
			}
			setBusy(false)
			refreshProfiles()
			statusText(r.message)
			ui("ShowWindow", hwnd, 1)
			ui("SetForegroundWindow", hwnd)
		}
		return 0
	case 0x0010:
		if busy {
			ui("ShowWindow", hwnd, 0)
		} else {
			ui("DestroyWindow", hwnd)
		}
		return 0
	case 2:
		ui("PostQuitMessage", 0)
		return 0
	case 0x0014:
		if paintBackground(w) != 0 {
			return 1
		}
	case 0x0138, 0x0135:
		return colorControl(w)
	}
	return ui("DefWindowProcW", hwnd, uintptr(message), w, l)
}
func initializeApp() error {
	onTransfer = transferStatus
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return errors.New("Brak katalogu danych Windows")
	}
	appRoot = filepath.Join(local, "AnyTryRPG")
	var e error
	appExe, e = os.Executable()
	if e != nil {
		return e
	}
	if e = os.MkdirAll(appRoot, 0700); e != nil {
		return e
	}
	file, e := os.OpenFile(filepath.Join(appRoot, "launcher.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		return e
	}
	log.SetOutput(file)
	// Logs contain operational errors only, never Prism account data or Java arguments.
	log.Printf("Launcher %s start", launcherVersion)
	return nil
}
func finishUI() {
	refreshProfiles()
	if len(os.Args) == 3 && os.Args[1] == "--update-health" {
		if e := replace(os.Args[2], []byte("ready")); e != nil {
			statusText("Nie można potwierdzić aktualizacji")
			return
		}
	}
	// Use the embedded theme until the signed channel is loaded. An old instance's
	// cached context must not overwrite the new brand on the first launch.
	ui("PostMessageW", window, 0x0111, 1, 0)
}
func transferStatus(done, total int64) {
	text := fmt.Sprintf("Pobieranie: %.1f MB", float64(done)/(1<<20))
	if total > 0 {
		text += fmt.Sprintf(" / %.1f MB", float64(total)/(1<<20))
	}
	progress(strings.TrimSpace(text))
}
