package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed build/channel.json
var builtinChannel []byte

//go:embed build/branding.zip
var builtinBranding []byte

//go:embed build/public-key.txt
var publicKeyText string

var launcherVersion = "0.2.4"

// Set at build time for alternate HTTPS channels. The public EXE needs no sidecar.
var defaultUpdateURL = "https://updates.cobblethrone.com/latest.json"

func embeddedBrand() branding {
	var m channelManifest
	if json.Unmarshal(builtinChannel, &m) == nil && m.validate(false) == nil {
		return m.Branding
	}
	return branding{Name: profileName, ServerAddress: serverAddress, BackgroundColor: "#171b22", TextColor: "#eee9de", AccentColor: "#d8b46a"}
}

func validateEmbedded() error {
	var m channelManifest
	if e := json.Unmarshal(builtinChannel, &m); e != nil {
		return e
	}
	if e := m.validate(false); e != nil {
		return e
	}
	key, e := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKeyText))
	if e != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("Nieprawidłowy klucz wydania")
	}
	if len(payload) != 0 || digest(builtinBranding) != m.Branding.ArchiveSha256 {
		return errors.New("Uszkodzona paczka startowa")
	}
	return nil
}

type launcherBlob struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}
type branding struct {
	Name            string            `json:"name"`
	ServerAddress   string            `json:"serverAddress"`
	BackgroundColor string            `json:"backgroundColor"`
	TextColor       string            `json:"textColor"`
	AccentColor     string            `json:"accentColor"`
	Logo            string            `json:"logo"`
	Background      string            `json:"background"`
	ArchiveSha256   string            `json:"archiveSha256"`
	Files           map[string]string `json:"files"`
}
type channelManifest struct {
	Schema   int          `json:"schema"`
	Sequence int64        `json:"sequence"`
	Launcher launcherBlob `json:"launcher"`
	Pack     packInfo     `json:"pack"`
	Branding branding     `json:"branding"`
}
type signedManifest struct {
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
}
type channelSource struct {
	endpoint  *url.URL
	directory string
	embedded  bool
}
type channelState struct {
	Sequence int64
	Digest   string
}

func packID(p packInfo) string {
	names := make([]string, 0, len(p.Files))
	for name := range p.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	var s strings.Builder
	s.WriteString(p.Game + "\n" + p.Loader + "\n")
	for _, name := range names {
		s.WriteString(name + "=" + p.Files[name] + "\n")
	}
	return digest([]byte(s.String()))
}

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (m channelManifest) validate(external bool) error {
	raw, _ := json.Marshal(m.Pack)
	if _, e := parsePack(raw); e != nil {
		return e
	}
	if m.Schema != 2 || m.Pack.ID != packID(m.Pack) || len(m.Pack.AllowedMods) == 0 || len(m.Pack.AllowedMods) > 2048 {
		return errors.New("Nieprawidłowy manifest wydania v2")
	}
	if !versionPattern.MatchString(m.Launcher.Version) || (external && (m.Sequence < 1 || !hashPattern.MatchString(m.Launcher.SHA256))) {
		return errors.New("Nieprawidłowe wydanie launchera")
	}
	b := m.Branding
	if strings.TrimSpace(b.Name) == "" || len(b.Name) > 100 || strings.ContainsAny(b.Name, "\r\n\x00") || len(b.ServerAddress) > 253 || b.ServerAddress == "" || strings.ContainsAny(b.ServerAddress, " /\\\r\n\x00") {
		return errors.New("Nieprawidłowa nazwa lub adres serwera")
	}
	if !colorPattern.MatchString(b.BackgroundColor) || !colorPattern.MatchString(b.TextColor) || !colorPattern.MatchString(b.AccentColor) || !hashPattern.MatchString(b.ArchiveSha256) {
		return errors.New("Nieprawidłowy wygląd")
	}
	if (b.Logo != "" && b.Logo != "logo.png") || (b.Background != "" && b.Background != "background.png") {
		return errors.New("Nieprawidłowa nazwa obrazu")
	}
	expected := map[string]bool{}
	if b.Logo != "" {
		expected[b.Logo] = true
	}
	if b.Background != "" {
		expected[b.Background] = true
	}
	if len(expected) != len(b.Files) {
		return errors.New("Niepełne pliki wyglądu")
	}
	for name, h := range b.Files {
		if !expected[name] || !hashPattern.MatchString(h) {
			return errors.New("Nieprawidłowy plik wyglądu")
		}
	}
	return nil
}
func verifyChannel(data []byte, key ed25519.PublicKey) (channelManifest, error) {
	var m channelManifest
	var env signedManifest
	if json.Unmarshal(data, &env) != nil {
		return m, errors.New("Nieprawidłowy podpisany manifest")
	}
	raw, e := base64.StdEncoding.DecodeString(env.Payload)
	if e != nil {
		return m, e
	}
	sig, e := base64.StdEncoding.DecodeString(env.Signature)
	if e != nil {
		return m, e
	}
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, raw, sig) {
		return m, errors.New("Podpis aktualizacji jest nieprawidłowy")
	}
	if e = json.Unmarshal(raw, &m); e != nil {
		return m, e
	}
	return m, m.validate(true)
}
func loadChannel(root, dir string) (channelManifest, channelSource, error) {
	var m channelManifest
	source := channelSource{directory: filepath.Join(dir, "kanal")}
	var config struct {
		UpdateURL    string `json:"updateUrl"`
		LocalChannel bool   `json:"localChannel"`
	}
	b, e := readLocal(filepath.Join(dir, "launcher-config.json"), 64<<10)
	if e == nil {
		if e = json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &config); e != nil {
			return m, source, e
		}
	} else if !errors.Is(e, fs.ErrNotExist) {
		return m, source, e
	}
	if config.LocalChannel {
		if config.UpdateURL != "" {
			return m, source, errors.New("Kanał lokalny nie może jednocześnie wskazywać adresu HTTPS")
		}
	} else if config.UpdateURL == "" {
		// Also migrate old distributions whose sidecar contained an empty URL.
		config.UpdateURL = defaultUpdateURL
	}
	if config.UpdateURL != "" {
		source.endpoint, e = url.Parse(config.UpdateURL)
		if e != nil || source.endpoint.Scheme != "https" || source.endpoint.Host == "" || source.endpoint.User != nil {
			return m, source, errors.New("Kanał aktualizacji musi używać HTTPS")
		}
		b, e = download(source.endpoint.String(), 256<<10)
	} else {
		b, e = readLocal(filepath.Join(source.directory, "latest.json"), 256<<10)
		if errors.Is(e, fs.ErrNotExist) {
			return m, source, errors.New("Publiczny launcher nie zawiera paczki modów. Użyj kanału HTTPS lub kompletnego podpisanego kanału lokalnego")
		}
	}
	if e != nil {
		return m, source, fmt.Errorf("Sprawdzanie aktualizacji: %w", e)
	}
	if source.embedded {
		e = json.Unmarshal(b, &m)
		if e == nil {
			e = m.validate(false)
		}
	} else {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKeyText))
		if err != nil {
			return m, source, err
		}
		m, e = verifyChannel(b, key)
	}
	if e != nil {
		return m, source, e
	}
	if !source.embedded {
		var old channelState
		state := filepath.Join(root, "channel-state.json")
		saved, err := os.ReadFile(state)
		if err == nil {
			if err = json.Unmarshal(saved, &old); err != nil {
				return m, source, err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return m, source, err
		}
		if m.Sequence < old.Sequence || (m.Sequence == old.Sequence && old.Digest != digest(b)) {
			return m, source, errors.New("Odrzucono cofnięty lub zmieniony manifest; opublikuj nowe wydanie kanału")
		}
		saved, _ = json.Marshal(channelState{m.Sequence, digest(b)})
		e = replace(state, saved)
	}
	return m, source, e
}
func (s channelSource) blob(root, hash, extension string, limit int64, builtin []byte) ([]byte, error) {
	if digest(builtin) == hash {
		return builtin, nil
	}
	name := hash + extension
	cache := filepath.Join(root, "cache", name)
	if b, e := readLocal(cache, limit); e == nil && digest(b) == hash {
		return b, nil
	}
	var b []byte
	var e error
	if s.endpoint != nil {
		b, e = download(s.endpoint.ResolveReference(&url.URL{Path: name}).String(), limit)
	} else {
		b, e = readLocal(filepath.Join(s.directory, name), limit)
	}
	if e != nil {
		return nil, e
	}
	if digest(b) != hash {
		return nil, errors.New("Błędna suma pobranego pliku")
	}
	return b, replace(cache, b)
}
func unpackVerified(data []byte, hash string, files map[string]string, limit int64) (map[string][]byte, error) {
	if digest(data) != hash {
		return nil, errors.New("Błędna suma archiwum")
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return nil, e
	}
	if len(z.File) != len(files) {
		return nil, errors.New("Nieoczekiwana zawartość archiwum")
	}
	result := map[string][]byte{}
	var expanded int64
	for _, f := range z.File {
		h, ok := files[f.Name]
		if !ok || result[f.Name] != nil || !f.Mode().IsRegular() || !filepath.IsLocal(f.Name) || strings.ContainsAny(f.Name, "\\/:") {
			return nil, errors.New("Nieprawidłowy wpis archiwum")
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := limited(r, limit-expanded)
		r.Close()
		if err != nil {
			return nil, err
		}
		expanded += int64(len(b))
		if digest(b) != h {
			return nil, fmt.Errorf("Nieprawidłowy plik %s", f.Name)
		}
		result[f.Name] = b
	}
	return result, nil
}
func installBrand(root string, b branding, data []byte) (string, error) {
	files, e := unpackVerified(data, b.ArchiveSha256, b.Files, 32<<20)
	if e != nil {
		return "", e
	}
	dir := filepath.Join(root, "branding", b.ArchiveSha256)
	for name, data := range files {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
			return "", errors.New("Nieprawidłowy PNG; maksymalnie 4096×4096")
		}
		if e = replace(filepath.Join(dir, name), data); e != nil {
			return "", e
		}
	}
	return dir, os.MkdirAll(dir, 0755)
}
