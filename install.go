package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// The public source distribution does not bundle RPG/Fabric binaries.
// Pack bytes are downloaded from the signed channel and verified before use.
var payload []byte

//go:embed build/release.json
var builtinManifest []byte

const profileName = "cobblethrone"
const serverAddress = "cobblethrone.com:25565"

// Stable storage identifiers preserve accounts, settings and instances across rebranding.
const instanceID = "Any-Try-RPG"
const packLimit = 100 << 20
const prismVersion = "11.1.1"
const prismURL = "https://github.com/PrismLauncher/PrismLauncher/releases/download/11.1.1/PrismLauncher-Windows-MinGW-w64-Portable-11.1.1.zip"
const prismHash = "05841d0b3bfc0a8212658457cc6035e1c29cd7ffae919464e874e384cbe8d062"

var httpClient = &http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || len(via) > 8 {
		return errors.New("Nieprawidłowe przekierowanie pobierania")
	}
	return nil
}}

type packInfo struct {
	Schema        int               `json:"schema"`
	Release       string            `json:"release"`
	Game          string            `json:"game"`
	Loader        string            `json:"loader"`
	ArchiveSha256 string            `json:"archiveSha256"`
	Files         map[string]string `json:"files"`
	ID            string            `json:"id"`
	AllowedMods   []string          `json:"allowedMods"`
}

var versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,79}$`)
var modName = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,63}\.jar$`)
var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func parsePack(data []byte) (packInfo, error) {
	var p packInfo
	err := json.Unmarshal(data, &p)
	if err != nil || p.Schema != 1 || !versionPattern.MatchString(p.Game) || !versionPattern.MatchString(p.Loader) || !versionPattern.MatchString(p.Release) || !hashPattern.MatchString(p.ArchiveSha256) || len(p.Files) > 128 || !hashPattern.MatchString(p.Files["rpg-client.jar"]) || !hashPattern.MatchString(p.Files["fabric-api.jar"]) {
		return p, errors.New("Nieprawidłowy manifest paczki RPG")
	}
	for name, hash := range p.Files {
		if !modName.MatchString(name) || !hashPattern.MatchString(hash) || !filepath.IsLocal(name) {
			return p, errors.New("Nieprawidłowy plik w manifeście")
		}
	}
	return p, nil
}
func digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func limited(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("Plik przekracza dopuszczalny rozmiar")
	}
	return b, err
}
func readLocal(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return limited(f, limit)
}
func download(location string, limit int64) ([]byte, error) {
	res, err := httpClient.Get(location)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Serwer pobierania zwrócił HTTP %d", res.StatusCode)
	}
	return limited(&downloadReader{reader: res.Body, total: res.ContentLength}, limit)
}

var onTransfer func(int64, int64)

type downloadReader struct {
	reader      io.Reader
	done, total int64
	last        time.Time
}

func (r *downloadReader) Read(b []byte) (int, error) {
	n, e := r.reader.Read(b)
	r.done += int64(n)
	if onTransfer != nil && (time.Since(r.last) > 200*time.Millisecond || e == io.EOF) {
		onTransfer(r.done, r.total)
		r.last = time.Now()
	}
	return n, e
}
func replace(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".anytry-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func matches(path, expected string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)) == expected, err
}

type component struct {
	UID       string `json:"uid"`
	Version   string `json:"version"`
	Important bool   `json:"important,omitempty"`
}
type components struct {
	Format int         `json:"formatVersion"`
	Items  []component `json:"components"`
}

func instancePath(root string) string {
	return filepath.Join(root, "dane-prism", "instances", instanceID)
}
func ensureComponents(instance string, p packInfo, write func(string, []byte) error) error {
	path := filepath.Join(instance, "mmc-pack.json")
	wanted := components{1, []component{{"net.minecraft", p.Game, true}, {"net.fabricmc.fabric-loader", p.Loader, true}}}
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var current components
	if json.Unmarshal(existing, &current) == nil && current.Format == 1 {
		versions := map[string]string{}
		for _, c := range current.Items {
			versions[c.UID] = c.Version
		}
		if versions["net.minecraft"] == p.Game && versions["net.fabricmc.fabric-loader"] == p.Loader {
			return nil
		}
	}
	data, err := json.MarshalIndent(wanted, "", "  ")
	if err != nil {
		return err
	}
	return write(path, data)
}
func applyPack(root string, p packInfo, data []byte, beforeChange func() error) error {
	if digest(data) != p.ArchiveSha256 {
		return errors.New("Błędna suma SHA-256 archiwum modów")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if len(z.File) != len(p.Files) {
		return errors.New("Liczba modów w archiwum nie odpowiada manifestowi")
	}
	mods := map[string][]byte{}
	var expanded int
	for _, f := range z.File {
		if _, ok := p.Files[f.Name]; !ok || mods[f.Name] != nil {
			return errors.New("Nieoczekiwany mod w archiwum")
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		b, err := limited(r, packLimit)
		r.Close()
		if err != nil {
			return err
		}
		if digest(b) != p.Files[f.Name] {
			return fmt.Errorf("Błędna suma SHA-256 pliku %s", f.Name)
		}
		expanded += len(b)
		if expanded > packLimit {
			return errors.New("Paczka modów jest zbyt duża")
		}
		mods[f.Name] = b
	}
	instance := instancePath(root)
	finalInstance := instance
	_, err = os.Stat(instance)
	fresh := errors.Is(err, fs.ErrNotExist)
	if fresh {
		parent := filepath.Dir(instance)
		if err = os.MkdirAll(parent, 0755); err != nil {
			return err
		}
		instance, err = os.MkdirTemp(filepath.Dir(parent), "instancja-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(instance)
	} else if err != nil {
		return err
	}
	checkMutation := func() error {
		if fresh || beforeChange == nil {
			return nil
		}
		err := beforeChange()
		if err == nil {
			beforeChange = nil
		}
		return err
	}
	write := func(path string, data []byte) error {
		if err := checkMutation(); err != nil {
			return err
		}
		return replace(path, data)
	}
	modsDir := filepath.Join(instance, "minecraft", "mods")
	previous := map[string]string{}
	state := filepath.Join(instance, "anytry-mods.json")
	saved, err := os.ReadFile(state)
	if err == nil {
		if err = json.Unmarshal(saved, &previous); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for name, hash := range previous {
		if !modName.MatchString(name) || !filepath.IsLocal(name) || !hashPattern.MatchString(hash) {
			return errors.New("Błędny zapis listy modów")
		}
	}
	// Record new names before copying. An interrupted update can then retire
	// every partially installed mod even if the next release has changed.
	pending := map[string]string{}
	for name, hash := range previous {
		pending[name] = hash
	}
	for name, hash := range p.Files {
		pending[name] = hash
	}
	journal, _ := json.Marshal(pending)
	if !bytes.Equal(saved, journal) {
		if err = write(state, journal); err != nil {
			return err
		}
		saved = journal
	}
	for name, b := range mods {
		path := filepath.Join(modsDir, name)
		same, err := matches(path, p.Files[name])
		if err != nil {
			return err
		}
		if !same {
			if err := write(path, b); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	for name := range previous {
		if _, ok := mods[name]; ok {
			continue
		}
		if err = checkMutation(); err != nil {
			return err
		}
		if err = os.Remove(filepath.Join(modsDir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	current, _ := json.Marshal(p.Files)
	if !bytes.Equal(saved, current) {
		if err = write(state, current); err != nil {
			return err
		}
	}
	if err := ensureComponents(instance, p, write); err != nil {
		return err
	}
	cfg := filepath.Join(instance, "instance.cfg")
	if _, err = os.Stat(cfg); errors.Is(err, fs.ErrNotExist) {
		err = write(cfg, []byte("[General]\nInstanceType=OneSix\nname="+profileName+"\n"))
	}
	if err != nil {
		return err
	}
	if fresh {
		return os.Rename(instance, finalInstance)
	}
	return nil
}

// loadRelease resolves a local distribution channel or a configured HTTPS feed.
// All blobs are addressed by digest. A failed refresh never advances the instance.
func loadRelease(root, launcherDir string) (packInfo, []byte, error) {
	var p packInfo
	var config struct {
		UpdateURL string `json:"updateUrl"`
	}
	cfg, err := readLocal(filepath.Join(launcherDir, "launcher-config.json"), 64<<10)
	if err == nil {
		if err = json.Unmarshal(bytes.TrimPrefix(cfg, []byte{0xef, 0xbb, 0xbf}), &config); err != nil {
			return p, nil, fmt.Errorf("launcher-config.json: %w", err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return p, nil, err
	}
	source := filepath.Join(launcherDir, "kanal")
	var manifest []byte
	var endpoint *url.URL
	if config.UpdateURL != "" {
		endpoint, err = url.Parse(config.UpdateURL)
		if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil {
			return p, nil, errors.New("updateUrl musi wskazywać manifest HTTPS")
		}
		manifest, err = download(endpoint.String(), 64<<10)
	} else {
		manifest, err = readLocal(filepath.Join(source, "latest.json"), 64<<10)
		if errors.Is(err, fs.ErrNotExist) {
			manifest, err = builtinManifest, nil
		}
	}
	if err != nil {
		return p, nil, fmt.Errorf("Sprawdzanie aktualizacji: %w", err)
	}
	p, err = parsePack(manifest)
	if err != nil {
		return p, nil, err
	}
	if p.ArchiveSha256 == digest(payload) {
		return p, payload, nil
	}
	name := p.ArchiveSha256 + ".zip"
	cache := filepath.Join(root, "cache", name)
	if b, err := readLocal(cache, packLimit); err == nil && digest(b) == p.ArchiveSha256 {
		return p, b, nil
	}
	var data []byte
	if endpoint != nil {
		data, err = download(endpoint.ResolveReference(&url.URL{Path: name}).String(), packLimit)
	} else {
		data, err = readLocal(filepath.Join(source, name), packLimit)
	}
	if err != nil {
		return p, nil, err
	}
	if digest(data) != p.ArchiveSha256 {
		return p, nil, errors.New("Pobrana aktualizacja ma błędną sumę SHA-256")
	}
	return p, data, replace(cache, data)
}

func prismArgs(root string, play bool) []string {
	args := []string{"--dir", filepath.Join(root, "dane-prism")}
	if play {
		args = append(args, "--launch", instanceID, "--server", serverAddress)
	}
	return args
}
