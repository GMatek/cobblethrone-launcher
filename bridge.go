package main

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type gameEvent struct {
	Type    string `json:"type"`
	PID     int    `json:"pid"`
	Code    int    `json:"code"`
	Profile string `json:"profile"`
	PackID  string `json:"packId"`
	Message string `json:"message"`
}
type gameBridge struct {
	URL, Token string
	events     chan gameEvent
	server     *http.Server
	mu         sync.Mutex
	pid        int
	ready      bool
	switching  bool
	started    bool
}

func newBridge() (*gameBridge, error) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, e
	}
	token := make([]byte, 32)
	if _, e = rand.Read(token); e != nil {
		l.Close()
		return nil, e
	}
	b := &gameBridge{URL: "http://" + l.Addr().String(), Token: hex.EncodeToString(token), events: make(chan gameEvent, 16)}
	b.server = &http.Server{Handler: http.HandlerFunc(b.serve), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second}
	go b.server.Serve(l)
	return b, nil
}
func (b *gameBridge) close() { b.server.Close() }
func (b *gameBridge) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.URL.Path != "/event" || r.Header.Get("Origin") != "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+b.Token)) != 1 {
		http.Error(w, "Forbidden", 403)
		return
	}
	var event gameEvent
	if json.NewDecoder(io.LimitReader(r.Body, 4097)).Decode(&event) != nil {
		http.Error(w, "Invalid event", 400)
		return
	}
	b.mu.Lock()
	valid := false
	switch event.Type {
	case "starting":
		valid = !b.started
		if valid {
			b.started = true
		}
	case "started":
		valid = b.started && b.pid == 0 && event.PID > 0
		if valid {
			b.pid = event.PID
		}
	case "ready":
		valid = b.started && !b.ready && hashPattern.MatchString(event.PackID)
		if valid {
			b.ready = true
		}
	case "switch-account":
		valid = b.ready && !b.switching
		if valid {
			b.switching = true
		}
	case "exited", "failed":
		valid = b.started || event.Type == "failed"
	}
	b.mu.Unlock()
	if !valid {
		http.Error(w, "Invalid state", 409)
		return
	}
	select {
	case b.events <- event:
		w.WriteHeader(204)
	default:
		http.Error(w, "Busy", 429)
	}
}

var localHTTP = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}

func bridgePost(endpoint, token string, event gameEvent) error {
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
		return errors.New("Nieprawidłowy lokalny kanał")
	}
	raw, _ := json.Marshal(event)
	r, e := http.NewRequest("POST", endpoint+"/event", bytes.NewReader(raw))
	if e != nil {
		return e
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	response, e := localHTTP.Do(r)
	if e != nil {
		return e
	}
	response.Body.Close()
	if response.StatusCode != 204 {
		return errors.New("Launcher odrzucił żądanie")
	}
	return nil
}
func wrapJava(args []string) int {
	if len(args) < 2 {
		return 2
	}
	instance := args[0]
	endpoint := os.Getenv("RPG_LAUNCHER_ENDPOINT")
	token := os.Getenv("RPG_LAUNCHER_TOKEN")
	fail := func(e error) int {
		bridgePost(endpoint, token, gameEvent{Type: "failed", Message: e.Error()})
		return 1
	}
	if e := bridgePost(endpoint, token, gameEvent{Type: "starting"}); e != nil {
		return 1
	}
	if e := verifyManaged(instance); e != nil {
		return fail(e)
	}
	command := exec.Command(args[1], args[2:]...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	// Never log Java's command line: it contains the Microsoft access token.
	if e := command.Start(); e != nil {
		return fail(errors.New("Nie udało się uruchomić Javy"))
	}
	if e := bridgePost(endpoint, token, gameEvent{Type: "started", PID: command.Process.Pid}); e != nil {
		command.Process.Kill()
		command.Wait()
		return 1
	}
	code := 0
	if e := command.Wait(); e != nil {
		code = 1
		if status, ok := e.(*exec.ExitError); ok {
			code = status.ExitCode()
		}
	}
	bridgePost(endpoint, token, gameEvent{Type: "exited", Code: code})
	return code
}
func instanceLaunchConfig(instance, exe string, m channelManifest, b *gameBridge) error {
	// QSettings/Prism INI uses backslash escaping; JSON provides the same quoted-string escapes here.
	q := strconv.Quote
	env, _ := json.Marshal(map[string]string{"RPG_LAUNCHER_ENDPOINT": b.URL, "RPG_LAUNCHER_TOKEN": b.Token, "RPG_LAUNCHER_INSTANCE": instance})
	wrapper := q(exe) + " --wrap-java " + q(instance)
	cfg := "[General]\nConfigVersion=1.3\nInstanceType=OneSix\nname=" + q(m.Branding.Name) + "\nOverrideCommands=true\nPreLaunchCommand=\nPostExitCommand=\nWrapperCommand=" + q(wrapper) + "\nOverrideEnv=true\nEnv=" + q(string(env)) + "\nOverrideMiscellaneous=true\nCloseAfterLaunch=true\nQuitAfterGameStop=true\nOverrideJavaArgs=true\nJvmArgs=\nOverrideConsole=true\nShowConsole=false\nAutoCloseConsole=true\nShowConsoleOnError=true\n"
	return replace(instance+string(os.PathSeparator)+"instance.cfg", []byte(cfg))
}
